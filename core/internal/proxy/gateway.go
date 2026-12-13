package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shande/shande-switch/core/internal/config"
	"github.com/shande/shande-switch/core/internal/inspector"
	"github.com/shande/shande-switch/core/internal/router"
	"github.com/shande/shande-switch/core/internal/storage"
)

type EventBroadcaster interface {
	Broadcast(eventType string, payload any)
}

type Gateway struct {
	cfgMgr *config.Manager
	router *router.Engine
	store  *storage.Store
	hub    EventBroadcaster
	client *http.Client
}

func NewGateway(cfgMgr *config.Manager, rt *router.Engine, store *storage.Store, hub EventBroadcaster) *Gateway {
	return &Gateway{
		cfgMgr: cfgMgr,
		router: rt,
		store:  store,
		hub:    hub,
		client: &http.Client{
			Transport: &http.Transport{
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 20,
				IdleConnTimeout:     90 * time.Second,
			},
		},
	}
}

// ParseProxyPath extracts profileSlug, incoming protocol, and canonical endpoint path from incoming URLs like:
//   /v1/messages
//   /anthropic/v1/messages
//   /openai/v1/chat/completions
//   /openai/v1/responses
//   /p/work/anthropic/v1/messages
//   /p/work/v1/responses
func ParseProxyPath(urlPath string) (profileSlug string, incomingProto config.Protocol, endpoint string, isProxy bool) {
	p := urlPath
	if strings.HasPrefix(p, "/p/") {
		rest := strings.TrimPrefix(p, "/p/")
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) == 2 {
			profileSlug = parts[0]
			p = "/" + parts[1]
		}
	}

	switch {
	case strings.HasPrefix(p, "/anthropic/"):
		endpoint = strings.TrimPrefix(p, "/anthropic")
		if !strings.HasPrefix(endpoint, "/v1/") {
			endpoint = "/v1" + endpoint
		}
		return profileSlug, config.ProtocolAnthropic, endpoint, true
	case strings.HasPrefix(p, "/openai/"):
		endpoint = strings.TrimPrefix(p, "/openai")
		if !strings.HasPrefix(endpoint, "/v1/") {
			endpoint = "/v1" + endpoint
		}
		return profileSlug, config.ProtocolOpenAI, endpoint, true
	case strings.HasPrefix(p, "/v1/messages"):
		return profileSlug, config.ProtocolAnthropic, p, true
	case strings.HasPrefix(p, "/v1/chat/completions"), strings.HasPrefix(p, "/v1/responses"), strings.HasPrefix(p, "/v1/models"), strings.HasPrefix(p, "/v1/embeddings"):
		return profileSlug, config.ProtocolOpenAI, p, true
	default:
		return "", "", "", false
	}
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	profileSlug, incomingProto, endpoint, ok := ParseProxyPath(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}

	// Virtual key profile detection if path did not explicitly specify /p/<slug>
	if profileSlug == "" {
		if vSlug := ExtractVirtualProfile(r.Header); vSlug != "" {
			if _, exists := g.cfgMgr.FindProfileBySlug(vSlug); exists {
				profileSlug = vSlug
			} else if idx := strings.Index(vSlug, "-"); idx > 0 {
				prefix := vSlug[:idx]
				if _, exists := g.cfgMgr.FindProfileBySlug(prefix); exists {
					profileSlug = prefix
				}
			}
		}
	}

	rawReqBody, err := io.ReadAll(io.LimitReader(r.Body, 32*1024*1024))
	if err != nil {
		writeProxyError(w, http.StatusBadRequest, incomingProto, "failed to read request body: "+err.Error())
		return
	}

	inspectorProto := string(incomingProto)
	if strings.Contains(endpoint, "/responses") {
		inspectorProto = "openai-responses"
	}

	reqAnalysis := inspector.AnalyzeRequest(inspectorProto, r.Header, rawReqBody)
	plan := g.router.Resolve(profileSlug, incomingProto, reqAnalysis.Model)

	if len(plan.Candidates) == 0 {
		writeProxyError(w, http.StatusServiceUnavailable, incomingProto,
			fmt.Sprintf("Shande Switch: no enabled %s provider configured for profile '%s'. Please add a provider in the dashboard.", incomingProto, plan.Profile.Slug))
		return
	}

	reqID := "req-" + uuid.NewString()[:12]
	startTime := time.Now()
	var failoverTrace []storage.FailoverAttempt

	var finalResp *http.Response
	var chosenProvider config.Provider
	var actualModel string
	var translated bool
	var upstreamErr error

	for attemptIdx, cand := range plan.Candidates {
		attemptStart := time.Now()
		actualModel = plan.TargetModel
		if actualModel == "" {
			actualModel = reqAnalysis.Model
		}
		translated = (incomingProto == config.ProtocolAnthropic && cand.Protocol == config.ProtocolOpenAI)

		upstreamBody := rawReqBody
		upstreamEndpoint := endpoint
		if translated {
			tBody, _, tErr := TranslateAnthropicToOpenAIRequest(rawReqBody, actualModel)
			if tErr != nil {
				failoverTrace = append(failoverTrace, storage.FailoverAttempt{
					ProviderID: cand.ID, ProviderName: cand.Name, Error: "translation failed: " + tErr.Error(), DurationMs: time.Since(attemptStart).Milliseconds(),
				})
				continue
			}
			upstreamBody = tBody
			upstreamEndpoint = "/v1/chat/completions"
		} else {
			upstreamBody = rewriteBodyModelAndUsage(rawReqBody, incomingProto, endpoint, actualModel, reqAnalysis.Stream)
		}

		upstreamURL := BuildUpstreamURL(cand.BaseURL, upstreamEndpoint, r.URL.RawQuery)
		timeout := time.Duration(cand.TimeoutSec) * time.Second
		if timeout <= 0 {
			timeout = 180 * time.Second
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		upReq, reqErr := http.NewRequestWithContext(ctx, r.Method, upstreamURL, bytes.NewReader(upstreamBody))
		if reqErr != nil {
			cancel()
			failoverTrace = append(failoverTrace, storage.FailoverAttempt{
				ProviderID: cand.ID, ProviderName: cand.Name, Error: reqErr.Error(), DurationMs: time.Since(attemptStart).Milliseconds(),
			})
			continue
		}

		copyRequestHeaders(upReq.Header, r.Header)
		ApplyProviderAuth(upReq.Header, cand)
		upReq.Header.Set("Content-Type", "application/json")
		upReq.Header.Del("Accept-Encoding") // avoid gzipped SSE complicating tee parsing

		resp, doErr := g.client.Do(upReq)
		if doErr != nil {
			cancel()
			upstreamErr = doErr
			g.router.MarkCooldown(cand.ID, plan.Policy.CooldownSec)
			failoverTrace = append(failoverTrace, storage.FailoverAttempt{
				ProviderID: cand.ID, ProviderName: cand.Name, Error: doErr.Error(), DurationMs: time.Since(attemptStart).Milliseconds(),
			})
			continue
		}

		// Failover check before committing headers to the client
		if shouldFailover(resp.StatusCode) && attemptIdx < len(plan.Candidates)-1 {
			errSnippet, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			_ = resp.Body.Close()
			cancel()
			g.router.MarkCooldown(cand.ID, plan.Policy.CooldownSec)
			failoverTrace = append(failoverTrace, storage.FailoverAttempt{
				ProviderID: cand.ID, ProviderName: cand.Name, StatusCode: resp.StatusCode,
				Error: strings.TrimSpace(string(errSnippet)), DurationMs: time.Since(attemptStart).Milliseconds(),
			})
			if g.hub != nil {
				g.hub.Broadcast("failover", map[string]any{
					"request_id": reqID,
					"from":       cand.Name,
					"status":     resp.StatusCode,
					"profile":    plan.Profile.Slug,
				})
			}
			continue
		}

		chosenProvider = cand
		finalResp = resp
		defer cancel()
		break
	}

	if finalResp == nil {
		errMsg := "all upstream providers failed"
		if upstreamErr != nil {
			errMsg = upstreamErr.Error()
		}
		g.persistRecord(reqID, startTime, 0, plan.Profile.Slug, reqAnalysis, inspector.ResponseAnalysis{},
			chosenProvider, string(incomingProto), "", false, actualModel, endpoint, http.StatusBadGateway,
			r.Header, rawReqBody, nil, nil, failoverTrace, errMsg)
		writeProxyError(w, http.StatusBadGateway, incomingProto, "Shande Switch: "+errMsg)
		return
	}
	defer finalResp.Body.Close()

	// Record headers & stream response with zero-latency flushing
	var respBuf bytes.Buffer
	var ttftMs int64
	firstByteSeen := false
	markFirstByte := func() {
		if !firstByteSeen {
			firstByteSeen = true
			ttftMs = time.Since(startTime).Milliseconds()
		}
	}

	respCT := finalResp.Header.Get("Content-Type")
	isUpstreamSSE := strings.Contains(strings.ToLower(respCT), "text/event-stream")

	if translated && finalResp.StatusCode >= 200 && finalResp.StatusCode < 300 {
		if reqAnalysis.Stream && isUpstreamSSE {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("X-Shande-Provider", chosenProvider.Name)
			w.Header().Set("X-Shande-Translated", "true")
			w.WriteHeader(finalResp.StatusCode)
			_ = StreamOpenAISSEToAnthropic(finalResp.Body, w, &respBuf, actualModel, markFirstByte)
			respCT = "text/event-stream"
		} else {
			rawUp, _ := io.ReadAll(finalResp.Body)
			markFirstByte()
			converted, cErr := TranslateOpenAIJSONToAnthropic(rawUp, actualModel)
			if cErr != nil {
				converted = rawUp
			}
			respBuf.Write(converted)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Shande-Provider", chosenProvider.Name)
			w.Header().Set("X-Shande-Translated", "true")
			w.WriteHeader(finalResp.StatusCode)
			_, _ = w.Write(converted)
			respCT = "application/json"
		}
	} else {
		copyResponseHeaders(w.Header(), finalResp.Header)
		w.Header().Set("X-Shande-Provider", chosenProvider.Name)
		w.Header().Set("X-Shande-Profile", plan.Profile.Slug)
		w.WriteHeader(finalResp.StatusCode)

		flusher, hasFlusher := w.(http.Flusher)
		buf := make([]byte, 16*1024)
		for {
			n, rErr := finalResp.Body.Read(buf)
			if n > 0 {
				markFirstByte()
				chunk := buf[:n]
				_, _ = w.Write(chunk)
				if hasFlusher {
					flusher.Flush()
				}
				// Cap stored raw payload at 4MB to avoid unbounded memory
				if respBuf.Len() < 4*1024*1024 {
					respBuf.Write(chunk)
				}
			}
			if rErr != nil {
				break
			}
		}
	}

	// Parse response usage & timeline (translated responses are already normalized to Anthropic format)
	parseProto := inspectorProto
	if translated {
		parseProto = "anthropic"
	}
	respAnalysis := inspector.AnalyzeResponse(parseProto, respCT, respBuf.Bytes())
	if respAnalysis.Model != "" {
		actualModel = respAnalysis.Model
	}

	errMsg := ""
	if finalResp.StatusCode >= 400 {
		errMsg = strings.TrimSpace(string(respBuf.Bytes()))
		if len(errMsg) > 500 {
			errMsg = errMsg[:500]
		}
	}

	// Persist asynchronously so client disconnect/completion is instant
	go g.persistRecord(
		reqID, startTime, ttftMs, plan.Profile.Slug, reqAnalysis, respAnalysis,
		chosenProvider, string(incomingProto), string(chosenProvider.Protocol), translated,
		actualModel, endpoint, finalResp.StatusCode,
		r.Header.Clone(), rawReqBody, finalResp.Header.Clone(), respBuf.Bytes(), failoverTrace, errMsg,
	)
}

func (g *Gateway) persistRecord(
	reqID string,
	startTime time.Time,
	ttftMs int64,
	profileSlug string,
	reqA inspector.RequestAnalysis,
	respA inspector.ResponseAnalysis,
	prov config.Provider,
	protoIn, protoOut string,
	translated bool,
	actualModel, endpoint string,
	statusCode int,
	reqHeaders http.Header,
	rawReqBody []byte,
	respHeaders http.Header,
	rawRespBody []byte,
	failoverTrace []storage.FailoverAttempt,
	errMsg string,
) {
	durMs := time.Since(startTime).Milliseconds()
	if durMs <= 0 {
		durMs = 1
	}

	usage := respA.Usage
	usage.Normalize()
	calibrated := inspector.CalibrateAnatomy(reqA.Anatomy, usage.EffectiveInputTokens())

	cfg := g.cfgMgr.Get()
	costUSD, cacheSavedUSD := config.EstimateCost(
		actualModel, &prov, cfg.PricingOverrides,
		usage.InputTokens, usage.OutputTokens, usage.CacheWriteTokens, usage.CacheReadTokens,
	)

	var tps float64
	if usage.OutputTokens > 0 && durMs > ttftMs {
		genSec := float64(durMs-ttftMs) / 1000.0
		if genSec > 0.01 {
			tps = float64(usage.OutputTokens) / genSec
		}
	}

	sessionID, _ := g.store.ResolveOrCreateSession(profileSlug, reqA.ClientType, reqA.SessionFingerprint, reqA.SessionTitle, startTime)

	rec := storage.RequestRecord{
		ID:               reqID,
		SessionID:        sessionID,
		ProfileSlug:      profileSlug,
		ClientType:       reqA.ClientType,
		ProtocolIn:       protoIn,
		ProtocolOut:      protoOut,
		Translated:       translated,
		ProviderID:       prov.ID,
		ProviderName:     prov.Name,
		ModelRequested:   reqA.Model,
		ModelActual:      actualModel,
		Endpoint:         endpoint,
		StatusCode:       statusCode,
		Stream:           reqA.Stream,
		TTFTMs:           ttftMs,
		DurationMs:       durMs,
		TPS:              tps,
		InputTokens:      usage.InputTokens,
		OutputTokens:     usage.OutputTokens,
		CacheWriteTokens: usage.CacheWriteTokens,
		CacheReadTokens:  usage.CacheReadTokens,
		ReasoningTokens:  usage.ReasoningTokens,
		TotalTokens:      usage.TotalTokens,
		CacheHitRate:     usage.CacheHitRate(),
		CostUSD:          costUSD,
		CacheSavedUSD:    cacheSavedUSD,
		CtxSystemTokens:  calibrated.SystemTokens,
		CtxToolsTokens:   calibrated.ToolsTokens,
		CtxHistoryTokens: calibrated.HistoryTokens,
		CtxCurrentTokens: calibrated.CurrentTokens,
		FailoverTrace:    failoverTrace,
		ErrorMessage:     errMsg,
		CreatedAt:        startTime.UTC(),
	}

	timeline := append([]inspector.TimelineItem{}, reqA.Timeline...)
	timeline = append(timeline, respA.Timeline...)

	payload := &storage.RequestPayload{
		RequestID:       reqID,
		RequestHeaders:  sanitizeHeaders(reqHeaders),
		RequestBody:     string(rawReqBody),
		ResponseHeaders: sanitizeHeaders(respHeaders),
		ResponseBody:    string(rawRespBody),
		Timeline:        timeline,
	}

	_ = g.store.RecordRequest(rec, payload)

	if g.hub != nil {
		g.hub.Broadcast("request_completed", rec)
	}
}

func rewriteBodyModelAndUsage(raw []byte, proto config.Protocol, endpoint, targetModel string, isStream bool) []byte {
	if len(raw) == 0 {
		return raw
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw
	}
	changed := false
	if targetModel != "" && m["model"] != targetModel {
		m["model"] = targetModel
		changed = true
	}
	// Ensure OpenAI Chat streaming responses include token usage in the final SSE chunk
	if proto == config.ProtocolOpenAI && strings.Contains(endpoint, "/chat/completions") && isStream {
		if _, exists := m["stream_options"]; !exists {
			m["stream_options"] = map[string]any{"include_usage": true}
			changed = true
		}
	}
	if !changed {
		return raw
	}
	b, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return b
}

func shouldFailover(status int) bool {
	return status == http.StatusUnauthorized ||
		status == http.StatusPaymentRequired ||
		status == http.StatusForbidden ||
		status == http.StatusTooManyRequests ||
		status >= 500
}

func copyRequestHeaders(dst, src http.Header) {
	skip := map[string]bool{
		"Connection": true, "Keep-Alive": true, "Proxy-Authenticate": true,
		"Proxy-Authorization": true, "Te": true, "Trailers": true,
		"Transfer-Encoding": true, "Upgrade": true, "Content-Length": true,
	}
	for k, vals := range src {
		if skip[http.CanonicalHeaderKey(k)] {
			continue
		}
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func copyResponseHeaders(dst, src http.Header) {
	skip := map[string]bool{
		"Connection": true, "Keep-Alive": true, "Transfer-Encoding": true,
		"Content-Length": true,
	}
	for k, vals := range src {
		if skip[http.CanonicalHeaderKey(k)] {
			continue
		}
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func sanitizeHeaders(h http.Header) map[string]string {
	out := make(map[string]string, len(h))
	for k, vals := range h {
		lk := strings.ToLower(k)
		v := strings.Join(vals, ", ")
		if lk == "authorization" || lk == "x-api-key" || strings.Contains(lk, "secret") || strings.Contains(lk, "token") {
			v = config.MaskAPIKey(v)
		}
		out[k] = v
	}
	return out
}

func writeProxyError(w http.ResponseWriter, status int, proto config.Protocol, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if proto == config.ProtocolAnthropic {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"type": "error",
			"error": map[string]any{
				"type":    "proxy_error",
				"message": msg,
			},
		})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"message": msg,
			"type":    "proxy_error",
		},
	})
}
