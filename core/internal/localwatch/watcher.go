package localwatch

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/shande/shande-switch/core/internal/config"
	"github.com/shande/shande-switch/core/internal/inspector"
	"github.com/shande/shande-switch/core/internal/storage"
)

type Broadcaster interface {
	Broadcast(eventType string, payload any)
}

type fileState struct {
	size    int64
	modTime int64
}

// Watcher tails local ~/.codex/sessions, ~/.codex/archived_sessions, and ~/.claude/projects JSONL logs
// so Codex & Claude Code IDE plugins/CLIs are observed in real time even when using direct URLs without proxying.
type Watcher struct {
	cfgMgr *config.Manager
	store  *storage.Store
	hub    Broadcaster

	scanMu sync.Mutex
	mu     sync.Mutex
	files  map[string]fileState
}

func NewWatcher(cfgMgr *config.Manager, store *storage.Store, hub Broadcaster) *Watcher {
	return &Watcher{
		cfgMgr: cfgMgr,
		store:  store,
		hub:    hub,
		files:  make(map[string]fileState),
	}
}

func (w *Watcher) Start(ctx context.Context) {
	go func() {
		_, _ = w.ScanNow()
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = w.ScanNow()
			}
		}
	}()
}

// ScanNow scans recent Codex & Claude Code session logs (last 90 days) and returns how many new turns were ingested.
func (w *Watcher) ScanNow() (int, error) {
	w.scanMu.Lock()
	defer w.scanMu.Unlock()

	home, err := os.UserHomeDir()
	if err != nil {
		return 0, err
	}
	added := 0
	cutoff := time.Now().AddDate(0, 0, -90)

	added += w.scanTree(filepath.Join(home, ".codex", "sessions"), cutoff, w.parseCodexFile)
	added += w.scanTree(filepath.Join(home, ".codex", "archived_sessions"), cutoff, w.parseCodexFile)
	added += w.scanCodexSQLite(filepath.Join(home, ".codex"), cutoff)
	added += w.scanTree(filepath.Join(home, ".claude", "projects"), cutoff, w.parseClaudeFile)

	return added, nil
}

func (w *Watcher) scanTree(root string, cutoff time.Time, parser func(path string) int) int {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return 0
	}
	type candidate struct {
		path string
		size int64
		mod  int64
	}
	var cands []candidate
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".jsonl") {
			return nil
		}
		fi, statErr := d.Info()
		if statErr != nil || fi.ModTime().Before(cutoff) || fi.Size() == 0 {
			return nil
		}
		cands = append(cands, candidate{path: path, size: fi.Size(), mod: fi.ModTime().UnixNano()})
		return nil
	})
	// Pick up to 120 most recent files, then process oldest-to-newest so chronological session order is preserved.
	sort.Slice(cands, func(i, j int) bool { return cands[i].mod > cands[j].mod })
	if len(cands) > 120 {
		cands = cands[:120]
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].mod < cands[j].mod })

	totalAdded := 0
	for _, c := range cands {
		w.mu.Lock()
		prev, seen := w.files[c.path]
		w.mu.Unlock()
		if seen && prev.size == c.size && prev.modTime == c.mod {
			continue
		}
		n := parser(c.path)
		totalAdded += n
		w.mu.Lock()
		w.files[c.path] = fileState{size: c.size, modTime: c.mod}
		w.mu.Unlock()
	}
	return totalAdded
}

func (w *Watcher) parseCodexFile(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()

	cfg := w.cfgMgr.Get()
	var (
		sessionKey     = shortHash(path)
		sessionTitle   = ""
		modelName      = "codex"
		providerName   = "Codex (Direct)"
		timeline       []inspector.TimelineItem
		turnRespItems  []inspector.TimelineItem
		added          = 0
		turnSeq        = 0
		sawUsageRecord = false
	)

	recordUsageTurn := func(tsStr, reqKey, model string, uMap map[string]any, rawPayload map[string]any) {
		if uMap == nil {
			return
		}
		if model != "" {
			modelName = model
		}
		reqID := "codex-" + shortHash(sessionKey+"|"+reqKey)
		if w.store.RequestExists(reqID) {
			turnRespItems = nil
			return
		}

		rawIn := num64(uMap["input_tokens"])
		cacheRead := num64(uMap["cached_input_tokens"])
		cacheWrite := num64(uMap["cache_write_input_tokens"])
		outTok := num64(uMap["output_tokens"])
		reasonTok := num64(uMap["reasoning_output_tokens"])
		totalTok := num64(uMap["total_tokens"])
		if rawIn+outTok+cacheRead+cacheWrite == 0 {
			return
		}
		uncachedIn := rawIn - cacheRead
		if uncachedIn < 0 {
			uncachedIn = rawIn
		}
		if totalTok == 0 {
			totalTok = rawIn + outTok
		}

		usage := inspector.TokenUsage{
			InputTokens:      uncachedIn,
			OutputTokens:     outTok,
			CacheWriteTokens: cacheWrite,
			CacheReadTokens:  cacheRead,
			ReasoningTokens:  reasonTok,
			TotalTokens:      totalTok,
		}

		ts := parseTS(tsStr)
		if sessionTitle == "" {
			sessionTitle = "Codex " + sessionKey[:minInt(8, len(sessionKey))]
		}
		sid, _ := w.store.ResolveExactSession("default", "codex", "codex-"+shortHash(sessionKey), sessionTitle, ts)
		costUSD, savedUSD := config.EstimateCost(modelName, nil, cfg.PricingOverrides, usage.InputTokens, usage.OutputTokens, usage.CacheWriteTokens, usage.CacheReadTokens)

		anatomy := buildAnatomyFromTimeline(timeline, usage.EffectiveInputTokens())
		rec := storage.RequestRecord{
			ID:               reqID,
			SessionID:        sid,
			ProfileSlug:      "default",
			ClientType:       "codex",
			ProtocolIn:       "openai",
			ProtocolOut:      "openai",
			ProviderID:       "local-codex",
			ProviderName:     providerName,
			ModelRequested:   modelName,
			ModelActual:      modelName,
			Endpoint:         "local://codex/sessions",
			StatusCode:       200,
			Stream:           true,
			InputTokens:      usage.InputTokens,
			OutputTokens:     usage.OutputTokens,
			CacheWriteTokens: usage.CacheWriteTokens,
			CacheReadTokens:  usage.CacheReadTokens,
			ReasoningTokens:  usage.ReasoningTokens,
			TotalTokens:      usage.TotalTokens,
			CacheHitRate:     usage.CacheHitRate(),
			CostUSD:          costUSD,
			CacheSavedUSD:    savedUSD,
			CtxSystemTokens:  anatomy.SystemTokens,
			CtxToolsTokens:   anatomy.ToolsTokens,
			CtxHistoryTokens: anatomy.HistoryTokens,
			CtxCurrentTokens: anatomy.CurrentTokens,
			CreatedAt:        ts,
		}

		storedTL := compactTimelineForStorage(timeline)
		reqJSON, respJSON := buildSeparatedBodies(timeline, turnRespItems, rawPayload)
		turnRespItems = nil

		payload := &storage.RequestPayload{
			RequestID:       reqID,
			RequestHeaders:  map[string]string{"X-Shande-Source": "codex-local-jsonl", "X-Codex-File": filepath.Base(path)},
			RequestBody:     reqJSON,
			ResponseHeaders: map[string]string{"X-Shande-Source": "codex-local-jsonl", "X-Model": modelName},
			ResponseBody:    respJSON,
			Timeline:        storedTL,
		}

		if inserted, iErr := w.store.RecordRequestIfNotExists(rec, payload); iErr == nil && inserted {
			added++
			if w.hub != nil {
				w.hub.Broadcast("request_completed", rec)
			}
		}
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 128*1024), 16*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev struct {
			Timestamp string         `json:"timestamp"`
			Type      string         `json:"type"`
			Payload   map[string]any `json:"payload"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil || ev.Payload == nil {
			continue
		}

		switch ev.Type {
		case "session_meta":
			if sid, ok := ev.Payload["session_id"].(string); ok && sid != "" {
				sessionKey = sid
			} else if id, ok := ev.Payload["id"].(string); ok && id != "" {
				sessionKey = id
			}
			if mp, ok := ev.Payload["model_provider"].(string); ok && mp != "" {
				providerName = "Codex (" + mp + ")"
			}
			if bi, ok := ev.Payload["base_instructions"].(map[string]any); ok {
				if txt, ok := bi["text"].(string); ok && txt != "" {
					timeline = append(timeline, inspector.TimelineItem{
						Role: "system", Content: txt, EstToken: inspector.EstimateTextTokens(txt), Source: "request",
					})
				}
			} else if biStr, ok := ev.Payload["base_instructions"].(string); ok && biStr != "" {
				timeline = append(timeline, inspector.TimelineItem{
					Role: "system", Content: biStr, EstToken: inspector.EstimateTextTokens(biStr), Source: "request",
				})
			}

		case "turn_context":
			if m, ok := ev.Payload["model"].(string); ok && m != "" {
				modelName = m
			}

		case "response_item":
			pType, _ := ev.Payload["type"].(string)
			switch pType {
			case "message":
				role, _ := ev.Payload["role"].(string)
				txt := extractAnyText(ev.Payload["content"])
				if txt == "" {
					continue
				}
				if role == "developer" {
					role = "system"
				}
				src := "request"
				if role == "assistant" {
					src = "response"
				}
				if role == "user" && sessionTitle == "" {
					sessionTitle = cleanTitle(txt)
				}
				it := inspector.TimelineItem{Role: role, Content: txt, EstToken: inspector.EstimateTextTokens(txt), Source: src}
				timeline = append(timeline, it)
				if src == "response" {
					turnRespItems = append(turnRespItems, it)
				}
			case "reasoning":
				txt := extractAnyText(ev.Payload["summary"])
				if txt != "" {
					it := inspector.TimelineItem{Role: "thinking", Content: txt, EstToken: inspector.EstimateTextTokens(txt), Source: "response"}
					timeline = append(timeline, it)
					turnRespItems = append(turnRespItems, it)
				}
			case "function_call":
				name, _ := ev.Payload["name"].(string)
				callID, _ := ev.Payload["call_id"].(string)
				args, _ := ev.Payload["arguments"].(string)
				it := inspector.TimelineItem{Role: "tool_use", Name: name, CallID: callID, Content: args, EstToken: inspector.EstimateTextTokens(args) + 10, Source: "response"}
				timeline = append(timeline, it)
				turnRespItems = append(turnRespItems, it)
			case "web_search_call":
				act, _ := json.MarshalIndent(ev.Payload["action"], "", "  ")
				it := inspector.TimelineItem{Role: "tool_use", Name: "web_search", Content: string(act), EstToken: inspector.EstimateTextTokens(string(act)) + 10, Source: "response"}
				timeline = append(timeline, it)
				turnRespItems = append(turnRespItems, it)
			case "function_call_output":
				callID, _ := ev.Payload["call_id"].(string)
				out := extractAnyText(ev.Payload["output"])
				timeline = append(timeline, inspector.TimelineItem{
					Role: "tool_result", CallID: callID, Content: out, EstToken: inspector.EstimateTextTokens(out) + 8, Source: "request",
				})
			}

		case "token_usage_record":
			sawUsageRecord = true
			turnSeq++
			uMap, _ := ev.Payload["usage"].(map[string]any)
			if uMap == nil {
				uMap, _ = ev.Payload["turn_token_usage"].(map[string]any)
			}
			m, _ := ev.Payload["model"].(string)
			respID, _ := ev.Payload["response_id"].(string)
			recordUsageTurn(ev.Timestamp, respID+"|"+fmt.Sprint(turnSeq), m, uMap, ev.Payload)

		case "event_msg":
			// Fallback for older Codex CLI builds that emit event_msg:token_count instead of token_usage_record
			if !sawUsageRecord && ev.Payload["type"] == "token_count" {
				if info, ok := ev.Payload["info"].(map[string]any); ok {
					if lastU, ok := info["last_token_usage"].(map[string]any); ok {
						turnSeq++
						recordUsageTurn(ev.Timestamp, "tc|"+ev.Timestamp+"|"+fmt.Sprint(turnSeq), modelName, lastU, ev.Payload)
					}
				}
			}
		}
	}
	return added
}

func (w *Watcher) parseClaudeFile(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()

	cfg := w.cfgMgr.Get()

	// Claude Code emits multiple JSONL rows per API response (one per content block: thinking, text, tool_use)
	// sharing the same message.id and repeating message.usage. Group by message.id so we NEVER 2.5x-3x double-count!
	type claudeTurn struct {
		msgID     string
		model     string
		timestamp string
		usage     map[string]any
		items     []inspector.TimelineItem
		rawMsg    map[string]any
		tlBefore  []inspector.TimelineItem
	}

	var (
		sessionKey   = shortHash(path)
		sessionTitle = ""
		timeline     []inspector.TimelineItem
		turnOrder    []string
		turnsByID    = map[string]*claudeTurn{}
	)

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 128*1024), 16*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev struct {
			Type      string         `json:"type"`
			UUID      string         `json:"uuid"`
			SessionID string         `json:"sessionId"`
			Timestamp string         `json:"timestamp"`
			Message   map[string]any `json:"message"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil || ev.Message == nil {
			continue
		}
		if ev.SessionID != "" {
			sessionKey = ev.SessionID
		}

		if ev.Type == "user" {
			items := extractClaudeBlocks("user", "request", ev.Message["content"])
			for _, it := range items {
				if it.Role == "user" && sessionTitle == "" && strings.TrimSpace(it.Content) != "" {
					sessionTitle = cleanTitle(it.Content)
				}
				timeline = append(timeline, it)
			}
			continue
		}

		if ev.Type == "assistant" {
			model, _ := ev.Message["model"].(string)
			if model == "" || model == "<synthetic>" {
				continue
			}
			uMap, _ := ev.Message["usage"].(map[string]any)
			if uMap == nil {
				continue
			}
			items := extractClaudeBlocks("assistant", "response", ev.Message["content"])
			msgID, _ := ev.Message["id"].(string)
			if msgID == "" {
				msgID = ev.UUID
			}
			if msgID == "" {
				continue
			}

			ct, exists := turnsByID[msgID]
			if !exists {
				ct = &claudeTurn{
					msgID:     msgID,
					model:     model,
					timestamp: ev.Timestamp,
					tlBefore:  append([]inspector.TimelineItem{}, timeline...),
				}
				turnsByID[msgID] = ct
				turnOrder = append(turnOrder, msgID)
			}
			ct.usage = uMap
			ct.rawMsg = ev.Message
			if ev.Timestamp != "" {
				ct.timestamp = ev.Timestamp
			}
			ct.items = append(ct.items, items...)
			timeline = append(timeline, items...)
		}
	}

	added := 0
	for _, msgID := range turnOrder {
		ct := turnsByID[msgID]
		inTok := num64(ct.usage["input_tokens"])
		outTok := num64(ct.usage["output_tokens"])
		cwTok := num64(ct.usage["cache_creation_input_tokens"])
		crTok := num64(ct.usage["cache_read_input_tokens"])
		if inTok+outTok+cwTok+crTok == 0 {
			continue
		}

		reqID := "claude-" + shortHash(sessionKey+"|"+msgID)
		if w.store.RequestExists(reqID) {
			continue
		}

		var reasonTok int64
		for _, it := range ct.items {
			if it.Role == "thinking" {
				reasonTok += it.EstToken
			}
		}
		usage := inspector.TokenUsage{
			InputTokens:      inTok,
			OutputTokens:     outTok,
			CacheWriteTokens: cwTok,
			CacheReadTokens:  crTok,
			ReasoningTokens:  reasonTok,
		}
		usage.Normalize()

		ts := parseTS(ct.timestamp)
		if sessionTitle == "" {
			sessionTitle = "Claude Code " + sessionKey[:minInt(8, len(sessionKey))]
		}
		sid, _ := w.store.ResolveExactSession("default", "claude-code", "claude-"+shortHash(sessionKey), sessionTitle, ts)
		costUSD, savedUSD := config.EstimateCost(ct.model, nil, cfg.PricingOverrides, usage.InputTokens, usage.OutputTokens, usage.CacheWriteTokens, usage.CacheReadTokens)

		fullTL := append(append([]inspector.TimelineItem{}, ct.tlBefore...), ct.items...)
		storedTL := compactTimelineForStorage(fullTL)
		anatomy := buildAnatomyFromTimeline(ct.tlBefore, usage.EffectiveInputTokens())
		reqJSON, respJSON := buildSeparatedBodies(ct.tlBefore, ct.items, ct.rawMsg)

		rec := storage.RequestRecord{
			ID:               reqID,
			SessionID:        sid,
			ProfileSlug:      "default",
			ClientType:       "claude-code",
			ProtocolIn:       "anthropic",
			ProtocolOut:      "anthropic",
			ProviderID:       "local-claude",
			ProviderName:     "Claude Code (Direct)",
			ModelRequested:   ct.model,
			ModelActual:      ct.model,
			Endpoint:         "local://claude/projects",
			StatusCode:       200,
			Stream:           true,
			InputTokens:      usage.InputTokens,
			OutputTokens:     usage.OutputTokens,
			CacheWriteTokens: usage.CacheWriteTokens,
			CacheReadTokens:  usage.CacheReadTokens,
			ReasoningTokens:  usage.ReasoningTokens,
			TotalTokens:      usage.TotalTokens,
			CacheHitRate:     usage.CacheHitRate(),
			CostUSD:          costUSD,
			CacheSavedUSD:    savedUSD,
			CtxSystemTokens:  anatomy.SystemTokens,
			CtxToolsTokens:   anatomy.ToolsTokens,
			CtxHistoryTokens: anatomy.HistoryTokens,
			CtxCurrentTokens: anatomy.CurrentTokens,
			CreatedAt:        ts,
		}

		payload := &storage.RequestPayload{
			RequestID:       reqID,
			RequestHeaders:  map[string]string{"X-Shande-Source": "claude-local-jsonl", "X-Claude-File": filepath.Base(path)},
			RequestBody:     reqJSON,
			ResponseHeaders: map[string]string{"X-Shande-Source": "claude-local-jsonl", "X-Model": ct.model},
			ResponseBody:    respJSON,
			Timeline:        storedTL,
		}

		if inserted, iErr := w.store.RecordRequestIfNotExists(rec, payload); iErr == nil && inserted {
			added++
			if w.hub != nil {
				w.hub.Broadcast("request_completed", rec)
			}
		}
	}
	return added
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "\n…(truncated)"
}

// compactTimelineForStorage caps stored timeline depth and per-item content length to prevent O(N^2) SQLite bloat
// while preserving exact EstToken values for Token Inspector display.
func compactTimelineForStorage(tl []inspector.TimelineItem) []inspector.TimelineItem {
	const maxItems = 24
	const maxItemRunes = 3500
	var out []inspector.TimelineItem
	start := 0
	if len(tl) > maxItems {
		elided := len(tl) - maxItems
		var elidedTok int64
		for i := 0; i < elided; i++ {
			elidedTok += tl[i].EstToken
		}
		out = append(out, inspector.TimelineItem{
			Role:     "system",
			Name:     "history_summary",
			Content:  fmt.Sprintf("... %d earlier context items elided to keep local DB compact (~%d tok; view earlier turns in Sessions tab)", elided, elidedTok),
			EstToken: elidedTok,
			Source:   "request",
		})
		start = elided
	}
	for i := start; i < len(tl); i++ {
		it := tl[i]
		it.Content = truncateRunes(it.Content, maxItemRunes)
		out = append(out, it)
	}
	return out
}

func buildSeparatedBodies(inputTL []inspector.TimelineItem, respItems []inspector.TimelineItem, rawMeta map[string]any) (string, string) {
	// Store only a compact window of the latest input items in RequestBody (full turn timeline is in Timeline)
	// so multi-turn agent loops do not cause O(N^2) SQLite bloat.
	const maxReqMsgs = 8
	filtered := make([]inspector.TimelineItem, 0, len(inputTL))
	for _, it := range inputTL {
		if it.Source == "response" && it.Role == "thinking" {
			continue
		}
		filtered = append(filtered, it)
	}
	start := 0
	if len(filtered) > maxReqMsgs {
		start = len(filtered) - maxReqMsgs
	}
	reqMsgs := make([]map[string]any, 0, len(filtered)-start)
	for i := start; i < len(filtered); i++ {
		it := filtered[i]
		reqMsgs = append(reqMsgs, map[string]any{
			"role":       it.Role,
			"name":       it.Name,
			"est_tokens": it.EstToken,
			"content":    truncateRunes(it.Content, 2000),
		})
	}
	reqBytes, _ := json.MarshalIndent(map[string]any{
		"source":                "local-session-log",
		"total_context_items":   len(filtered),
		"omitted_earlier_items": start,
		"recent_messages":       reqMsgs,
	}, "", "  ")

	compactResp := make([]inspector.TimelineItem, 0, len(respItems))
	for _, it := range respItems {
		it.Content = truncateRunes(it.Content, 4000)
		compactResp = append(compactResp, it)
	}
	respObj := map[string]any{
		"output": compactResp,
		"meta":   rawMeta,
	}
	respBytes, _ := json.MarshalIndent(respObj, "", "  ")
	return string(reqBytes), string(respBytes)
}

func extractClaudeBlocks(defaultRole, source string, content any) []inspector.TimelineItem {
	switch c := content.(type) {
	case string:
		if strings.TrimSpace(c) == "" {
			return nil
		}
		return []inspector.TimelineItem{{Role: defaultRole, Content: c, EstToken: inspector.EstimateTextTokens(c), Source: source}}
	case []any:
		var out []inspector.TimelineItem
		for _, raw := range c {
			b, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			bt, _ := b["type"].(string)
			switch bt {
			case "text":
				if txt, ok := b["text"].(string); ok && txt != "" {
					out = append(out, inspector.TimelineItem{Role: defaultRole, Content: txt, EstToken: inspector.EstimateTextTokens(txt), Source: source})
				}
			case "thinking":
				if txt, ok := b["thinking"].(string); ok && txt != "" {
					out = append(out, inspector.TimelineItem{Role: "thinking", Content: txt, EstToken: inspector.EstimateTextTokens(txt), Source: source})
				}
			case "tool_use":
				name, _ := b["name"].(string)
				id, _ := b["id"].(string)
				inp, _ := json.MarshalIndent(b["input"], "", "  ")
				out = append(out, inspector.TimelineItem{Role: "tool_use", Name: name, CallID: id, Content: string(inp), EstToken: inspector.EstimateTextTokens(string(inp)) + 10, Source: source})
			case "tool_result":
				id, _ := b["tool_use_id"].(string)
				txt := extractAnyText(b["content"])
				out = append(out, inspector.TimelineItem{Role: "tool_result", CallID: id, Content: txt, EstToken: inspector.EstimateTextTokens(txt) + 8, Source: "request"})
			}
		}
		return out
	}
	return nil
}

// buildAnatomyFromTimeline estimates input context composition (System / Tools / History / Current Turn)
// strictly from input items (excluding current-turn response outputs) and calibrates to upstream input tokens.
func buildAnatomyFromTimeline(tl []inspector.TimelineItem, actualInput int64) inspector.ContextAnatomy {
	var a inspector.ContextAnatomy
	lastReqIdx := -1
	for i := len(tl) - 1; i >= 0; i-- {
		if tl[i].Source == "request" && tl[i].Role != "system" && tl[i].Role != "tools" {
			lastReqIdx = i
			break
		}
	}
	for i, it := range tl {
		if it.Role == "system" {
			a.SystemTokens += it.EstToken
			continue
		}
		if it.Role == "tools" {
			a.ToolsTokens += it.EstToken
			continue
		}
		// Skip current turn's own response blocks that occurred AFTER the last user/tool_result turn
		if it.Source == "response" && lastReqIdx >= 0 && i > lastReqIdx {
			continue
		}
		if i == lastReqIdx {
			a.CurrentTokens += it.EstToken
		} else {
			a.HistoryTokens += it.EstToken
		}
	}
	return inspector.CalibrateAnatomy(a, actualInput)
}

func extractAnyText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []any:
		var parts []string
		for _, item := range x {
			if m, ok := item.(map[string]any); ok {
				for _, key := range []string{"text", "input_text", "output_text", "summary_text"} {
					if s, ok := m[key].(string); ok && s != "" {
						parts = append(parts, s)
					}
				}
				if c, ok := m["content"]; ok {
					if s := extractAnyText(c); s != "" {
						parts = append(parts, s)
					}
				}
			} else if s, ok := item.(string); ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

func num64(v any) int64 {
	if f, ok := v.(float64); ok {
		return int64(f)
	}
	return 0
}

func parseTS(s string) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC()
	}
	return time.Now().UTC()
}

var (
	reXMLBlocks = []*regexp.Regexp{
		regexp.MustCompile(`(?is)<environment_context>.*?</environment_context>`),
		regexp.MustCompile(`(?is)<system-reminder>.*?</system-reminder>`),
		regexp.MustCompile(`(?is)<local-command-caveat>.*?</local-command-caveat>`),
		regexp.MustCompile(`(?is)<command-name>.*?</command-name>`),
		regexp.MustCompile(`(?is)<command-message>.*?</command-message>`),
		regexp.MustCompile(`(?is)<command-args>.*?</command-args>`),
		regexp.MustCompile(`(?is)<permissions\s+instructions>.*?</permissions\s+instructions>`),
		regexp.MustCompile(`(?is)<instructions>.*?</instructions>`),
		regexp.MustCompile(`(?is)<turn_aborted>.*?</turn_aborted>`),
	}
	reXMLTag = regexp.MustCompile(`(?is)</?(environment_context|system-reminder|local-command-caveat|command-name|command-message|command-args|permissions\s+instructions|instructions|turn_aborted|cwd|shell|current_date|timezone)[^>]*>`)
)

func cleanTitle(s string) string {
	for _, re := range reXMLBlocks {
		s = re.ReplaceAllString(s, " ")
	}
	s = reXMLTag.ReplaceAllString(s, " ")
	s = strings.TrimSpace(strings.Join(strings.Fields(strings.ReplaceAll(s, "\n", " ")), " "))
	// Require at least 2 meaningful letters/digits/CJK runes so punctuation-only inputs like "," are skipped
	meaningful := 0
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			meaningful++
		}
	}
	if meaningful < 2 {
		return ""
	}
	r := []rune(s)
	if len(r) > 80 {
		return string(r[:80]) + "…"
	}
	return s
}

func shortHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:8])
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
