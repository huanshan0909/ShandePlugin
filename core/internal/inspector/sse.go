package inspector

import (
	"bufio"
	"bytes"
	"encoding/json"
	"strings"
)

// AnalyzeResponse parses either a complete SSE stream or a JSON body for Anthropic, OpenAI Chat, or OpenAI Responses.
func AnalyzeResponse(protocol string, contentType string, rawBody []byte) ResponseAnalysis {
	var out ResponseAnalysis
	if len(rawBody) == 0 {
		return out
	}

	isSSE := strings.Contains(strings.ToLower(contentType), "text/event-stream") ||
		bytes.HasPrefix(bytes.TrimSpace(rawBody), []byte("event:")) ||
		bytes.HasPrefix(bytes.TrimSpace(rawBody), []byte("data:"))

	switch protocol {
	case "anthropic":
		if isSSE {
			parseAnthropicSSE(rawBody, &out)
		} else {
			parseAnthropicJSON(rawBody, &out)
		}
	case "openai-responses":
		if isSSE {
			parseOpenAIResponsesSSE(rawBody, &out)
		} else {
			parseOpenAIResponsesJSON(rawBody, &out)
		}
	default:
		if isSSE {
			parseOpenAIChatSSE(rawBody, &out)
		} else {
			parseOpenAIChatJSON(rawBody, &out)
		}
	}
	out.Usage.Normalize()
	return out
}

func parseAnthropicJSON(raw []byte, out *ResponseAnalysis) {
	var resp struct {
		Model      string `json:"model"`
		StopReason string `json:"stop_reason"`
		Content    []any  `json:"content"`
		Usage      struct {
			InputTokens              int64 `json:"input_tokens"`
			OutputTokens             int64 `json:"output_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return
	}
	out.Model = resp.Model
	out.StopReason = resp.StopReason
	out.Usage = TokenUsage{
		InputTokens:      resp.Usage.InputTokens,
		OutputTokens:     resp.Usage.OutputTokens,
		CacheWriteTokens: resp.Usage.CacheCreationInputTokens,
		CacheReadTokens:  resp.Usage.CacheReadInputTokens,
	}
	items, _ := parseAnthropicContentBlocks("assistant", resp.Content)
	for i := range items {
		items[i].Source = "response"
		if items[i].Role == "thinking" {
			out.Usage.ReasoningTokens += items[i].EstToken
		}
	}
	out.Timeline = items
}

func parseAnthropicSSE(raw []byte, out *ResponseAnalysis) {
	type blockAcc struct {
		blockType string
		name      string
		callID    string
		text      strings.Builder
	}
	blocks := map[int]*blockAcc{}
	var order []int

	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			continue
		}
		evType, _ := ev["type"].(string)
		switch evType {
		case "message_start":
			if msg, ok := ev["message"].(map[string]any); ok {
				if m, ok := msg["model"].(string); ok {
					out.Model = m
				}
				if u, ok := msg["usage"].(map[string]any); ok {
					out.Usage.InputTokens = getInt64(u, "input_tokens")
					out.Usage.CacheWriteTokens = getInt64(u, "cache_creation_input_tokens")
					out.Usage.CacheReadTokens = getInt64(u, "cache_read_input_tokens")
					if o := getInt64(u, "output_tokens"); o > 0 {
						out.Usage.OutputTokens = o
					}
				}
			}
		case "content_block_start":
			idx := int(getInt64(ev, "index"))
			cb, _ := ev["content_block"].(map[string]any)
			bt, _ := cb["type"].(string)
			acc := &blockAcc{blockType: bt}
			if bt == "tool_use" {
				acc.name, _ = cb["name"].(string)
				acc.callID, _ = cb["id"].(string)
			}
			blocks[idx] = acc
			order = append(order, idx)
		case "content_block_delta":
			idx := int(getInt64(ev, "index"))
			acc, ok := blocks[idx]
			if !ok {
				acc = &blockAcc{blockType: "text"}
				blocks[idx] = acc
				order = append(order, idx)
			}
			delta, _ := ev["delta"].(map[string]any)
			dt, _ := delta["type"].(string)
			switch dt {
			case "text_delta":
				if s, ok := delta["text"].(string); ok {
					acc.text.WriteString(s)
				}
			case "thinking_delta":
				if s, ok := delta["thinking"].(string); ok {
					acc.text.WriteString(s)
				}
			case "input_json_delta":
				if s, ok := delta["partial_json"].(string); ok {
					acc.text.WriteString(s)
				}
			}
		case "message_delta":
			if delta, ok := ev["delta"].(map[string]any); ok {
				if sr, ok := delta["stop_reason"].(string); ok && sr != "" {
					out.StopReason = sr
				}
			}
			if u, ok := ev["usage"].(map[string]any); ok {
				if v := getInt64(u, "output_tokens"); v > 0 {
					out.Usage.OutputTokens = v
				}
				if v := getInt64(u, "input_tokens"); v > 0 {
					out.Usage.InputTokens = v
				}
				if v := getInt64(u, "cache_creation_input_tokens"); v > 0 {
					out.Usage.CacheWriteTokens = v
				}
				if v := getInt64(u, "cache_read_input_tokens"); v > 0 {
					out.Usage.CacheReadTokens = v
				}
			}
		}
	}

	seen := map[int]bool{}
	for _, idx := range order {
		if seen[idx] {
			continue
		}
		seen[idx] = true
		acc := blocks[idx]
		txt := acc.text.String()
		tok := EstimateTextTokens(txt)
		switch acc.blockType {
		case "thinking":
			out.Usage.ReasoningTokens += tok
			out.Timeline = append(out.Timeline, TimelineItem{Role: "thinking", Content: txt, EstToken: tok, Source: "response"})
		case "tool_use":
			out.Timeline = append(out.Timeline, TimelineItem{Role: "tool_use", Name: acc.name, CallID: acc.callID, Content: txt, EstToken: tok, Source: "response"})
		default:
			if txt != "" {
				out.Timeline = append(out.Timeline, TimelineItem{Role: "assistant", Content: txt, EstToken: tok, Source: "response"})
			}
		}
	}
}

func parseOpenAIChatJSON(raw []byte, out *ResponseAnalysis) {
	var resp map[string]any
	if err := json.Unmarshal(raw, &resp); err != nil {
		return
	}
	out.Model, _ = resp["model"].(string)
	if u, ok := resp["usage"].(map[string]any); ok {
		extractOpenAIUsage(u, &out.Usage)
	}
	if choices, ok := resp["choices"].([]any); ok && len(choices) > 0 {
		if ch, ok := choices[0].(map[string]any); ok {
			out.StopReason, _ = ch["finish_reason"].(string)
			if msg, ok := ch["message"].(map[string]any); ok {
				if rc, ok := msg["reasoning_content"].(string); ok && rc != "" {
					tok := EstimateTextTokens(rc)
					out.Timeline = append(out.Timeline, TimelineItem{Role: "thinking", Content: rc, EstToken: tok, Source: "response"})
					if out.Usage.ReasoningTokens == 0 {
						out.Usage.ReasoningTokens = tok
					}
				}
				if content, ok := msg["content"].(string); ok && content != "" {
					out.Timeline = append(out.Timeline, TimelineItem{Role: "assistant", Content: content, EstToken: EstimateTextTokens(content), Source: "response"})
				}
				if tcs, ok := msg["tool_calls"].([]any); ok {
					for _, rawTC := range tcs {
						tc, _ := rawTC.(map[string]any)
						id, _ := tc["id"].(string)
						fn, _ := tc["function"].(map[string]any)
						name, _ := fn["name"].(string)
						args, _ := fn["arguments"].(string)
						out.Timeline = append(out.Timeline, TimelineItem{Role: "tool_use", Name: name, CallID: id, Content: args, EstToken: EstimateTextTokens(args), Source: "response"})
					}
				}
			}
		}
	}
}

func parseOpenAIChatSSE(raw []byte, out *ResponseAnalysis) {
	var textBuf, reasonBuf strings.Builder
	type tcAcc struct {
		id   string
		name string
		args strings.Builder
	}
	tcs := map[int]*tcAcc{}
	var tcOrder []int

	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			continue
		}
		if m, ok := ev["model"].(string); ok && m != "" {
			out.Model = m
		}
		if u, ok := ev["usage"].(map[string]any); ok {
			extractOpenAIUsage(u, &out.Usage)
		}
		if choices, ok := ev["choices"].([]any); ok && len(choices) > 0 {
			if ch, ok := choices[0].(map[string]any); ok {
				if fr, ok := ch["finish_reason"].(string); ok && fr != "" {
					out.StopReason = fr
				}
				if delta, ok := ch["delta"].(map[string]any); ok {
					if s, ok := delta["reasoning_content"].(string); ok {
						reasonBuf.WriteString(s)
					}
					if s, ok := delta["content"].(string); ok {
						textBuf.WriteString(s)
					}
					if dtcs, ok := delta["tool_calls"].([]any); ok {
						for _, rawTC := range dtcs {
							tc, ok := rawTC.(map[string]any)
							if !ok {
								continue
							}
							idx := int(getInt64(tc, "index"))
							acc, exists := tcs[idx]
							if !exists {
								acc = &tcAcc{}
								tcs[idx] = acc
								tcOrder = append(tcOrder, idx)
							}
							if id, ok := tc["id"].(string); ok && id != "" {
								acc.id = id
							}
							if fn, ok := tc["function"].(map[string]any); ok {
								if n, ok := fn["name"].(string); ok && n != "" {
									acc.name += n
								}
								if a, ok := fn["arguments"].(string); ok {
									acc.args.WriteString(a)
								}
							}
						}
					}
				}
			}
		}
	}

	if r := reasonBuf.String(); r != "" {
		tok := EstimateTextTokens(r)
		if out.Usage.ReasoningTokens == 0 {
			out.Usage.ReasoningTokens = tok
		}
		out.Timeline = append(out.Timeline, TimelineItem{Role: "thinking", Content: r, EstToken: tok, Source: "response"})
	}
	if t := textBuf.String(); t != "" {
		out.Timeline = append(out.Timeline, TimelineItem{Role: "assistant", Content: t, EstToken: EstimateTextTokens(t), Source: "response"})
	}
	seen := map[int]bool{}
	for _, idx := range tcOrder {
		if seen[idx] {
			continue
		}
		seen[idx] = true
		acc := tcs[idx]
		args := acc.args.String()
		out.Timeline = append(out.Timeline, TimelineItem{Role: "tool_use", Name: acc.name, CallID: acc.id, Content: args, EstToken: EstimateTextTokens(args), Source: "response"})
	}
}

func parseOpenAIResponsesJSON(raw []byte, out *ResponseAnalysis) {
	var resp map[string]any
	if err := json.Unmarshal(raw, &resp); err != nil {
		return
	}
	out.Model, _ = resp["model"].(string)
	out.StopReason, _ = resp["status"].(string)
	if u, ok := resp["usage"].(map[string]any); ok {
		extractOpenAIResponsesUsage(u, &out.Usage)
	}
	if outputs, ok := resp["output"].([]any); ok {
		for _, rawItem := range outputs {
			item, ok := rawItem.(map[string]any)
			if !ok {
				continue
			}
			t, _ := item["type"].(string)
			switch t {
			case "message":
				txt := extractText(item["content"])
				if txt != "" {
					out.Timeline = append(out.Timeline, TimelineItem{Role: "assistant", Content: txt, EstToken: EstimateTextTokens(txt), Source: "response"})
				}
			case "reasoning":
				txt := extractText(item["summary"])
				if txt != "" {
					out.Timeline = append(out.Timeline, TimelineItem{Role: "thinking", Content: txt, EstToken: EstimateTextTokens(txt), Source: "response"})
				}
			case "function_call":
				name, _ := item["name"].(string)
				callID, _ := item["call_id"].(string)
				args, _ := item["arguments"].(string)
				out.Timeline = append(out.Timeline, TimelineItem{Role: "tool_use", Name: name, CallID: callID, Content: args, EstToken: EstimateTextTokens(args), Source: "response"})
			}
		}
	}
}

func parseOpenAIResponsesSSE(raw []byte, out *ResponseAnalysis) {
	var textBuf, reasonBuf strings.Builder
	type fnAcc struct {
		name   string
		callID string
		args   strings.Builder
	}
	fns := map[string]*fnAcc{}
	var fnOrder []string

	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			continue
		}
		evType, _ := ev["type"].(string)
		switch evType {
		case "response.created":
			if resp, ok := ev["response"].(map[string]any); ok {
				if m, ok := resp["model"].(string); ok {
					out.Model = m
				}
			}
		case "response.output_text.delta":
			if d, ok := ev["delta"].(string); ok {
				textBuf.WriteString(d)
			}
		case "response.reasoning_summary_text.delta":
			if d, ok := ev["delta"].(string); ok {
				reasonBuf.WriteString(d)
			}
		case "response.output_item.added":
			if item, ok := ev["item"].(map[string]any); ok {
				if item["type"] == "function_call" {
					id, _ := item["id"].(string)
					if id == "" {
						id, _ = item["call_id"].(string)
					}
					if _, ok := fns[id]; !ok {
						name, _ := item["name"].(string)
						callID, _ := item["call_id"].(string)
						fns[id] = &fnAcc{name: name, callID: callID}
						fnOrder = append(fnOrder, id)
					}
				}
			}
		case "response.function_call_arguments.delta":
			itemID, _ := ev["item_id"].(string)
			d, _ := ev["delta"].(string)
			acc, ok := fns[itemID]
			if !ok {
				acc = &fnAcc{callID: itemID}
				fns[itemID] = acc
				fnOrder = append(fnOrder, itemID)
			}
			acc.args.WriteString(d)
		case "response.completed", "response.done":
			if resp, ok := ev["response"].(map[string]any); ok {
				if m, ok := resp["model"].(string); ok && m != "" {
					out.Model = m
				}
				if s, ok := resp["status"].(string); ok {
					out.StopReason = s
				}
				if u, ok := resp["usage"].(map[string]any); ok {
					extractOpenAIResponsesUsage(u, &out.Usage)
				}
			}
		}
	}

	if r := reasonBuf.String(); r != "" {
		out.Timeline = append(out.Timeline, TimelineItem{Role: "thinking", Content: r, EstToken: EstimateTextTokens(r), Source: "response"})
	}
	if t := textBuf.String(); t != "" {
		out.Timeline = append(out.Timeline, TimelineItem{Role: "assistant", Content: t, EstToken: EstimateTextTokens(t), Source: "response"})
	}
	for _, id := range fnOrder {
		acc := fns[id]
		args := acc.args.String()
		out.Timeline = append(out.Timeline, TimelineItem{Role: "tool_use", Name: acc.name, CallID: acc.callID, Content: args, EstToken: EstimateTextTokens(args), Source: "response"})
	}
}

func extractOpenAIUsage(u map[string]any, dst *TokenUsage) {
	prompt := getInt64(u, "prompt_tokens")
	completion := getInt64(u, "completion_tokens")
	total := getInt64(u, "total_tokens")
	var cached int64
	if details, ok := u["prompt_tokens_details"].(map[string]any); ok {
		cached = getInt64(details, "cached_tokens")
	}
	if cached == 0 {
		cached = getInt64(u, "prompt_cache_hit_tokens")
	}
	var reasoning int64
	if details, ok := u["completion_tokens_details"].(map[string]any); ok {
		reasoning = getInt64(details, "reasoning_tokens")
	}
	uncached := prompt - cached
	if uncached < 0 {
		uncached = prompt
	}
	dst.InputTokens = uncached
	dst.CacheReadTokens = cached
	dst.OutputTokens = completion
	dst.ReasoningTokens = reasoning
	dst.TotalTokens = total
}

func extractOpenAIResponsesUsage(u map[string]any, dst *TokenUsage) {
	inp := getInt64(u, "input_tokens")
	outp := getInt64(u, "output_tokens")
	total := getInt64(u, "total_tokens")
	var cached int64
	if details, ok := u["input_tokens_details"].(map[string]any); ok {
		cached = getInt64(details, "cached_tokens")
	}
	var reasoning int64
	if details, ok := u["output_tokens_details"].(map[string]any); ok {
		reasoning = getInt64(details, "reasoning_tokens")
	}
	uncached := inp - cached
	if uncached < 0 {
		uncached = inp
	}
	dst.InputTokens = uncached
	dst.CacheReadTokens = cached
	dst.OutputTokens = outp
	dst.ReasoningTokens = reasoning
	dst.TotalTokens = total
}

func getInt64(m map[string]any, key string) int64 {
	v, ok := m[key]
	if !ok || v == nil {
		return 0
	}
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	default:
		return 0
	}
}
