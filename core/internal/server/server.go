package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shande/shande-switch/core/internal/config"
	"github.com/shande/shande-switch/core/internal/localwatch"
	"github.com/shande/shande-switch/core/internal/proxy"
	"github.com/shande/shande-switch/core/internal/router"
	"github.com/shande/shande-switch/core/internal/storage"
	"github.com/shande/shande-switch/core/internal/syncer"
	"github.com/shande/shande-switch/core/ui"
)

const CoreVersion = "0.2.4"

type Server struct {
	cfgMgr     *config.Manager
	store      *storage.Store
	router     *router.Engine
	gateway    *proxy.Gateway
	syncer     *syncer.Manager
	watcher    *localwatch.Watcher
	wsHub      *WSHub
	started    time.Time
	listenHost string
	listenPort int
	onShutdown func()
}

func New(cfgMgr *config.Manager, store *storage.Store) *Server {
	hub := NewWSHub()
	rt := router.NewEngine(cfgMgr)
	gw := proxy.NewGateway(cfgMgr, rt, store, hub)
	sy := syncer.NewManager(cfgMgr.DataDir(), cfgMgr)
	wt := localwatch.NewWatcher(cfgMgr, store, hub)

	s := &Server{
		cfgMgr:  cfgMgr,
		store:   store,
		router:  rt,
		gateway: gw,
		syncer:  sy,
		watcher: wt,
		wsHub:   hub,
		started: time.Now().UTC(),
	}

	cfgMgr.OnChange(func(c config.AppConfig) {
		masked := cfgMgr.GetMasked()
		masked.Host, masked.Port = s.effectiveAddr(masked)
		hub.Broadcast("config_updated", masked)
	})
	return s
}

func (s *Server) StartBackground(ctx context.Context) {
	if s.watcher != nil {
		s.watcher.Start(ctx)
	}
}

func (s *Server) SetListenAddr(host string, port int) {
	s.listenHost = host
	s.listenPort = port
	s.syncer.SetListenAddr(host, port)
}

func (s *Server) SetShutdownHook(fn func()) {
	s.onShutdown = fn
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Health, status & lifecycle
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/api/v1/status", s.handleStatus)
	mux.HandleFunc("/api/v1/shutdown", s.handleShutdown)
	mux.HandleFunc("/api/v1/ws", s.wsHub.HandleWS)

	// Config & settings
	mux.HandleFunc("/api/v1/config", s.handleConfig)
	mux.HandleFunc("/api/v1/pricing", s.handlePricing)

	// Providers CRUD & probe
	mux.HandleFunc("/api/v1/providers", s.handleProviders)
	mux.HandleFunc("/api/v1/providers/", s.handleProviderByID)

	// Profiles CRUD
	mux.HandleFunc("/api/v1/profiles", s.handleProfiles)
	mux.HandleFunc("/api/v1/profiles/", s.handleProfileBySlug)

	// Analytics & Inspector
	mux.HandleFunc("/api/v1/stats/overview", s.handleOverviewStats)
	mux.HandleFunc("/api/v1/requests", s.handleRequests)
	mux.HandleFunc("/api/v1/requests/", s.handleRequestByID)
	mux.HandleFunc("/api/v1/sessions", s.handleSessions)
	mux.HandleFunc("/api/v1/sessions/", s.handleSessionByID)

	// CLI Sync & Local Log Watcher
	mux.HandleFunc("/api/v1/sync/detect", s.handleSyncDetect)
	mux.HandleFunc("/api/v1/sync/import", s.handleSyncImport)
	mux.HandleFunc("/api/v1/sync/apply", s.handleSyncApply)
	mux.HandleFunc("/api/v1/sync/apply-direct", s.handleSyncApplyDirect)
	mux.HandleFunc("/api/v1/sync/backups", s.handleSyncBackups)
	mux.HandleFunc("/api/v1/sync/rollback", s.handleSyncRollback)
	mux.HandleFunc("/api/v1/sync/env", s.handleSyncEnv)
	mux.HandleFunc("/api/v1/localwatch/sync", s.handleLocalWatchSync)

	// Static Web UI fallback
	distFS, err := fs.Sub(ui.Assets, "dist")
	var fileServer http.Handler
	if err == nil {
		fileServer = http.FileServer(http.FS(distFS))
	}

	return withCORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1. Proxy traffic first
		if _, _, _, isProxy := proxy.ParseProxyPath(r.URL.Path); isProxy {
			s.gateway.ServeHTTP(w, r)
			return
		}
		// 2. API & health
		if r.URL.Path == "/healthz" || strings.HasPrefix(r.URL.Path, "/api/") {
			mux.ServeHTTP(w, r)
			return
		}
		// 3. Embedded SPA Web UI
		if fileServer != nil {
			cleanPath := strings.TrimPrefix(r.URL.Path, "/")
			if cleanPath == "" {
				cleanPath = "index.html"
			}
			if _, statErr := fs.Stat(distFS, cleanPath); statErr == nil {
				if cleanPath == "index.html" {
					w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
					w.Header().Set("Pragma", "no-cache")
					w.Header().Set("Expires", "0")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
			// SPA history fallback
			w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
			w.Header().Set("Pragma", "no-cache")
			w.Header().Set("Expires", "0")
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			fileServer.ServeHTTP(w, r2)
			return
		}
		http.NotFound(w, r)
	}))
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "ok",
		"service":    "shande-core",
		"version":    CoreVersion,
		"started_at": s.started,
	})
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": CoreVersion})
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	if s.onShutdown != nil {
		go func() {
			time.Sleep(100 * time.Millisecond)
			s.onShutdown()
		}()
	}
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfgMgr.GetMasked()
	host, port := s.effectiveAddr(cfg)
	today, _ := s.store.GetOverviewStats(24, "")
	cooldowns := s.router.CooldownSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"version":        CoreVersion,
		"host":           host,
		"port":           port,
		"active_profile": cfg.ActiveProfile,
		"provider_count": len(cfg.Providers),
		"profile_count":  len(cfg.Profiles),
		"cooldowns":      cooldowns,
		"today":          today,
	})
}

func (s *Server) effectiveAddr(cfg config.AppConfig) (string, int) {
	host := cfg.Host
	port := cfg.Port
	if s.listenHost != "" {
		host = s.listenHost
	}
	if s.listenPort > 0 {
		port = s.listenPort
	}
	return host, port
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := s.cfgMgr.GetMasked()
		cfg.Host, cfg.Port = s.effectiveAddr(cfg)
		writeJSON(w, http.StatusOK, cfg)
	case http.MethodPatch, http.MethodPut:
		var patch struct {
			Language      *string `json:"language"`
			PrivacyMask   *bool   `json:"privacy_mask"`
			RetentionDays *int    `json:"retention_days"`
			MaxPayloadMB  *int    `json:"max_payload_mb"`
			ActiveProfile *string `json:"active_profile"`
		}
		if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		err := s.cfgMgr.UpdateSettings(func(c *config.AppConfig) {
			if patch.Language != nil {
				c.Language = *patch.Language
			}
			if patch.PrivacyMask != nil {
				c.PrivacyMask = *patch.PrivacyMask
			}
			if patch.RetentionDays != nil && *patch.RetentionDays > 0 {
				c.RetentionDays = *patch.RetentionDays
			}
			if patch.MaxPayloadMB != nil && *patch.MaxPayloadMB > 0 {
				c.MaxPayloadMB = *patch.MaxPayloadMB
			}
			if patch.ActiveProfile != nil && *patch.ActiveProfile != "" {
				c.ActiveProfile = *patch.ActiveProfile
			}
		})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if patch.RetentionDays != nil || patch.MaxPayloadMB != nil {
			cur := s.cfgMgr.Get()
			go func(days, mb int) {
				_, _ = s.store.PruneOldPayloads(days, mb)
			}(cur.RetentionDays, cur.MaxPayloadMB)
		}
		out := s.cfgMgr.GetMasked()
		out.Host, out.Port = s.effectiveAddr(out)
		writeJSON(w, http.StatusOK, out)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handlePricing(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfgMgr.Get()
	writeJSON(w, http.StatusOK, map[string]any{
		"defaults":  config.DefaultPricing,
		"overrides": cfg.PricingOverrides,
	})
}

func (s *Server) handleProviders(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := s.cfgMgr.GetMasked()
		cooldowns := s.router.CooldownSnapshot()
		writeJSON(w, http.StatusOK, map[string]any{
			"providers": cfg.Providers,
			"cooldowns": cooldowns,
		})
	case http.MethodPost:
		var p config.Provider
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		saved, err := s.cfgMgr.UpsertProvider(p)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		saved.APIKey = config.MaskAPIKey(saved.APIKey)
		writeJSON(w, http.StatusOK, saved)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleProviderByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/providers/")
	parts := strings.Split(rest, "/")
	id := parts[0]
	if id == "" {
		writeErr(w, http.StatusBadRequest, "missing provider id")
		return
	}

	if len(parts) == 2 && parts[1] == "test" && r.Method == http.MethodPost {
		s.testProvider(w, r, id)
		return
	}

	switch r.Method {
	case http.MethodPut, http.MethodPatch:
		var p config.Provider
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		p.ID = id
		saved, err := s.cfgMgr.UpsertProvider(p)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		s.router.ClearCooldown(id)
		saved.APIKey = config.MaskAPIKey(saved.APIKey)
		writeJSON(w, http.StatusOK, saved)
	case http.MethodDelete:
		if err := s.cfgMgr.DeleteProvider(id); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) testProvider(w http.ResponseWriter, r *http.Request, id string) {
	prov, ok := s.cfgMgr.GetProvider(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "provider not found")
		return
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()

	var probeURL string
	var req *http.Request
	var err error
	if prov.Protocol == config.ProtocolOpenAI {
		probeURL = proxy.BuildUpstreamURL(prov.BaseURL, "/v1/models", "")
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	} else {
		probeURL = proxy.BuildUpstreamURL(prov.BaseURL, "/v1/models", "")
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error(), "latency_ms": time.Since(start).Milliseconds()})
		return
	}
	proxy.ApplyProviderAuth(req.Header, prov)
	resp, err := http.DefaultClient.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error(), "latency_ms": latency})
		return
	}
	defer resp.Body.Close()

	// Some Anthropic relays don't implement GET /v1/models and return 404/405 while still reachable & authenticated
	okStatus := resp.StatusCode >= 200 && resp.StatusCode < 400
	if prov.Protocol == config.ProtocolAnthropic && (resp.StatusCode == 404 || resp.StatusCode == 405) {
		okStatus = true
	}
	if okStatus {
		s.router.ClearCooldown(id)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          okStatus,
		"status_code": resp.StatusCode,
		"latency_ms":  latency,
		"probe_url":   probeURL,
	})
}

func (s *Server) handleProfiles(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := s.cfgMgr.Get()
		writeJSON(w, http.StatusOK, map[string]any{
			"profiles":       cfg.Profiles,
			"active_profile": cfg.ActiveProfile,
		})
	case http.MethodPost:
		var prof config.Profile
		if err := json.NewDecoder(r.Body).Decode(&prof); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		saved, err := s.cfgMgr.UpsertProfile(prof)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, saved)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleProfileBySlug(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/profiles/")
	parts := strings.Split(rest, "/")
	slug := parts[0]
	if slug == "" {
		writeErr(w, http.StatusBadRequest, "missing profile slug")
		return
	}
	if len(parts) == 2 && parts[1] == "promote" && r.Method == http.MethodPost {
		s.promoteProviderInProfile(w, r, slug)
		return
	}
	switch r.Method {
	case http.MethodPut, http.MethodPatch:
		var prof config.Profile
		if err := json.NewDecoder(r.Body).Decode(&prof); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		prof.Slug = slug
		saved, err := s.cfgMgr.UpsertProfile(prof)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, saved)
	case http.MethodDelete:
		if err := s.cfgMgr.DeleteProfile(slug); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"deleted": slug})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *Server) promoteProviderInProfile(w http.ResponseWriter, r *http.Request, slug string) {
	var body struct {
		Protocol   config.Protocol `json:"protocol"`
		ProviderID string          `json:"provider_id"`
		SyncDirect bool            `json:"sync_direct"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.ProviderID == "" {
		writeErr(w, http.StatusBadRequest, "provider_id is required")
		return
	}
	prof, ok := s.cfgMgr.FindProfileBySlug(slug)
	if !ok {
		writeErr(w, http.StatusNotFound, "profile not found")
		return
	}
	moveFirst := func(ids []string, target string) []string {
		out := []string{target}
		for _, id := range ids {
			if id != target {
				out = append(out, id)
			}
		}
		return out
	}
	if body.Protocol == config.ProtocolOpenAI {
		prof.OpenAIRoute.ProviderIDs = moveFirst(prof.OpenAIRoute.ProviderIDs, body.ProviderID)
	} else {
		prof.AnthropicRoute.ProviderIDs = moveFirst(prof.AnthropicRoute.ProviderIDs, body.ProviderID)
	}
	saved, err := s.cfgMgr.UpsertProfile(prof)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.router.ClearCooldown(body.ProviderID)

	// When requested by UI ("Switch to Primary") and the local CLI/extension is in Direct Mode (not proxied),
	// also sync the promoted provider directly into ~/.claude/settings.json or ~/.codex/config.toml.
	directSynced := false
	targetClient := "claude-code"
	if body.Protocol == config.ProtocolOpenAI {
		targetClient = "codex"
	}
	if body.SyncDirect {
		for _, c := range s.syncer.Detect() {
			if c.Client == targetClient && c.Exists && !c.IsProxied {
				if _, syncErr := s.syncer.ApplyDirectProvider(targetClient, body.ProviderID); syncErr == nil {
					directSynced = true
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"profile":       saved,
		"direct_synced": directSynced,
		"client":        targetClient,
	})
}

func (s *Server) handleOverviewStats(w http.ResponseWriter, r *http.Request) {
	hoursParam := r.URL.Query().Get("hours")
	hours := 24
	if hoursParam != "" {
		if h, err := strconv.Atoi(hoursParam); err == nil && h >= 0 {
			hours = h // 0 means All Time
		}
	}
	profile := r.URL.Query().Get("profile")
	stats, err := s.store.GetOverviewStats(hours, profile)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleRequests(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	recs, total, err := s.store.ListRequests(storage.RequestFilter{
		ProfileSlug: q.Get("profile"),
		ProviderID:  q.Get("provider_id"),
		Model:       q.Get("model"),
		SessionID:   q.Get("session_id"),
		StatusOnly:  q.Get("status"),
		Search:      q.Get("q"),
		Limit:       limit,
		Offset:      offset,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": recs, "total": total})
}

func (s *Server) handleRequestByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/requests/")
	if id == "" {
		writeErr(w, http.StatusBadRequest, "missing request id")
		return
	}
	detail, err := s.store.GetRequestDetail(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	items, total, err := s.store.ListSessions(q.Get("profile"), limit, offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (s *Server) handleSessionByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/sessions/")
	if id == "" {
		writeErr(w, http.StatusBadRequest, "missing session id")
		return
	}
	detail, err := s.store.GetSessionDetail(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleSyncDetect(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"clients": s.syncer.Detect()})
}

func (s *Server) handleSyncImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	imported, err := s.syncer.ImportExisting()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"imported": imported})
}

func (s *Server) handleSyncApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Client  string `json:"client"`
		Profile string `json:"profile"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var bi syncer.BackupInfo
	var err error
	switch req.Client {
	case "claude-code":
		bi, err = s.syncer.ApplyToClaude(req.Profile)
	case "codex":
		bi, err = s.syncer.ApplyToCodex(req.Profile)
	default:
		writeErr(w, http.StatusBadRequest, "unknown client: "+req.Client)
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "backup": bi})
}

func (s *Server) handleSyncBackups(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"backups": s.syncer.ListBackups()})
}

func (s *Server) handleSyncRollback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		BackupID string `json:"backup_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.syncer.Rollback(req.BackupID); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSyncEnv(w http.ResponseWriter, r *http.Request) {
	profile := r.URL.Query().Get("profile")
	writeJSON(w, http.StatusOK, map[string]any{"env": s.syncer.EnvSnippet(profile)})
}

func (s *Server) handleSyncApplyDirect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Client     string `json:"client"`
		ProviderID string `json:"provider_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	bi, err := s.syncer.ApplyDirectProvider(req.Client, req.ProviderID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "backup": bi})
}

func (s *Server) handleLocalWatchSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	n, err := s.watcher.ScanNow()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ingested": n})
}

func isAllowedLocalOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	if strings.HasPrefix(origin, "vscode-webview://") {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			if !isAllowedLocalOrigin(origin) {
				// Block cross-site requests from arbitrary public websites to localhost control plane
				if strings.HasPrefix(r.URL.Path, "/api/") {
					writeErr(w, http.StatusForbidden, "forbidden origin")
					return
				}
			} else {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Api-Key")
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
