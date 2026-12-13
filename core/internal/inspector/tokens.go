package inspector

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode"
)

// EstimateTextTokens is a fast, zero-dependency multi-script token estimator.
// Ratios are subsequently calibrated against authoritative upstream input_tokens.
func EstimateTextTokens(s string) int64 {
	if s == "" {
		return 0
	}
	var cjk, asciiWord, punct, other int64
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r):
			cjk++
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			asciiWord++
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			punct++
		default:
			other++
		}
	}
	// Heuristic: ~1.5 CJK chars/tok, ~4.0 ASCII word chars/tok, ~2.5 punct/tok, ~5.0 whitespace/other
	est := float64(cjk)/1.5 + float64(asciiWord)/4.0 + float64(punct)/2.5 + float64(other)/5.0
	if est < 1 {
		return 1
	}
	return int64(est + 0.5)
}

func EstimateJSONTokens(v any) int64 {
	if v == nil {
		return 0
	}
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	return EstimateTextTokens(string(b))
}

func DetectClientType(headers http.Header, protocol string, body map[string]any) string {
	ua := strings.ToLower(headers.Get("User-Agent"))
	if strings.Contains(ua, "claude-cli") || strings.Contains(ua, "claude-code") || headers.Get("X-Stainless-Package-Version") != "" && protocol == "anthropic" {
		if strings.Contains(ua, "claude") {
			return "claude-code"
		}
	}
	if strings.Contains(ua, "codex") || strings.Contains(ua, "openai-codex") {
		return "codex"
	}
	if protocol == "anthropic" {
		// Claude Code always injects anthropic-beta or system prompt referencing Claude Code
		if sys, ok := body["system"]; ok {
			sysStr := strings.ToLower(extractText(sys))
			if strings.Contains(sysStr, "claude code") {
				return "claude-code"
			}
		}
	}
	if _, hasInstructions := body["instructions"]; hasInstructions {
		inst := strings.ToLower(fmt.Sprint(body["instructions"]))
		if strings.Contains(inst, "codex") {
			return "codex"
		}
	}
	if strings.Contains(ua, "python") || strings.Contains(ua, "httpx") || strings.Contains(ua, "openai/python") || strings.Contains(ua, "anthropic/python") {
		return "python-sdk"
	}
	if strings.Contains(ua, "node") || strings.Contains(ua, "undici") {
		return "node-sdk"
	}
	return "custom"
}

// AnalyzeRequest extracts model, stream flag, client type, session fingerprint, context anatomy, and readable request timeline.
func AnalyzeRequest(protocol string, headers http.Header, rawBody []byte) RequestAnalysis {
	res := RequestAnalysis{
		ClientType: "custom",
	}
	if len(rawBody) == 0 {
		return res
	}
	var body map[string]any
	if err := json.Unmarshal(rawBody, &body); err != nil {
		return res
	}

	if m, ok := body["model"].(string); ok {
		res.Model = m
	}
	if st, ok := body["stream"].(bool); ok {
		res.Stream = st
	}
	res.ClientType = DetectClientType(headers, protocol, body)

	switch protocol {
	case "anthropic":
		analyzeAnthropicRequest(body, &res)
	case "openai-responses":
		analyzeOpenAIResponsesRequest(body, &res)
	default:
		analyzeOpenAIChatRequest(body, &res)
	}

	if res.SessionTitle == "" {
		res.SessionTitle = "Untitled Session"
	}
	return res
}

func analyzeAnthropicRequest(body map[string]any, res *RequestAnalysis) {
	var fpSeed strings.Builder

	// 1. System prompt
	if sys, ok := body["system"]; ok && sys != nil {
		txt := extractText(sys)
		tok := EstimateTextTokens(txt)
		res.Anatomy.SystemTokens += tok
		if txt != "" {
			res.Timeline = append(res.Timeline, TimelineItem{
				Role:     "system",
				Content:  txt,
				EstToken: tok,
				Source:   "request",
			})
			fpSeed.WriteString(truncateStr(txt, 256))
		}
	}

	// 2. Tools
	if tools, ok := body["tools"].([]any); ok && len(tools) > 0 {
		res.Anatomy.ToolCount = len(tools)
		tok := EstimateJSONTokens(tools)
		res.Anatomy.ToolsTokens += tok
		names := make([]string, 0, len(tools))
		for _, t := range tools {
			if tm, ok := t.(map[string]any); ok {
				if n, ok := tm["name"].(string); ok {
					names = append(names, n)
				}
			}
		}
		rawTools, _ := json.MarshalIndent(tools, "", "  ")
		res.Timeline = append(res.Timeline, TimelineItem{
			Role:     "tools",
			Name:     fmt.Sprintf("%d tools (%s)", len(tools), truncateStr(strings.Join(names, ", "), 120)),
			Content:  string(rawTools),
			EstToken: tok,
			Source:   "request",
		})
	}

	// 3. Messages
	msgs, _ := body["messages"].([]any)
	res.Anatomy.MessageCount = len(msgs)
	for i, rawMsg := range msgs {
		msg, ok := rawMsg.(map[string]any)
		if !ok {
			continue
		}
		role, _ := msg["role"].(string)
		isLast := i == len(msgs)-1
		items, tok := parseAnthropicContentBlocks(role, msg["content"])
		if isLast {
			res.Anatomy.CurrentTokens += tok
		} else {
			res.Anatomy.HistoryTokens += tok
		}
		res.Timeline = append(res.Timeline, items...)

		if role == "user" && res.SessionTitle == "" {
			if t := firstNonEmptyUserText(items); t != "" {
				res.SessionTitle = truncateStr(cleanSingleLine(t), 90)
				fpSeed.WriteString("|u0:")
				fpSeed.WriteString(truncateStr(t, 256))
			}
		}
	}

	res.SessionFingerprint = hashFingerprint(res.ClientType + "|" + fpSeed.String())
}

func parseAnthropicContentBlocks(role string, content any) ([]TimelineItem, int64) {
	switch c := content.(type) {
	case string:
		tok := EstimateTextTokens(c)
		return []TimelineItem{{Role: role, Content: c, EstToken: tok, Source: "request"}}, tok
	case []any:
		var items []TimelineItem
		var total int64
		for _, raw := range c {
			b, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			btype, _ := b["type"].(string)
			switch btype {
			case "text":
				txt, _ := b["text"].(string)
				tok := EstimateTextTokens(txt)
				total += tok
				items = append(items, TimelineItem{Role: role, Content: txt, EstToken: tok, Source: "request"})
			case "thinking":
				txt, _ := b["thinking"].(string)
				tok := EstimateTextTokens(txt)
				total += tok
				items = append(items, TimelineItem{Role: "thinking", Content: txt, EstToken: tok, Source: "request"})
			case "tool_use":
				name, _ := b["name"].(string)
				id, _ := b["id"].(string)
				inp, _ := json.MarshalIndent(b["input"], "", "  ")
				tok := EstimateTextTokens(name) + EstimateTextTokens(string(inp)) + 12
				total += tok
				items = append(items, TimelineItem{Role: "tool_use", Name: name, CallID: id, Content: string(inp), EstToken: tok, Source: "request"})
			case "tool_result":
				id, _ := b["tool_use_id"].(string)
				txt := extractText(b["content"])
				tok := EstimateTextTokens(txt) + 10
				total += tok
				items = append(items, TimelineItem{Role: "tool_result", CallID: id, Content: txt, EstToken: tok, Source: "request"})
			default:
				rawB, _ := json.Marshal(b)
				tok := EstimateTextTokens(string(rawB))
				total += tok
				items = append(items, TimelineItem{Role: role, Name: btype, Content: string(rawB), EstToken: tok, Source: "request"})
			}
		}
		return items, total
	default:
		txt := extractText(content)
		tok := EstimateTextTokens(txt)
		return []TimelineItem{{Role: role, Content: txt, EstToken: tok, Source: "request"}}, tok
	}
}

func analyzeOpenAIChatRequest(body map[string]any, res *RequestAnalysis) {
	var fpSeed strings.Builder

	if tools, ok := body["tools"].([]any); ok && len(tools) > 0 {
		res.Anatomy.ToolCount = len(tools)
		tok := EstimateJSONTokens(tools)
		res.Anatomy.ToolsTokens += tok
		names := make([]string, 0, len(tools))
		for _, t := range tools {
			if tm, ok := t.(map[string]any); ok {
				if fn, ok := tm["function"].(map[string]any); ok {
					if n, ok := fn["name"].(string); ok {
						names = append(names, n)
					}
				}
			}
		}
		rawTools, _ := json.MarshalIndent(tools, "", "  ")
		res.Timeline = append(res.Timeline, TimelineItem{
			Role:     "tools",
			Name:     fmt.Sprintf("%d tools (%s)", len(tools), truncateStr(strings.Join(names, ", "), 120)),
			Content:  string(rawTools),
			EstToken: tok,
			Source:   "request",
		})
	}

	msgs, _ := body["messages"].([]any)
	res.Anatomy.MessageCount = len(msgs)
	for i, rawMsg := range msgs {
		msg, ok := rawMsg.(map[string]any)
		if !ok {
			continue
		}
		role, _ := msg["role"].(string)
		txt := extractText(msg["content"])
		tok := EstimateTextTokens(txt)
		isLast := i == len(msgs)-1

		if role == "system" || role == "developer" {
			res.Anatomy.SystemTokens += tok
			fpSeed.WriteString(truncateStr(txt, 256))
			res.Timeline = append(res.Timeline, TimelineItem{Role: "system", Content: txt, EstToken: tok, Source: "request"})
			continue
		}

		if role == "tool" {
			callID, _ := msg["tool_call_id"].(string)
			name, _ := msg["name"].(string)
			if isLast {
				res.Anatomy.CurrentTokens += tok
			} else {
				res.Anatomy.HistoryTokens += tok
			}
			res.Timeline = append(res.Timeline, TimelineItem{Role: "tool_result", Name: name, CallID: callID, Content: txt, EstToken: tok, Source: "request"})
			continue
		}

		if txt != "" {
			if isLast {
				res.Anatomy.CurrentTokens += tok
			} else {
				res.Anatomy.HistoryTokens += tok
			}
			res.Timeline = append(res.Timeline, TimelineItem{Role: role, Content: txt, EstToken: tok, Source: "request"})
			if role == "user" && res.SessionTitle == "" {
				res.SessionTitle = truncateStr(cleanSingleLine(txt), 90)
				fpSeed.WriteString("|u0:")
				fpSeed.WriteString(truncateStr(txt, 256))
			}
		}

		if toolCalls, ok := msg["tool_calls"].([]any); ok {
			for _, tcRaw := range toolCalls {
				tc, ok := tcRaw.(map[string]any)
				if !ok {
					continue
				}
				id, _ := tc["id"].(string)
				fn, _ := tc["function"].(map[string]any)
				name, _ := fn["name"].(string)
				args, _ := fn["arguments"].(string)
				tcTok := EstimateTextTokens(name) + EstimateTextTokens(args) + 10
				if isLast {
					res.Anatomy.CurrentTokens += tcTok
				} else {
					res.Anatomy.HistoryTokens += tcTok
				}
				res.Timeline = append(res.Timeline, TimelineItem{Role: "tool_use", Name: name, CallID: id, Content: args, EstToken: tcTok, Source: "request"})
			}
		}
	}

	res.SessionFingerprint = hashFingerprint(res.ClientType + "|" + fpSeed.String())
}

func analyzeOpenAIResponsesRequest(body map[string]any, res *RequestAnalysis) {
	var fpSeed strings.Builder

	if inst, ok := body["instructions"].(string); ok && inst != "" {
		tok := EstimateTextTokens(inst)
		res.Anatomy.SystemTokens += tok
		fpSeed.WriteString(truncateStr(inst, 256))
		res.Timeline = append(res.Timeline, TimelineItem{Role: "system", Content: inst, EstToken: tok, Source: "request"})
	}

	if tools, ok := body["tools"].([]any); ok && len(tools) > 0 {
		res.Anatomy.ToolCount = len(tools)
		tok := EstimateJSONTokens(tools)
		res.Anatomy.ToolsTokens += tok
		rawTools, _ := json.MarshalIndent(tools, "", "  ")
		res.Timeline = append(res.Timeline, TimelineItem{
			Role:     "tools",
			Name:     fmt.Sprintf("%d tools", len(tools)),
			Content:  string(rawTools),
			EstToken: tok,
			Source:   "request",
		})
	}

	switch inp := body["input"].(type) {
	case string:
		tok := EstimateTextTokens(inp)
		res.Anatomy.CurrentTokens += tok
		res.Anatomy.MessageCount = 1
		res.SessionTitle = truncateStr(cleanSingleLine(inp), 90)
		fpSeed.WriteString("|u0:")
		fpSeed.WriteString(truncateStr(inp, 256))
		res.Timeline = append(res.Timeline, TimelineItem{Role: "user", Content: inp, EstToken: tok, Source: "request"})
	case []any:
		res.Anatomy.MessageCount = len(inp)
		for i, itemRaw := range inp {
			item, ok := itemRaw.(map[string]any)
			if !ok {
				continue
			}
			isLast := i == len(inp)-1
			itemType, _ := item["type"].(string)
			role, _ := item["role"].(string)

			switch itemType {
			case "function_call":
				name, _ := item["name"].(string)
				callID, _ := item["call_id"].(string)
				args, _ := item["arguments"].(string)
				tok := EstimateTextTokens(name) + EstimateTextTokens(args) + 10
				if isLast {
					res.Anatomy.CurrentTokens += tok
				} else {
					res.Anatomy.HistoryTokens += tok
				}
				res.Timeline = append(res.Timeline, TimelineItem{Role: "tool_use", Name: name, CallID: callID, Content: args, EstToken: tok, Source: "request"})
			case "function_call_output":
				callID, _ := item["call_id"].(string)
				out := extractText(item["output"])
				tok := EstimateTextTokens(out) + 8
				if isLast {
					res.Anatomy.CurrentTokens += tok
				} else {
					res.Anatomy.HistoryTokens += tok
				}
				res.Timeline = append(res.Timeline, TimelineItem{Role: "tool_result", CallID: callID, Content: out, EstToken: tok, Source: "request"})
			default:
				if role == "" {
					role = "user"
				}
				txt := extractText(item["content"])
				tok := EstimateTextTokens(txt)
				if role == "system" || role == "developer" {
					res.Anatomy.SystemTokens += tok
					res.Timeline = append(res.Timeline, TimelineItem{Role: "system", Content: txt, EstToken: tok, Source: "request"})
				} else {
					if isLast {
						res.Anatomy.CurrentTokens += tok
					} else {
						res.Anatomy.HistoryTokens += tok
					}
					res.Timeline = append(res.Timeline, TimelineItem{Role: role, Content: txt, EstToken: tok, Source: "request"})
					if role == "user" && res.SessionTitle == "" && txt != "" {
						res.SessionTitle = truncateStr(cleanSingleLine(txt), 90)
						fpSeed.WriteString("|u0:")
						fpSeed.WriteString(truncateStr(txt, 256))
					}
				}
			}
		}
	}

	res.SessionFingerprint = hashFingerprint(res.ClientType + "|" + fpSeed.String())
}

// CalibrateAnatomy scales estimated section tokens proportionally so their sum equals the authoritative upstream input token total.
func CalibrateAnatomy(a ContextAnatomy, actualEffectiveInput int64) ContextAnatomy {
	if actualEffectiveInput <= 0 {
		return a
	}
	estSum := a.SystemTokens + a.ToolsTokens + a.HistoryTokens + a.CurrentTokens
	if estSum <= 0 {
		a.CurrentTokens = actualEffectiveInput
		return a
	}
	ratio := float64(actualEffectiveInput) / float64(estSum)
	a.SystemTokens = int64(float64(a.SystemTokens)*ratio + 0.5)
	a.ToolsTokens = int64(float64(a.ToolsTokens)*ratio + 0.5)
	a.HistoryTokens = int64(float64(a.HistoryTokens)*ratio + 0.5)
	a.CurrentTokens = actualEffectiveInput - a.SystemTokens - a.ToolsTokens - a.HistoryTokens
	if a.CurrentTokens < 0 {
		a.CurrentTokens = 0
	}
	return a
}

func extractText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []any:
		var parts []string
		for _, item := range x {
			if m, ok := item.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					parts = append(parts, t)
				} else if t, ok := m["input_text"].(string); ok {
					parts = append(parts, t)
				} else if t, ok := m["output_text"].(string); ok {
					parts = append(parts, t)
				} else if c, ok := m["content"]; ok {
					parts = append(parts, extractText(c))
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

func firstNonEmptyUserText(items []TimelineItem) string {
	for _, it := range items {
		if it.Role == "user" && strings.TrimSpace(it.Content) != "" {
			return it.Content
		}
	}
	return ""
}

func cleanSingleLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(strings.Join(strings.Fields(s), " "))
}

func truncateStr(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

func hashFingerprint(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:8])
}
