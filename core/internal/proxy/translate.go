package proxy

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// TranslateAnthropicToOpenAIRequest converts an Anthropic /v1/messages request body
// into an OpenAI /v1/chat/completions request body so Claude Code can seamlessly hit OpenAI-compatible relays.
func TranslateAnthropicToOpenAIRequest(raw []byte, targetModel string) ([]byte, bool, error) {
	var req map[string]any
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, false, err
	}

	stream, _ := req["stream"].(bool)
	model := targetModel
	if model == "" {
		model, _ = req["model"].(string)
	}

	out := map[string]any{
		"model":  model,
		"stream": stream,
	}
	if stream {
		out["stream_options"] = map[string]any{"include_usage": true}
	}
	if maxTok, ok := req["max_tokens"]; ok {
		out["max_tokens"] = maxTok
	}
	if temp, ok := req["temperature"]; ok {
		out["temperature"] = temp
	}
	if topP, ok := req["top_p"]; ok {
		out["top_p"] = topP
	}
	if stops, ok := req["stop_sequences"]; ok {
		out["stop"] = stops
	}

	var msgs []map[string]any

	// System prompt
	if sys, ok := req["system"]; ok && sys != nil {
		sysText := flattenAnthropicText(sys)
		if sysText != "" {
			msgs = append(msgs, map[string]any{
				"role":    "system",
				"content": sysText,
			})
		}
	}

	// Messages
	if rawMsgs, ok := req["messages"].([]any); ok {
		for _, rm := range rawMsgs {
			m, ok := rm.(map[string]any)
			if !ok {
				continue
			}
			role, _ := m["role"].(string)
			switch content := m["content"].(type) {
			case string:
				msgs = append(msgs, map[string]any{"role": role, "content": content})
			case []any:
				var textParts []string
				var toolCalls []map[string]any
				var toolResults []map[string]any

				for _, rb := range content {
					b, ok := rb.(map[string]any)
					if !ok {
						continue
					}
					bt, _ := b["type"].(string)
					switch bt {
					case "text":
						if t, ok := b["text"].(string); ok {
							textParts = append(textParts, t)
						}
					case "tool_use":
						id, _ := b["id"].(string)
						name, _ := b["name"].(string)
						argsBytes, _ := json.Marshal(b["input"])
						toolCalls = append(toolCalls, map[string]any{
							"id":   id,
							"type": "function",
							"function": map[string]any{
								"name":      name,
								"arguments": string(argsBytes),
							},
						})
					case "tool_result":
						id, _ := b["tool_use_id"].(string)
						toolResults = append(toolResults, map[string]any{
							"role":         "tool",
							"tool_call_id": id,
							"content":      flattenAnthropicText(b["content"]),
						})
					}
				}

				for _, tr := range toolResults {
					msgs = append(msgs, tr)
				}
				if len(textParts) > 0 || len(toolCalls) > 0 {
					entry := map[string]any{
						"role":    role,
						"content": strings.Join(textParts, "\n"),
					}
					if len(toolCalls) > 0 {
						entry["tool_calls"] = toolCalls
					}
					msgs = append(msgs, entry)
				}
			}
		}
	}
	out["messages"] = msgs

	// Tools
	if rawTools, ok := req["tools"].([]any); ok && len(rawTools) > 0 {
		var oaiTools []map[string]any
		for _, rt := range rawTools {
			t, ok := rt.(map[string]any)
			if !ok {
				continue
			}
			name, _ := t["name"].(string)
			desc, _ := t["description"].(string)
			params := t["input_schema"]
			if params == nil {
				params = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			oaiTools = append(oaiTools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        name,
					"description": desc,
					"parameters":  params,
				},
			})
		}
		if len(oaiTools) > 0 {
			out["tools"] = oaiTools
		}
	}

	b, err := json.Marshal(out)
	return b, stream, err
}

// TranslateOpenAIJSONToAnthropic converts a non-streaming OpenAI Chat response into an Anthropic Messages JSON body.
func TranslateOpenAIJSONToAnthropic(raw []byte, fallbackModel string) ([]byte, error) {
	var resp map[string]any
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	id, _ := resp["id"].(string)
	if id == "" {
		id = fmt.Sprintf("msg_%d", time.Now().UnixNano())
	}
	model, _ := resp["model"].(string)
	if model == "" {
		model = fallbackModel
	}

	var content []map[string]any
	stopReason := "end_turn"
	if choices, ok := resp["choices"].([]any); ok && len(choices) > 0 {
		if ch, ok := choices[0].(map[string]any); ok {
			stopReason = mapFinishReason(fmt.Sprint(ch["finish_reason"]))
			if msg, ok := ch["message"].(map[string]any); ok {
				if rc, ok := msg["reasoning_content"].(string); ok && rc != "" {
					content = append(content, map[string]any{"type": "thinking", "thinking": rc})
				}
				if txt, ok := msg["content"].(string); ok && txt != "" {
					content = append(content, map[string]any{"type": "text", "text": txt})
				}
				if tcs, ok := msg["tool_calls"].([]any); ok {
					for _, rawTC := range tcs {
						tc, _ := rawTC.(map[string]any)
						fn, _ := tc["function"].(map[string]any)
						var parsedInput any = map[string]any{}
						if args, ok := fn["arguments"].(string); ok && args != "" {
							_ = json.Unmarshal([]byte(args), &parsedInput)
						}
						content = append(content, map[string]any{
							"type":  "tool_use",
							"id":    tc["id"],
							"name":  fn["name"],
							"input": parsedInput,
						})
					}
				}
			}
		}
	}
	if len(content) == 0 {
		content = []map[string]any{{"type": "text", "text": ""}}
	}

	usage := map[string]any{"input_tokens": 0, "output_tokens": 0}
	if u, ok := resp["usage"].(map[string]any); ok {
		promptTok := jsonInt64(u["prompt_tokens"])
		var cachedTok int64
		if details, ok := u["prompt_tokens_details"].(map[string]any); ok {
			cachedTok = jsonInt64(details["cached_tokens"])
			if cachedTok > 0 {
				usage["cache_read_input_tokens"] = cachedTok
			}
		}
		uncached := promptTok - cachedTok
		if uncached < 0 {
			uncached = promptTok
		}
		usage["input_tokens"] = uncached
		usage["output_tokens"] = jsonInt64(u["completion_tokens"])
	}

	out := map[string]any{
		"id":          id,
		"type":        "message",
		"role":        "assistant",
		"model":       model,
		"content":     content,
		"stop_reason": stopReason,
		"usage":       usage,
	}
	return json.Marshal(out)
}

// StreamOpenAISSEToAnthropic converts an upstream OpenAI Chat SSE stream into Anthropic Messages SSE events in real time.
// It writes translated SSE to clientW (flushing immediately) and records a copy to teeW.
func StreamOpenAISSEToAnthropic(upstream io.Reader, clientW http.ResponseWriter, teeW io.Writer, fallbackModel string, onFirstByte func()) error {
	flusher, _ := clientW.(http.Flusher)
	msgID := fmt.Sprintf("msg_%d", time.Now().UnixNano())
	started := false
	nextBlockIdx := 0
	textBlockIdx := -1
	thinkBlockIdx := -1
	thinkClosed := false
	textClosed := false
	toolBlockMap := map[int]int{}
	stopReason := "end_turn"
	var inTok, outTok, cacheReadTok int64

	emit := func(event string, data any) error {
		if onFirstByte != nil {
			onFirstByte()
			onFirstByte = nil
		}
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		chunk := fmt.Sprintf("event: %s\ndata: %s\n\n", event, string(b))
		if teeW != nil {
			_, _ = teeW.Write([]byte(chunk))
		}
		if _, err := io.WriteString(clientW, chunk); err != nil {
			return err
		}
		if flusher != nil {
			flusher.Flush()
		}
		return nil
	}

	ensureStarted := func(model string) error {
		if started {
			return nil
		}
		started = true
		if model == "" {
			model = fallbackModel
		}
		return emit("message_start", map[string]any{
			"type": "message_start",
			"message": map[string]any{
				"id":      msgID,
				"type":    "message",
				"role":    "assistant",
				"model":   model,
				"content": []any{},
				"usage": map[string]any{
					"input_tokens":  inTok,
					"output_tokens": 0,
				},
			},
		})
	}

	scanner := bufio.NewScanner(upstream)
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
		model, _ := ev["model"].(string)
		if err := ensureStarted(model); err != nil {
			return err
		}

		if u, ok := ev["usage"].(map[string]any); ok {
			inTok = jsonInt64(u["prompt_tokens"])
			outTok = jsonInt64(u["completion_tokens"])
			if details, ok := u["prompt_tokens_details"].(map[string]any); ok {
				cacheReadTok = jsonInt64(details["cached_tokens"])
			}
		}

		choices, _ := ev["choices"].([]any)
		if len(choices) == 0 {
			continue
		}
		ch, _ := choices[0].(map[string]any)
		if fr, ok := ch["finish_reason"].(string); ok && fr != "" {
			stopReason = mapFinishReason(fr)
		}
		delta, _ := ch["delta"].(map[string]any)
		if delta == nil {
			continue
		}

		if rc, ok := delta["reasoning_content"].(string); ok && rc != "" {
			if thinkBlockIdx < 0 {
				thinkBlockIdx = nextBlockIdx
				nextBlockIdx++
				_ = emit("content_block_start", map[string]any{
					"type":          "content_block_start",
					"index":         thinkBlockIdx,
					"content_block": map[string]any{"type": "thinking", "thinking": ""},
				})
			}
			if err := emit("content_block_delta", map[string]any{
				"type":  "content_block_delta",
				"index": thinkBlockIdx,
				"delta": map[string]any{"type": "thinking_delta", "thinking": rc},
			}); err != nil {
				return err
			}
		}

		if txt, ok := delta["content"].(string); ok && txt != "" {
			if thinkBlockIdx >= 0 && !thinkClosed {
				_ = emit("content_block_stop", map[string]any{"type": "content_block_stop", "index": thinkBlockIdx})
				thinkClosed = true
			}
			if textBlockIdx < 0 {
				textBlockIdx = nextBlockIdx
				nextBlockIdx++
				_ = emit("content_block_start", map[string]any{
					"type":          "content_block_start",
					"index":         textBlockIdx,
					"content_block": map[string]any{"type": "text", "text": ""},
				})
			}
			if err := emit("content_block_delta", map[string]any{
				"type":  "content_block_delta",
				"index": textBlockIdx,
				"delta": map[string]any{"type": "text_delta", "text": txt},
			}); err != nil {
				return err
			}
		}

		if tcs, ok := delta["tool_calls"].([]any); ok {
			if thinkBlockIdx >= 0 && !thinkClosed {
				_ = emit("content_block_stop", map[string]any{"type": "content_block_stop", "index": thinkBlockIdx})
				thinkClosed = true
			}
			if textBlockIdx >= 0 && !textClosed {
				_ = emit("content_block_stop", map[string]any{"type": "content_block_stop", "index": textBlockIdx})
				textClosed = true
			}
			for _, rawTC := range tcs {
				tc, _ := rawTC.(map[string]any)
				oaiIdx := int(jsonInt64(tc["index"]))
				fn, _ := tc["function"].(map[string]any)
				bIdx, exists := toolBlockMap[oaiIdx]
				if !exists {
					bIdx = nextBlockIdx
					nextBlockIdx++
					toolBlockMap[oaiIdx] = bIdx
					id, _ := tc["id"].(string)
					if id == "" {
						id = fmt.Sprintf("toolu_%d_%d", time.Now().UnixNano(), oaiIdx)
					}
					name, _ := fn["name"].(string)
					_ = emit("content_block_start", map[string]any{
						"type":  "content_block_start",
						"index": bIdx,
						"content_block": map[string]any{
							"type":  "tool_use",
							"id":    id,
							"name":  name,
							"input": map[string]any{},
						},
					})
				}
				if args, ok := fn["arguments"].(string); ok && args != "" {
					if err := emit("content_block_delta", map[string]any{
						"type":  "content_block_delta",
						"index": bIdx,
						"delta": map[string]any{"type": "input_json_delta", "partial_json": args},
					}); err != nil {
						return err
					}
				}
			}
		}
	}

	if !started {
		_ = ensureStarted(fallbackModel)
	}
	if thinkBlockIdx >= 0 && !thinkClosed {
		_ = emit("content_block_stop", map[string]any{"type": "content_block_stop", "index": thinkBlockIdx})
	}
	if textBlockIdx >= 0 && !textClosed {
		_ = emit("content_block_stop", map[string]any{"type": "content_block_stop", "index": textBlockIdx})
	}
	for _, bIdx := range toolBlockMap {
		_ = emit("content_block_stop", map[string]any{"type": "content_block_stop", "index": bIdx})
	}

	uncached := inTok - cacheReadTok
	if uncached < 0 {
		uncached = inTok
	}
	_ = emit("message_delta", map[string]any{
		"type":  "message_delta",
		"delta": map[string]any{"stop_reason": stopReason},
		"usage": map[string]any{
			"input_tokens":            uncached,
			"output_tokens":           outTok,
			"cache_read_input_tokens": cacheReadTok,
		},
	})
	return emit("message_stop", map[string]any{"type": "message_stop"})
}

func flattenAnthropicText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var parts []string
		for _, item := range x {
			if m, ok := item.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}

func mapFinishReason(fr string) string {
	switch fr {
	case "tool_calls":
		return "tool_use"
	case "length":
		return "max_tokens"
	default:
		return "end_turn"
	}
}

func jsonInt64(v any) int64 {
	if f, ok := v.(float64); ok {
		return int64(f)
	}
	return 0
}
