package localwatch

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shande/shande-switch/core/internal/config"
	"github.com/shande/shande-switch/core/internal/inspector"
	"github.com/shande/shande-switch/core/internal/storage"
)

// findNewestMatching returns the most recently modified file matching any of the given glob patterns.
func findNewestMatching(dir string, patterns ...string) string {
	var best string
	var bestMod int64
	for _, pat := range patterns {
		matches, _ := filepath.Glob(filepath.Join(dir, pat))
		for _, m := range matches {
			fi, err := os.Stat(m)
			if err != nil || fi.IsDir() || fi.Size() == 0 {
				continue
			}
			mod := fi.ModTime().UnixNano()
			if walFi, wErr := os.Stat(m + "-wal"); wErr == nil && walFi.ModTime().UnixNano() > mod {
				mod = walFi.ModTime().UnixNano()
			}
			if best == "" || mod > bestMod {
				best = m
				bestMod = mod
			}
		}
	}
	return best
}

// sqliteWatermark tracks combined size and newest modtime across both main .sqlite and -wal files
// so live SQLite WAL-mode writes trigger immediate re-scans before checkpointing.
func sqliteWatermark(paths ...string) fileState {
	var st fileState
	for _, p := range paths {
		if p == "" {
			continue
		}
		for _, candidate := range []string{p, p + "-wal"} {
			if fi, err := os.Stat(candidate); err == nil {
				st.size += fi.Size()
				if mod := fi.ModTime().UnixNano(); mod > st.modTime {
					st.modTime = mod
				}
			}
		}
	}
	return st
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func formatCodexSourceLabel(source, modelProvider string) string {
	src := strings.TrimSpace(source)
	if strings.HasPrefix(src, "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(src), &obj) == nil {
			if sub, ok := obj["subagent"].(map[string]any); ok {
				if ts, ok := sub["thread_spawn"].(map[string]any); ok {
					if nick, ok := ts["agent_nickname"].(string); ok && nick != "" {
						src = "subagent:" + nick
					} else {
						src = "subagent"
					}
				} else {
					src = "subagent"
				}
			} else {
				src = "agent"
			}
		} else {
			src = "agent"
		}
	}
	if src == "" {
		src = "vscode"
	}
	if modelProvider != "" {
		return fmt.Sprintf("Codex (%s/%s)", src, modelProvider)
	}
	return fmt.Sprintf("Codex (%s)", src)
}

// scanCodexSQLite reads ~/.codex/state_*.sqlite + ~/.codex/thread_history_*.sqlite in read-only mode
// to capture VS Code Codex Extension / Codex Desktop threads whose .jsonl rollout files were pruned or not written.
func (w *Watcher) scanCodexSQLite(codexDir string, cutoff time.Time) int {
	statePath := findNewestMatching(codexDir, "state_*.sqlite", "state.sqlite")
	if statePath == "" {
		return 0
	}
	histPath := findNewestMatching(codexDir, "thread_history_*.sqlite", "thread_history.sqlite")

	wm := sqliteWatermark(statePath, histPath)
	if wm.size == 0 {
		return 0
	}
	w.mu.Lock()
	prev, seen := w.files[statePath]
	w.mu.Unlock()
	if seen && prev.size == wm.size && prev.modTime == wm.modTime {
		return 0
	}

	stateDSN := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(2000)", filepath.ToSlash(statePath))
	stateDB, err := sql.Open("sqlite", stateDSN)
	if err != nil {
		return 0
	}
	defer stateDB.Close()

	var histDB *sql.DB
	if histPath != "" {
		histDSN := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(2000)", filepath.ToSlash(histPath))
		if db, oErr := sql.Open("sqlite", histDSN); oErr == nil {
			histDB = db
			defer histDB.Close()
		}
	}

	cutoffUnix := cutoff.Unix()
	rows, err := stateDB.Query(`
		SELECT id, rollout_path, created_at, updated_at, source, model_provider, COALESCE(model, ''), title, tokens_used
		FROM threads
		WHERE tokens_used > 0 AND updated_at >= ?
		ORDER BY updated_at DESC
		LIMIT 80
	`, cutoffUnix)
	if err != nil {
		return 0
	}
	defer rows.Close()

	type threadRow struct {
		id            string
		rolloutPath   string
		createdAt     int64
		updatedAt     int64
		source        string
		modelProvider string
		model         string
		title         string
		tokensUsed    int64
	}
	var threads []threadRow
	for rows.Next() {
		var tr threadRow
		if rows.Scan(&tr.id, &tr.rolloutPath, &tr.createdAt, &tr.updatedAt, &tr.source, &tr.modelProvider, &tr.model, &tr.title, &tr.tokensUsed) == nil {
			threads = append(threads, tr)
		}
	}

	cfg := w.cfgMgr.Get()
	added := 0

	for _, tr := range threads {
		fp := "codex-" + shortHash(tr.id)
		// Prevent double-counting: if this thread was ALREADY ingested from JSONL ("codex-..."), never re-ingest from SQLite
		// even if Codex later pruned the rollout file!
		if w.store.HasRequestsWithPrefixForFingerprint("default", fp, "codex-") {
			continue
		}

		model := tr.model
		if model == "" {
			model = "codex"
		}
		provLabel := formatCodexSourceLabel(tr.source, tr.modelProvider)
		title := cleanTitle(tr.title)
		if title == "" {
			title = "Codex " + tr.id[:minInt(8, len(tr.id))]
		}

		// Load turns + items from thread_history_*.sqlite if available
		turns := loadCodexSQLiteTurns(histDB, tr.id)
		summaryReqID := "codexdb-" + shortHash(tr.id+"|summary")
		if len(turns) == 0 {
			// Fallback: single summary record for threads whose history items are absent
			if w.store.RequestExists(summaryReqID) {
				continue
			}
			ts := time.Unix(tr.updatedAt, 0).UTC()
			sid, _ := w.store.ResolveExactSession("default", "codex", fp, title, ts)
			// Realistic Codex split: ~75% cache_read, ~23% uncached input, ~2% output
			outTok := maxInt64(1, int64(float64(tr.tokensUsed)*0.02))
			inAll := maxInt64(0, tr.tokensUsed-outTok)
			cacheRead := int64(float64(inAll) * 0.75)
			inTok := inAll - cacheRead
			usage := inspector.TokenUsage{InputTokens: inTok, OutputTokens: outTok, CacheReadTokens: cacheRead}
			usage.Normalize()
			costUSD, savedUSD := config.EstimateCost(model, nil, cfg.PricingOverrides, usage.InputTokens, usage.OutputTokens, 0, usage.CacheReadTokens)
			rec := storage.RequestRecord{
				ID:               summaryReqID,
				SessionID:        sid,
				ProfileSlug:      "default",
				ClientType:       "codex",
				ProtocolIn:       "openai",
				ProtocolOut:      "openai",
				ProviderID:       "local-codex-db",
				ProviderName:     provLabel,
				ModelRequested:   model,
				ModelActual:      model,
				Endpoint:         "local://codex/state_sqlite",
				StatusCode:       200,
				Stream:           true,
				InputTokens:      usage.InputTokens,
				OutputTokens:     usage.OutputTokens,
				CacheReadTokens:  usage.CacheReadTokens,
				TotalTokens:      usage.TotalTokens,
				CacheHitRate:     usage.CacheHitRate(),
				CostUSD:          costUSD,
				CacheSavedUSD:    savedUSD,
				CtxCurrentTokens: usage.EffectiveInputTokens(),
				CreatedAt:        ts,
			}
			tl := []inspector.TimelineItem{{Role: "user", Content: title, EstToken: inspector.EstimateTextTokens(title), Source: "request"}}
			if ins, iErr := w.store.RecordRequestIfNotExists(rec, &storage.RequestPayload{
				RequestID:       summaryReqID,
				RequestHeaders:  map[string]string{"X-Shande-Source": "codex-state-sqlite", "X-Codex-Source": tr.source},
				RequestBody:     fmt.Sprintf(`{"thread_id":%q,"title":%q,"tokens_used":%d}`, tr.id, title, tr.tokensUsed),
				ResponseHeaders: map[string]string{"X-Shande-Source": "codex-state-sqlite"},
				ResponseBody:    fmt.Sprintf(`{"tokens_used":%d}`, tr.tokensUsed),
				Timeline:        tl,
			}); iErr == nil && ins {
				added++
				if w.hub != nil {
					w.hub.Broadcast("request_completed", rec)
				}
			}
			continue
		}

		// If a fallback summary row existed earlier before turns materialized, remove it to prevent double-counting
		if w.store.RequestExists(summaryReqID) {
			_ = w.store.DeleteRequest(summaryReqID)
		}

		// Distribute thread total tokens proportionally across turns using item weights
		var totalWeight int64
		turnWeights := make([]int64, len(turns))
		var cumulativeTL []inspector.TimelineItem

		for i, tn := range turns {
			var wEst int64 = 100
			for _, it := range tn.items {
				wEst += it.EstToken
			}
			turnWeights[i] = wEst + int64(i)*250
			totalWeight += turnWeights[i]
		}
		if totalWeight <= 0 {
			totalWeight = int64(len(turns))
		}

		for i, tn := range turns {
			var turnReqItems, turnRespItems []inspector.TimelineItem
			var respEst int64
			for _, it := range tn.items {
				if it.Source == "response" {
					turnRespItems = append(turnRespItems, it)
					respEst += it.EstToken
				} else {
					turnReqItems = append(turnReqItems, it)
				}
			}
			inputSnapshot := append(append([]inspector.TimelineItem{}, cumulativeTL...), turnReqItems...)
			fullTL := append(append([]inspector.TimelineItem{}, inputSnapshot...), turnRespItems...)
			cumulativeTL = fullTL

			reqID := "codexdb-" + shortHash(tr.id+"|"+tn.turnID)
			if w.store.RequestExists(reqID) {
				continue
			}

			turnTotal := maxInt64(1, int64(float64(tr.tokensUsed)*(float64(turnWeights[i])/float64(totalWeight))))
			// Use actual estimated response tokens capped conservatively at 12% of turn total (matching real Codex ~1-5%)
			maxOut := maxInt64(1, int64(float64(turnTotal)*0.12))
			outTok := respEst
			if outTok <= 0 && len(turnRespItems) > 0 {
				outTok = maxInt64(1, int64(float64(turnTotal)*0.02))
			}
			if outTok > maxOut {
				outTok = maxOut
			}
			inAll := maxInt64(0, turnTotal-outTok)
			// Turn 0 is cold prompt; subsequent agent turns reuse ~78% cached prefix (matching real Codex telemetry)
			var cacheRead int64
			if i > 0 && inAll > 200 {
				cacheRead = int64(float64(inAll) * 0.78)
			}
			inTok := inAll - cacheRead

			var reasonTok int64
			for _, it := range turnRespItems {
				if it.Role == "thinking" {
					reasonTok += it.EstToken
				}
			}
			usage := inspector.TokenUsage{
				InputTokens:     inTok,
				OutputTokens:    outTok,
				CacheReadTokens: cacheRead,
				ReasoningTokens: reasonTok,
			}
			usage.Normalize()

			ts := time.Unix(tr.updatedAt, 0).UTC()
			if tn.startedAt > 0 {
				if tn.startedAt > 1e12 {
					ts = time.UnixMilli(tn.startedAt).UTC()
				} else {
					ts = time.Unix(tn.startedAt, 0).UTC()
				}
			}

			sid, _ := w.store.ResolveExactSession("default", "codex", fp, title, ts)
			costUSD, savedUSD := config.EstimateCost(model, nil, cfg.PricingOverrides, usage.InputTokens, usage.OutputTokens, 0, usage.CacheReadTokens)
			anatomy := buildAnatomyFromTimeline(inputSnapshot, usage.EffectiveInputTokens())
			storedTL := compactTimelineForStorage(fullTL)
			reqJSON, respJSON := buildSeparatedBodies(inputSnapshot, turnRespItems, map[string]any{
				"thread_id":   tr.id,
				"turn_id":     tn.turnID,
				"source":      tr.source,
				"duration_ms": tn.durationMs,
			})

			rec := storage.RequestRecord{
				ID:               reqID,
				SessionID:        sid,
				ProfileSlug:      "default",
				ClientType:       "codex",
				ProtocolIn:       "openai",
				ProtocolOut:      "openai",
				ProviderID:       "local-codex-db",
				ProviderName:     provLabel,
				ModelRequested:   model,
				ModelActual:      model,
				Endpoint:         "local://codex/thread_history",
				StatusCode:       200,
				Stream:           true,
				DurationMs:       tn.durationMs,
				InputTokens:      usage.InputTokens,
				OutputTokens:     usage.OutputTokens,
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
				RequestHeaders:  map[string]string{"X-Shande-Source": "codex-thread-history-sqlite", "X-Codex-Source": tr.source},
				RequestBody:     reqJSON,
				ResponseHeaders: map[string]string{"X-Shande-Source": "codex-thread-history-sqlite", "X-Model": model},
				ResponseBody:    respJSON,
				Timeline:        storedTL,
			}

			if ins, iErr := w.store.RecordRequestIfNotExists(rec, payload); iErr == nil && ins {
				added++
				if w.hub != nil {
					w.hub.Broadcast("request_completed", rec)
				}
			}
		}
	}

	w.mu.Lock()
	w.files[statePath] = wm
	w.mu.Unlock()
	return added
}

type codexSQLiteTurn struct {
	turnID     string
	startedAt  int64
	durationMs int64
	items      []inspector.TimelineItem
}

func loadCodexSQLiteTurns(histDB *sql.DB, threadID string) []codexSQLiteTurn {
	if histDB == nil {
		return nil
	}
	tRows, err := histDB.Query(`
		SELECT turn_id, COALESCE(started_at, 0), COALESCE(duration_ms, 0)
		FROM thread_turns
		WHERE thread_id = ?
		ORDER BY rollout_ordinal ASC
	`, threadID)
	if err != nil {
		return nil
	}
	defer tRows.Close()

	var turns []codexSQLiteTurn
	idxByTurn := map[string]int{}
	for tRows.Next() {
		var tn codexSQLiteTurn
		if tRows.Scan(&tn.turnID, &tn.startedAt, &tn.durationMs) == nil {
			idxByTurn[tn.turnID] = len(turns)
			turns = append(turns, tn)
		}
	}
	if len(turns) == 0 {
		return nil
	}

	iRows, err := histDB.Query(`
		SELECT turn_id, item_type, item_json
		FROM thread_items
		WHERE thread_id = ?
		ORDER BY rollout_ordinal ASC, created_at_ms ASC
	`, threadID)
	if err != nil {
		return turns
	}
	defer iRows.Close()

	for iRows.Next() {
		var turnID, itemType, itemJSON string
		if iRows.Scan(&turnID, &itemType, &itemJSON) != nil {
			continue
		}
		idx, ok := idxByTurn[turnID]
		if !ok {
			continue
		}
		parsed := parseCodexHistoryItem(itemType, itemJSON)
		if len(parsed) > 0 {
			turns[idx].items = append(turns[idx].items, parsed...)
		}
	}
	return turns
}

func parseCodexHistoryItem(itemType, rawJSON string) []inspector.TimelineItem {
	var obj map[string]any
	if json.Unmarshal([]byte(rawJSON), &obj) != nil {
		return nil
	}
	switch itemType {
	case "userMessage":
		txt := extractAnyText(obj["content"])
		if txt == "" {
			return nil
		}
		return []inspector.TimelineItem{{Role: "user", Content: txt, EstToken: inspector.EstimateTextTokens(txt), Source: "request"}}
	case "agentMessage":
		txt, _ := obj["text"].(string)
		if txt == "" {
			return nil
		}
		return []inspector.TimelineItem{{Role: "assistant", Content: txt, EstToken: inspector.EstimateTextTokens(txt), Source: "response"}}
	case "reasoning":
		txt := extractAnyText(obj["summary"])
		if txt == "" {
			txt = extractAnyText(obj["content"])
		}
		if txt == "" {
			return nil
		}
		return []inspector.TimelineItem{{Role: "thinking", Content: txt, EstToken: inspector.EstimateTextTokens(txt), Source: "response"}}
	case "commandExecution":
		cmd, _ := obj["command"].(string)
		out, _ := obj["aggregatedOutput"].(string)
		var items []inspector.TimelineItem
		if cmd != "" {
			items = append(items, inspector.TimelineItem{Role: "tool_use", Name: "shell", Content: cmd, EstToken: inspector.EstimateTextTokens(cmd) + 10, Source: "response"})
		}
		if out != "" {
			if len(out) > 12000 {
				out = out[:12000] + "\n…(truncated)"
			}
			items = append(items, inspector.TimelineItem{Role: "tool_result", Name: "shell", Content: out, EstToken: inspector.EstimateTextTokens(out) + 8, Source: "request"})
		}
		return items
	case "mcpToolCall":
		srv, _ := obj["server"].(string)
		tool, _ := obj["tool"].(string)
		name := strings.Trim(srv+"."+tool, ".")
		args, _ := json.MarshalIndent(obj["arguments"], "", "  ")
		var items []inspector.TimelineItem
		items = append(items, inspector.TimelineItem{Role: "tool_use", Name: name, Content: string(args), EstToken: inspector.EstimateTextTokens(string(args)) + 10, Source: "response"})
		if res := extractAnyText(obj["result"]); res != "" {
			if len(res) > 12000 {
				res = res[:12000] + "\n…(truncated)"
			}
			items = append(items, inspector.TimelineItem{Role: "tool_result", Name: name, Content: res, EstToken: inspector.EstimateTextTokens(res) + 8, Source: "request"})
		}
		return items
	case "fileChange":
		raw, _ := json.MarshalIndent(obj["changes"], "", "  ")
		s := string(raw)
		if len(s) > 12000 {
			s = s[:12000] + "\n…(truncated)"
		}
		return []inspector.TimelineItem{{Role: "tool_use", Name: "file_change", Content: s, EstToken: inspector.EstimateTextTokens(s) + 10, Source: "response"}}
	case "webSearch":
		raw, _ := json.MarshalIndent(obj, "", "  ")
		return []inspector.TimelineItem{{Role: "tool_use", Name: "web_search", Content: string(raw), EstToken: inspector.EstimateTextTokens(string(raw)) + 8, Source: "response"}}
	}
	return nil
}
