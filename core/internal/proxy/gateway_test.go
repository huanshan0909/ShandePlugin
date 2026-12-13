package proxy_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shande/shande-switch/core/internal/config"
	"github.com/shande/shande-switch/core/internal/proxy"
	"github.com/shande/shande-switch/core/internal/server"
	"github.com/shande/shande-switch/core/internal/storage"
)

func TestBuildUpstreamURL(t *testing.T) {
	cases := []struct {
		base, path, want string
	}{
		{"https://relay.example.com", "/v1/messages", "https://relay.example.com/v1/messages"},
		{"https://relay.example.com/", "/v1/messages", "https://relay.example.com/v1/messages"},
		{"https://relay.example.com/v1", "/v1/messages", "https://relay.example.com/v1/messages"},
		{"https://relay.example.com/v1/", "/v1/chat/completions", "https://relay.example.com/v1/chat/completions"},
		{"https://relay.example.com/anthropic/v1", "/v1/messages", "https://relay.example.com/anthropic/v1/messages"},
	}
	for _, tc := range cases {
		got := proxy.BuildUpstreamURL(tc.base, tc.path, "")
		if got != tc.want {
			t.Fatalf("BuildUpstreamURL(%q, %q) = %q, want %q", tc.base, tc.path, got, tc.want)
		}
	}
}

func TestGatewayAnthropicFailoverAndSessionTracking(t *testing.T) {
	tmpDir := t.TempDir()
	cfgMgr, err := config.NewManager(tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// Upstream 1: always returns 429 rate limit
	up429 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limit exceeded"}}`))
	}))
	defer up429.Close()

	// Upstream 2: healthy Anthropic SSE relay
	upOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "sk-real-anthropic-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		events := []string{
			`event: message_start` + "\n" + `data: {"type":"message_start","message":{"id":"msg_1","model":"claude-sonnet-4-20250514","usage":{"input_tokens":1200,"cache_creation_input_tokens":500,"cache_read_input_tokens":8300,"output_tokens":1}}}` + "\n\n",
			`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}` + "\n\n",
			`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Analyzing the bug carefully."}}` + "\n\n",
			`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}` + "\n\n",
			`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Fixed the issue!"}}` + "\n\n",
			`event: message_delta` + "\n" + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":420}}` + "\n\n",
			`event: message_stop` + "\n" + `data: {"type":"message_stop"}` + "\n\n",
		}
		for _, ev := range events {
			_, _ = io.WriteString(w, ev)
			flusher.Flush()
		}
	}))
	defer upOK.Close()

	p1, _ := cfgMgr.UpsertProvider(config.Provider{
		Name: "Relay Primary 429", Protocol: config.ProtocolAnthropic, BaseURL: up429.URL,
		APIKey: "sk-bad", AuthStyle: config.AuthXAPIKey, Enabled: true, Priority: 1, Weight: 1, PriceMultiplier: 0.5,
	})
	p2, _ := cfgMgr.UpsertProvider(config.Provider{
		Name: "Relay Backup OK", Protocol: config.ProtocolAnthropic, BaseURL: upOK.URL,
		APIKey: "sk-real-anthropic-key", AuthStyle: config.AuthXAPIKey, Enabled: true, Priority: 2, Weight: 1, PriceMultiplier: 0.5,
	})

	prof, _ := cfgMgr.FindProfileBySlug("default")
	prof.AnthropicRoute.ProviderIDs = []string{p1.ID, p2.ID}
	prof.AnthropicRoute.EnableFailover = true
	_, _ = cfgMgr.UpsertProfile(prof)

	srv := server.New(cfgMgr, store)
	gwSrv := httptest.NewServer(srv.Handler())
	defer gwSrv.Close()

	reqBody := `{
		"model": "claude-sonnet-4-20250514",
		"stream": true,
		"system": "You are Claude Code assisting with Go refactoring.",
		"tools": [{"name": "read_file", "description": "Reads a file", "input_schema": {"type": "object"}}],
		"messages": [{"role": "user", "content": "Fix the race condition in gateway.go"}]
	}`
	req, _ := http.NewRequest(http.MethodPost, gwSrv.URL+"/p/default/anthropic/v1/messages", bytes.NewBufferString(reqBody))
	req.Header.Set("x-api-key", "sk-shande-default")
	req.Header.Set("User-Agent", "claude-cli/1.0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	bodyBytes, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 after failover, got %d: %s", resp.StatusCode, string(bodyBytes))
	}
	if !strings.Contains(string(bodyBytes), "Fixed the issue!") {
		t.Fatalf("missing streamed text in body: %s", string(bodyBytes))
	}

	// Wait briefly for async persistence goroutine
	time.Sleep(120 * time.Millisecond)

	reqs, total, err := store.ListRequests(storage.RequestFilter{Limit: 10})
	if err != nil || total != 1 {
		t.Fatalf("expected 1 persisted request, got total=%d err=%v", total, err)
	}
	rec := reqs[0]
	if rec.ProviderName != "Relay Backup OK" {
		t.Fatalf("expected failover to Relay Backup OK, got %s", rec.ProviderName)
	}
	if len(rec.FailoverTrace) != 1 || rec.FailoverTrace[0].StatusCode != 429 {
		t.Fatalf("expected failover trace with 429, got %+v", rec.FailoverTrace)
	}
	if rec.InputTokens != 1200 || rec.CacheWriteTokens != 500 || rec.CacheReadTokens != 8300 || rec.OutputTokens != 420 {
		t.Fatalf("unexpected token extraction: %+v", rec)
	}
	if rec.CacheHitRate < 0.82 || rec.CacheHitRate > 0.84 {
		t.Fatalf("expected ~0.83 cache hit rate, got %.4f", rec.CacheHitRate)
	}
	if rec.CtxSystemTokens+rec.CtxToolsTokens+rec.CtxHistoryTokens+rec.CtxCurrentTokens != 10000 {
		t.Fatalf("expected calibrated anatomy sum 10000, got %d", rec.CtxSystemTokens+rec.CtxToolsTokens+rec.CtxHistoryTokens+rec.CtxCurrentTokens)
	}
	if rec.ClientType != "claude-code" {
		t.Fatalf("expected client_type claude-code, got %s", rec.ClientType)
	}

	detail, err := store.GetRequestDetail(rec.ID)
	if err != nil || detail.Payload == nil || len(detail.Payload.Timeline) < 4 {
		t.Fatalf("expected full request detail & timeline, got err=%v payload=%+v", err, detail)
	}
}

func TestGatewayCrossProtocolAndOpenAIResponses(t *testing.T) {
	tmpDir := t.TempDir()
	cfgMgr, _ := config.NewManager(tmpDir)
	store, _ := storage.Open(tmpDir)
	defer store.Close()

	// Mock OpenAI-compatible server handling both /v1/chat/completions and /v1/responses
	upOAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		if strings.HasSuffix(r.URL.Path, "/responses") {
			events := []string{
				`data: {"type":"response.created","response":{"model":"gpt-5-codex"}}` + "\n\n",
				`data: {"type":"response.output_text.delta","delta":"Codex patch ready."}` + "\n\n",
				`data: {"type":"response.completed","response":{"model":"gpt-5-codex","status":"completed","usage":{"input_tokens":5000,"output_tokens":300,"input_tokens_details":{"cached_tokens":4000},"output_tokens_details":{"reasoning_tokens":120}}}}` + "\n\n",
			}
			for _, ev := range events {
				_, _ = io.WriteString(w, ev)
				flusher.Flush()
			}
			return
		}
		// /v1/chat/completions
		chunks := []string{
			`data: {"id":"chatcmpl-1","model":"deepseek-chat","choices":[{"index":0,"delta":{"content":"Hello from DeepSeek!"},"finish_reason":null}]}` + "\n\n",
			`data: {"id":"chatcmpl-1","model":"deepseek-chat","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":1000,"completion_tokens":50,"prompt_tokens_details":{"cached_tokens":600}}}` + "\n\n",
			"data: [DONE]\n\n",
		}
		for _, ch := range chunks {
			_, _ = io.WriteString(w, ch)
			flusher.Flush()
		}
	}))
	defer upOAI.Close()

	pOAI, _ := cfgMgr.UpsertProvider(config.Provider{
		Name: "DeepSeek / OpenAI Relay", Protocol: config.ProtocolOpenAI, BaseURL: upOAI.URL + "/v1",
		APIKey: "sk-oai-key", AuthStyle: config.AuthBearer, Enabled: true, Priority: 1, Weight: 1, PriceMultiplier: 1.0,
	})

	prof, _ := cfgMgr.FindProfileBySlug("default")
	prof.AnthropicRoute.ProviderIDs = []string{pOAI.ID}
	prof.AnthropicRoute.AllowCrossProtocol = true
	prof.AnthropicRoute.ModelMappings = []config.ModelMapping{
		{Pattern: "claude-haiku-*", TargetModel: "deepseek-chat"},
	}
	prof.OpenAIRoute.ProviderIDs = []string{pOAI.ID}
	_, _ = cfgMgr.UpsertProfile(prof)

	srv := server.New(cfgMgr, store)
	gwSrv := httptest.NewServer(srv.Handler())
	defer gwSrv.Close()

	// 1. Anthropic client translated to OpenAI Chat SSE
	anthReq := `{"model":"claude-haiku-4-5","stream":true,"messages":[{"role":"user","content":"Hi"}]}`
	resp1, err := http.Post(gwSrv.URL+"/anthropic/v1/messages", "application/json", bytes.NewBufferString(anthReq))
	if err != nil {
		t.Fatal(err)
	}
	b1, _ := io.ReadAll(resp1.Body)
	resp1.Body.Close()
	if resp1.Header.Get("X-Shande-Translated") != "true" {
		t.Fatalf("expected X-Shande-Translated=true")
	}
	if !strings.Contains(string(b1), `"type":"text_delta"`) || !strings.Contains(string(b1), "Hello from DeepSeek!") {
		t.Fatalf("expected translated Anthropic SSE events, got: %s", string(b1))
	}

	// 2. Codex OpenAI Responses API
	codexReq := `{"model":"gpt-5-codex","stream":true,"instructions":"You are Codex CLI","input":[{"role":"user","content":"Write tests"}]}`
	req2, _ := http.NewRequest(http.MethodPost, gwSrv.URL+"/openai/v1/responses", bytes.NewBufferString(codexReq))
	req2.Header.Set("User-Agent", "openai-codex/0.1")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if !strings.Contains(string(b2), "Codex patch ready.") {
		t.Fatalf("unexpected codex responses body: %s", string(b2))
	}

	time.Sleep(150 * time.Millisecond)

	stats, err := store.GetOverviewStats(24, "")
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalRequests != 2 {
		js, _ := json.MarshalIndent(stats, "", "  ")
		t.Fatalf("expected 2 requests in overview stats, got %d: %s", stats.TotalRequests, string(js))
	}
	if stats.TotalCacheRead != 4600 || stats.TotalReasoning != 120 {
		t.Fatalf("unexpected aggregated tokens: cache_read=%d reasoning=%d", stats.TotalCacheRead, stats.TotalReasoning)
	}
	fmt.Printf("Overview verified: reqs=%d cost=$%.6f cache_hit=%.1f%%\n", stats.TotalRequests, stats.TotalCostUSD, stats.CacheHitRate*100)
}

func TestPromoteProviderAndShutdownHook(t *testing.T) {
	tmpDir := t.TempDir()
	cfgMgr, _ := config.NewManager(tmpDir)
	store, _ := storage.Open(tmpDir)
	defer store.Close()

	p1, _ := cfgMgr.UpsertProvider(config.Provider{Name: "P1", Protocol: config.ProtocolAnthropic, BaseURL: "https://a.test", Enabled: true})
	p2, _ := cfgMgr.UpsertProvider(config.Provider{Name: "P2", Protocol: config.ProtocolAnthropic, BaseURL: "https://b.test", Enabled: true})

	prof, _ := cfgMgr.FindProfileBySlug("default")
	prof.AnthropicRoute.ProviderIDs = []string{p1.ID, p2.ID}
	_, _ = cfgMgr.UpsertProfile(prof)

	srv := server.New(cfgMgr, store)
	shutdownCalled := make(chan bool, 1)
	srv.SetShutdownHook(func() { shutdownCalled <- true })

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Promote P2 to primary
	resp, err := http.Post(ts.URL+"/api/v1/profiles/default/promote", "application/json", bytes.NewBufferString(fmt.Sprintf(`{"protocol":"anthropic","provider_id":%q}`, p2.ID)))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("promote failed: err=%v status=%v", err, resp)
	}
	resp.Body.Close()

	updated, _ := cfgMgr.FindProfileBySlug("default")
	if len(updated.AnthropicRoute.ProviderIDs) < 2 || updated.AnthropicRoute.ProviderIDs[0] != p2.ID {
		t.Fatalf("expected P2 promoted to index 0, got %+v", updated.AnthropicRoute.ProviderIDs)
	}

	// 2. Shutdown hook
	resp2, err := http.Post(ts.URL+"/api/v1/shutdown", "application/json", nil)
	if err != nil || resp2.StatusCode != http.StatusOK {
		t.Fatalf("shutdown failed: err=%v", err)
	}
	resp2.Body.Close()
	select {
	case <-shutdownCalled:
	case <-time.After(1 * time.Second):
		t.Fatal("shutdown hook was not triggered")
	}
}
