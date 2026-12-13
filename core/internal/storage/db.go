package storage

import (
	"bytes"
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/shande/shande-switch/core/internal/inspector"
	_ "modernc.org/sqlite"
)

type Store struct {
	db        *sql.DB
	sessionMu sync.Mutex
}

type FailoverAttempt struct {
	ProviderID   string `json:"provider_id"`
	ProviderName string `json:"provider_name"`
	StatusCode   int    `json:"status_code"`
	Error        string `json:"error,omitempty"`
	DurationMs   int64  `json:"duration_ms"`
}

type RequestRecord struct {
	ID               string            `json:"id"`
	SessionID        string            `json:"session_id"`
	ProfileSlug      string            `json:"profile_slug"`
	ClientType       string            `json:"client_type"`
	ProtocolIn       string            `json:"protocol_in"`
	ProtocolOut      string            `json:"protocol_out"`
	Translated       bool              `json:"translated"`
	ProviderID       string            `json:"provider_id"`
	ProviderName     string            `json:"provider_name"`
	ModelRequested   string            `json:"model_requested"`
	ModelActual      string            `json:"model_actual"`
	Endpoint         string            `json:"endpoint"`
	StatusCode       int               `json:"status_code"`
	Stream           bool              `json:"stream"`
	TTFTMs           int64             `json:"ttft_ms"`
	DurationMs       int64             `json:"duration_ms"`
	TPS              float64           `json:"tps"`
	InputTokens      int64             `json:"input_tokens"`
	OutputTokens     int64             `json:"output_tokens"`
	CacheWriteTokens int64             `json:"cache_write_tokens"`
	CacheReadTokens  int64             `json:"cache_read_tokens"`
	ReasoningTokens  int64             `json:"reasoning_tokens"`
	TotalTokens      int64             `json:"total_tokens"`
	CacheHitRate     float64           `json:"cache_hit_rate"`
	CostUSD          float64           `json:"cost_usd"`
	CacheSavedUSD    float64           `json:"cache_saved_usd"`
	CtxSystemTokens  int64             `json:"ctx_system_tokens"`
	CtxToolsTokens   int64             `json:"ctx_tools_tokens"`
	CtxHistoryTokens int64             `json:"ctx_history_tokens"`
	CtxCurrentTokens int64             `json:"ctx_current_tokens"`
	FailoverTrace    []FailoverAttempt `json:"failover_trace,omitempty"`
	ErrorMessage     string            `json:"error_message,omitempty"`
	CreatedAt        time.Time         `json:"created_at"`
}

type RequestPayload struct {
	RequestID       string                   `json:"request_id"`
	RequestHeaders  map[string]string        `json:"request_headers"`
	RequestBody     string                   `json:"request_body"`
	ResponseHeaders map[string]string        `json:"response_headers"`
	ResponseBody    string                   `json:"response_body"`
	Timeline        []inspector.TimelineItem `json:"timeline"`
}

type RequestDetail struct {
	RequestRecord
	Payload *RequestPayload `json:"payload,omitempty"`
}

type SessionSummary struct {
	ID                    string    `json:"id"`
	ProfileSlug           string    `json:"profile_slug"`
	ClientType            string    `json:"client_type"`
	Title                 string    `json:"title"`
	Fingerprint           string    `json:"fingerprint"`
	StartedAt             time.Time `json:"started_at"`
	LastActiveAt          time.Time `json:"last_active_at"`
	RequestCount          int       `json:"request_count"`
	TotalInputTokens      int64     `json:"total_input_tokens"`
	TotalOutputTokens     int64     `json:"total_output_tokens"`
	TotalCacheReadTokens  int64     `json:"total_cache_read_tokens"`
	TotalCacheWriteTokens int64     `json:"total_cache_write_tokens"`
	TotalReasoningTokens  int64     `json:"total_reasoning_tokens"`
	TotalCostUSD          float64   `json:"total_cost_usd"`
	TotalCacheSavedUSD    float64   `json:"total_cache_saved_usd"`
	MaxContextTokens      int64     `json:"max_context_tokens"`
}

type SessionDetail struct {
	SessionSummary
	Turns []RequestRecord `json:"turns"`
}

type OverviewStats struct {
	RangeHours        int                 `json:"range_hours"`
	TotalRequests     int64               `json:"total_requests"`
	ErrorRequests     int64               `json:"error_requests"`
	TotalInputTokens  int64               `json:"total_input_tokens"`
	TotalOutputTokens int64               `json:"total_output_tokens"`
	TotalCacheWrite   int64               `json:"total_cache_write_tokens"`
	TotalCacheRead    int64               `json:"total_cache_read_tokens"`
	TotalReasoning    int64               `json:"total_reasoning_tokens"`
	TotalTokens       int64               `json:"total_tokens"`
	CacheHitRate      float64             `json:"cache_hit_rate"`
	TotalCostUSD      float64             `json:"total_cost_usd"`
	TotalCacheSaved   float64             `json:"total_cache_saved_usd"`
	AvgTTFTMs         float64             `json:"avg_ttft_ms"`
	ByProvider        []ProviderBreakdown `json:"by_provider"`
	ByModel           []ModelBreakdown    `json:"by_model"`
	ByProfile         []ProfileBreakdown  `json:"by_profile"`
	TimeSeries        []TimeBucket        `json:"time_series"`
}

type ProviderBreakdown struct {
	ProviderID   string  `json:"provider_id"`
	ProviderName string  `json:"provider_name"`
	Requests     int64   `json:"requests"`
	Errors       int64   `json:"errors"`
	TotalTokens  int64   `json:"total_tokens"`
	CostUSD      float64 `json:"cost_usd"`
	AvgTTFTMs    float64 `json:"avg_ttft_ms"`
}

type ModelBreakdown struct {
	Model        string  `json:"model"`
	Requests     int64   `json:"requests"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	CacheRead    int64   `json:"cache_read_tokens"`
	CacheWrite   int64   `json:"cache_write_tokens"`
	TotalTokens  int64   `json:"total_tokens"`
	CostUSD      float64 `json:"cost_usd"`
}

type ProfileBreakdown struct {
	ProfileSlug string  `json:"profile_slug"`
	Requests    int64   `json:"requests"`
	TotalTokens int64   `json:"total_tokens"`
	CostUSD     float64 `json:"cost_usd"`
}

type TimeBucket struct {
	Bucket      string  `json:"bucket"`
	Requests    int64   `json:"requests"`
	InputTokens int64   `json:"input_tokens"`
	OutputToken int64   `json:"output_tokens"`
	CacheRead   int64   `json:"cache_read_tokens"`
	CostUSD     float64 `json:"cost_usd"`
}

type RequestFilter struct {
	ProfileSlug string
	ProviderID  string
	Model       string
	SessionID   string
	StatusOnly  string // "ok", "error", ""
	Search      string
	Limit       int
	Offset      int
}

func Open(dataDir string) (*Store, error) {
	dbPath := filepath.Join(dataDir, "shande.db")
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)", filepath.ToSlash(dbPath))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite single-writer cleanliness
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS sessions (
	id TEXT PRIMARY KEY,
	profile_slug TEXT NOT NULL,
	client_type TEXT NOT NULL,
	title TEXT NOT NULL,
	fingerprint TEXT NOT NULL,
	started_at DATETIME NOT NULL,
	last_active_at DATETIME NOT NULL,
	request_count INTEGER NOT NULL DEFAULT 0,
	total_input_tokens INTEGER NOT NULL DEFAULT 0,
	total_output_tokens INTEGER NOT NULL DEFAULT 0,
	total_cache_read_tokens INTEGER NOT NULL DEFAULT 0,
	total_cache_write_tokens INTEGER NOT NULL DEFAULT 0,
	total_reasoning_tokens INTEGER NOT NULL DEFAULT 0,
	total_cost_usd REAL NOT NULL DEFAULT 0,
	total_cache_saved_usd REAL NOT NULL DEFAULT 0,
	max_context_tokens INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_sessions_fp ON sessions(profile_slug, fingerprint, last_active_at DESC);
CREATE INDEX IF NOT EXISTS idx_sessions_active ON sessions(last_active_at DESC);

CREATE TABLE IF NOT EXISTS requests (
	id TEXT PRIMARY KEY,
	session_id TEXT NOT NULL,
	profile_slug TEXT NOT NULL,
	client_type TEXT NOT NULL,
	protocol_in TEXT NOT NULL,
	protocol_out TEXT NOT NULL,
	translated INTEGER NOT NULL DEFAULT 0,
	provider_id TEXT NOT NULL,
	provider_name TEXT NOT NULL,
	model_requested TEXT NOT NULL,
	model_actual TEXT NOT NULL,
	endpoint TEXT NOT NULL,
	status_code INTEGER NOT NULL,
	stream INTEGER NOT NULL DEFAULT 0,
	ttft_ms INTEGER NOT NULL DEFAULT 0,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	tps REAL NOT NULL DEFAULT 0,
	input_tokens INTEGER NOT NULL DEFAULT 0,
	output_tokens INTEGER NOT NULL DEFAULT 0,
	cache_write_tokens INTEGER NOT NULL DEFAULT 0,
	cache_read_tokens INTEGER NOT NULL DEFAULT 0,
	reasoning_tokens INTEGER NOT NULL DEFAULT 0,
	total_tokens INTEGER NOT NULL DEFAULT 0,
	cache_hit_rate REAL NOT NULL DEFAULT 0,
	cost_usd REAL NOT NULL DEFAULT 0,
	cache_saved_usd REAL NOT NULL DEFAULT 0,
	ctx_system_tokens INTEGER NOT NULL DEFAULT 0,
	ctx_tools_tokens INTEGER NOT NULL DEFAULT 0,
	ctx_history_tokens INTEGER NOT NULL DEFAULT 0,
	ctx_current_tokens INTEGER NOT NULL DEFAULT 0,
	failover_trace_json TEXT NOT NULL DEFAULT '[]',
	error_message TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_requests_created ON requests(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_requests_session ON requests(session_id, created_at ASC);
CREATE INDEX IF NOT EXISTS idx_requests_profile ON requests(profile_slug, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_requests_provider ON requests(provider_id, created_at DESC);

CREATE TABLE IF NOT EXISTS payloads (
	request_id TEXT PRIMARY KEY,
	request_headers_json TEXT NOT NULL,
	request_body_gz BLOB NOT NULL,
	response_headers_json TEXT NOT NULL,
	response_body_gz BLOB NOT NULL,
	parsed_timeline_gz BLOB NOT NULL,
	size_bytes INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_payloads_created ON payloads(created_at ASC);
`
	_, err := s.db.Exec(schema)
	return err
}

func fmtDBTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func parseDBTime(v any) time.Time {
	switch x := v.(type) {
	case time.Time:
		return x.UTC()
	case string:
		for _, layout := range []string{
			time.RFC3339Nano,
			time.RFC3339,
			"2006-01-02 15:04:05.999999999 -0700 MST",
			"2006-01-02 15:04:05 -0700 MST",
			"2006-01-02 15:04:05",
		} {
			if t, err := time.Parse(layout, x); err == nil {
				return t.UTC()
			}
		}
	case []byte:
		return parseDBTime(string(x))
	}
	return time.Now().UTC()
}

// ResolveOrCreateSession groups consecutive agent loop requests sharing a profile + fingerprint within 45 minutes.
func (s *Store) ResolveOrCreateSession(profileSlug, clientType, fingerprint, title string, now time.Time) (string, error) {
	return s.resolveSession(profileSlug, clientType, fingerprint, title, now, true)
}

// ResolveExactSession groups all turns belonging to the same local JSONL session file without a 45-min split window.
func (s *Store) ResolveExactSession(profileSlug, clientType, fingerprint, title string, now time.Time) (string, error) {
	return s.resolveSession(profileSlug, clientType, fingerprint, title, now, false)
}

func (s *Store) resolveSession(profileSlug, clientType, fingerprint, title string, now time.Time, enforceWindow bool) (string, error) {
	if fingerprint == "" {
		fingerprint = "anon"
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()

	var existingID string
	var err error
	if enforceWindow {
		cutoff := fmtDBTime(now.Add(-45 * time.Minute))
		err = s.db.QueryRow(
			`SELECT id FROM sessions WHERE profile_slug = ? AND fingerprint = ? AND last_active_at >= ? ORDER BY last_active_at DESC LIMIT 1`,
			profileSlug, fingerprint, cutoff,
		).Scan(&existingID)
	} else {
		err = s.db.QueryRow(
			`SELECT id FROM sessions WHERE profile_slug = ? AND fingerprint = ? ORDER BY last_active_at DESC LIMIT 1`,
			profileSlug, fingerprint,
		).Scan(&existingID)
	}
	if err == nil && existingID != "" {
		return existingID, nil
	}
	if err != nil && err != sql.ErrNoRows {
		return "", err
	}

	sid := "sess-" + uuid.NewString()[:10]
	tsStr := fmtDBTime(now)
	_, err = s.db.Exec(
		`INSERT INTO sessions (id, profile_slug, client_type, title, fingerprint, started_at, last_active_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		sid, profileSlug, clientType, title, fingerprint, tsStr, tsStr,
	)
	if err != nil {
		return "", err
	}
	return sid, nil
}

func (s *Store) RequestExists(id string) bool {
	var exists int
	err := s.db.QueryRow(`SELECT 1 FROM requests WHERE id = ? LIMIT 1`, id).Scan(&exists)
	return err == nil && exists == 1
}

// HasRequestsWithPrefixForFingerprint checks whether any requests matching an ID prefix (e.g. "codex-")
// already exist for a given session fingerprint, preventing double-counting between JSONL and SQLite sources.
func (s *Store) HasRequestsWithPrefixForFingerprint(profileSlug, fingerprint, idPrefix string) bool {
	var exists int
	err := s.db.QueryRow(
		`SELECT 1 FROM requests r JOIN sessions s ON r.session_id = s.id
		 WHERE s.profile_slug = ? AND s.fingerprint = ? AND r.id LIKE ? LIMIT 1`,
		profileSlug, fingerprint, idPrefix+"%",
	).Scan(&exists)
	return err == nil && exists == 1
}

// DeleteRequest removes a single request & payload and recalculates its session aggregates.
func (s *Store) DeleteRequest(id string) error {
	var sid string
	if err := s.db.QueryRow(`SELECT session_id FROM requests WHERE id = ?`, id).Scan(&sid); err != nil {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, _ = tx.Exec(`DELETE FROM payloads WHERE request_id = ?`, id)
	_, _ = tx.Exec(`DELETE FROM requests WHERE id = ?`, id)
	if sid != "" {
		_, _ = tx.Exec(`
			UPDATE sessions SET
				request_count = COALESCE((SELECT COUNT(*) FROM requests WHERE session_id = ?), 0),
				total_input_tokens = COALESCE((SELECT SUM(input_tokens) FROM requests WHERE session_id = ?), 0),
				total_output_tokens = COALESCE((SELECT SUM(output_tokens) FROM requests WHERE session_id = ?), 0),
				total_cache_read_tokens = COALESCE((SELECT SUM(cache_read_tokens) FROM requests WHERE session_id = ?), 0),
				total_cache_write_tokens = COALESCE((SELECT SUM(cache_write_tokens) FROM requests WHERE session_id = ?), 0),
				total_reasoning_tokens = COALESCE((SELECT SUM(reasoning_tokens) FROM requests WHERE session_id = ?), 0),
				total_cost_usd = COALESCE((SELECT SUM(cost_usd) FROM requests WHERE session_id = ?), 0),
				total_cache_saved_usd = COALESCE((SELECT SUM(cache_saved_usd) FROM requests WHERE session_id = ?), 0)
			WHERE id = ?`,
			sid, sid, sid, sid, sid, sid, sid, sid, sid,
		)
	}
	return tx.Commit()
}

// RecordRequestIfNotExists inserts a request idempotently (returns true if newly inserted).
func (s *Store) RecordRequestIfNotExists(rec RequestRecord, payload *RequestPayload) (bool, error) {
	if s.RequestExists(rec.ID) {
		return false, nil
	}
	if err := s.RecordRequest(rec, payload); err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (s *Store) RecordRequest(rec RequestRecord, payload *RequestPayload) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	traceJSON := "[]"
	if len(rec.FailoverTrace) > 0 {
		if b, mErr := json.Marshal(rec.FailoverTrace); mErr == nil {
			traceJSON = string(b)
		}
	}

	tsStr := fmtDBTime(rec.CreatedAt)
	_, err = tx.Exec(`
		INSERT INTO requests (
			id, session_id, profile_slug, client_type, protocol_in, protocol_out, translated,
			provider_id, provider_name, model_requested, model_actual, endpoint, status_code, stream,
			ttft_ms, duration_ms, tps,
			input_tokens, output_tokens, cache_write_tokens, cache_read_tokens, reasoning_tokens, total_tokens,
			cache_hit_rate, cost_usd, cache_saved_usd,
			ctx_system_tokens, ctx_tools_tokens, ctx_history_tokens, ctx_current_tokens,
			failover_trace_json, error_message, created_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		rec.ID, rec.SessionID, rec.ProfileSlug, rec.ClientType, rec.ProtocolIn, rec.ProtocolOut, boolToInt(rec.Translated),
		rec.ProviderID, rec.ProviderName, rec.ModelRequested, rec.ModelActual, rec.Endpoint, rec.StatusCode, boolToInt(rec.Stream),
		rec.TTFTMs, rec.DurationMs, rec.TPS,
		rec.InputTokens, rec.OutputTokens, rec.CacheWriteTokens, rec.CacheReadTokens, rec.ReasoningTokens, rec.TotalTokens,
		rec.CacheHitRate, rec.CostUSD, rec.CacheSavedUSD,
		rec.CtxSystemTokens, rec.CtxToolsTokens, rec.CtxHistoryTokens, rec.CtxCurrentTokens,
		traceJSON, rec.ErrorMessage, tsStr,
	)
	if err != nil {
		return err
	}

	effCtx := rec.InputTokens + rec.CacheWriteTokens + rec.CacheReadTokens
	_, err = tx.Exec(`
		UPDATE sessions SET
			started_at = MIN(started_at, ?),
			last_active_at = MAX(last_active_at, ?),
			request_count = request_count + 1,
			total_input_tokens = total_input_tokens + ?,
			total_output_tokens = total_output_tokens + ?,
			total_cache_read_tokens = total_cache_read_tokens + ?,
			total_cache_write_tokens = total_cache_write_tokens + ?,
			total_reasoning_tokens = total_reasoning_tokens + ?,
			total_cost_usd = total_cost_usd + ?,
			total_cache_saved_usd = total_cache_saved_usd + ?,
			max_context_tokens = MAX(max_context_tokens, ?)
		WHERE id = ?`,
		tsStr, tsStr,
		rec.InputTokens, rec.OutputTokens, rec.CacheReadTokens, rec.CacheWriteTokens, rec.ReasoningTokens,
		rec.CostUSD, rec.CacheSavedUSD, effCtx, rec.SessionID,
	)
	if err != nil {
		return err
	}

	if payload != nil {
		reqH, _ := json.Marshal(payload.RequestHeaders)
		respH, _ := json.Marshal(payload.ResponseHeaders)
		tlJSON, _ := json.Marshal(payload.Timeline)
		reqGz := gzipBytes([]byte(payload.RequestBody))
		respGz := gzipBytes([]byte(payload.ResponseBody))
		tlGz := gzipBytes(tlJSON)
		sizeBytes := len(reqGz) + len(respGz) + len(tlGz) + len(reqH) + len(respH)
		_, err = tx.Exec(`
			INSERT INTO payloads (request_id, request_headers_json, request_body_gz, response_headers_json, response_body_gz, parsed_timeline_gz, size_bytes, created_at)
			VALUES (?,?,?,?,?,?,?,?)`,
			rec.ID, string(reqH), reqGz, string(respH), respGz, tlGz, sizeBytes, tsStr,
		)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Store) ListRequests(f RequestFilter) ([]RequestRecord, int64, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	var conds []string
	var args []any
	if f.ProfileSlug != "" {
		conds = append(conds, "profile_slug = ?")
		args = append(args, f.ProfileSlug)
	}
	if f.ProviderID != "" {
		conds = append(conds, "provider_id = ?")
		args = append(args, f.ProviderID)
	}
	if f.Model != "" {
		conds = append(conds, "(model_requested LIKE ? OR model_actual LIKE ?)")
		args = append(args, "%"+f.Model+"%", "%"+f.Model+"%")
	}
	if f.SessionID != "" {
		conds = append(conds, "session_id = ?")
		args = append(args, f.SessionID)
	}
	if f.StatusOnly == "error" {
		conds = append(conds, "(status_code >= 400 OR status_code = 0)")
	} else if f.StatusOnly == "ok" {
		conds = append(conds, "(status_code >= 200 AND status_code < 400)")
	}
	if f.Search != "" {
		conds = append(conds, "(model_requested LIKE ? OR model_actual LIKE ? OR provider_name LIKE ? OR error_message LIKE ?)")
		q := "%" + f.Search + "%"
		args = append(args, q, q, q, q)
	}

	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int64
	if err := s.db.QueryRow("SELECT COUNT(*) FROM requests "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	query := `SELECT
		id, session_id, profile_slug, client_type, protocol_in, protocol_out, translated,
		provider_id, provider_name, model_requested, model_actual, endpoint, status_code, stream,
		ttft_ms, duration_ms, tps,
		input_tokens, output_tokens, cache_write_tokens, cache_read_tokens, reasoning_tokens, total_tokens,
		cache_hit_rate, cost_usd, cache_saved_usd,
		ctx_system_tokens, ctx_tools_tokens, ctx_history_tokens, ctx_current_tokens,
		failover_trace_json, error_message, created_at
	FROM requests ` + where + ` ORDER BY created_at DESC LIMIT ? OFFSET ?`
	rows, err := s.db.Query(query, append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]RequestRecord, 0, f.Limit)
	for rows.Next() {
		rec, err := scanRequestRow(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, rec)
	}
	return out, total, nil
}

func (s *Store) GetRequestDetail(id string) (*RequestDetail, error) {
	row := s.db.QueryRow(`SELECT
		id, session_id, profile_slug, client_type, protocol_in, protocol_out, translated,
		provider_id, provider_name, model_requested, model_actual, endpoint, status_code, stream,
		ttft_ms, duration_ms, tps,
		input_tokens, output_tokens, cache_write_tokens, cache_read_tokens, reasoning_tokens, total_tokens,
		cache_hit_rate, cost_usd, cache_saved_usd,
		ctx_system_tokens, ctx_tools_tokens, ctx_history_tokens, ctx_current_tokens,
		failover_trace_json, error_message, created_at
	FROM requests WHERE id = ?`, id)
	rec, err := scanRequestRow(row)
	if err != nil {
		return nil, err
	}
	detail := &RequestDetail{RequestRecord: rec}

	var reqHStr, respHStr string
	var reqGz, respGz, tlGz []byte
	err = s.db.QueryRow(`SELECT request_headers_json, request_body_gz, response_headers_json, response_body_gz, parsed_timeline_gz FROM payloads WHERE request_id = ?`, id).
		Scan(&reqHStr, &reqGz, &respHStr, &respGz, &tlGz)
	if err == nil {
		p := &RequestPayload{
			RequestID:       id,
			RequestHeaders:  map[string]string{},
			ResponseHeaders: map[string]string{},
			RequestBody:     string(gunzipBytes(reqGz)),
			ResponseBody:    string(gunzipBytes(respGz)),
		}
		_ = json.Unmarshal([]byte(reqHStr), &p.RequestHeaders)
		_ = json.Unmarshal([]byte(respHStr), &p.ResponseHeaders)
		_ = json.Unmarshal(gunzipBytes(tlGz), &p.Timeline)
		detail.Payload = p
	}
	return detail, nil
}

func (s *Store) ListSessions(profileSlug string, limit, offset int) ([]SessionSummary, int64, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	where := ""
	var args []any
	if profileSlug != "" {
		where = "WHERE profile_slug = ?"
		args = append(args, profileSlug)
	}
	var total int64
	if err := s.db.QueryRow("SELECT COUNT(*) FROM sessions "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`SELECT
		id, profile_slug, client_type, title, fingerprint, started_at, last_active_at,
		request_count, total_input_tokens, total_output_tokens, total_cache_read_tokens,
		total_cache_write_tokens, total_reasoning_tokens, total_cost_usd, total_cache_saved_usd, max_context_tokens
	FROM sessions `+where+` ORDER BY last_active_at DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]SessionSummary, 0, limit)
	for rows.Next() {
		var sm SessionSummary
		var startedRaw, activeRaw any
		if err := rows.Scan(
			&sm.ID, &sm.ProfileSlug, &sm.ClientType, &sm.Title, &sm.Fingerprint, &startedRaw, &activeRaw,
			&sm.RequestCount, &sm.TotalInputTokens, &sm.TotalOutputTokens, &sm.TotalCacheReadTokens,
			&sm.TotalCacheWriteTokens, &sm.TotalReasoningTokens, &sm.TotalCostUSD, &sm.TotalCacheSavedUSD, &sm.MaxContextTokens,
		); err != nil {
			return nil, 0, err
		}
		sm.StartedAt = parseDBTime(startedRaw)
		sm.LastActiveAt = parseDBTime(activeRaw)
		out = append(out, sm)
	}
	return out, total, nil
}

func (s *Store) GetSessionDetail(id string) (*SessionDetail, error) {
	var sm SessionSummary
	var startedRaw, activeRaw any
	err := s.db.QueryRow(`SELECT
		id, profile_slug, client_type, title, fingerprint, started_at, last_active_at,
		request_count, total_input_tokens, total_output_tokens, total_cache_read_tokens,
		total_cache_write_tokens, total_reasoning_tokens, total_cost_usd, total_cache_saved_usd, max_context_tokens
	FROM sessions WHERE id = ?`, id).Scan(
		&sm.ID, &sm.ProfileSlug, &sm.ClientType, &sm.Title, &sm.Fingerprint, &startedRaw, &activeRaw,
		&sm.RequestCount, &sm.TotalInputTokens, &sm.TotalOutputTokens, &sm.TotalCacheReadTokens,
		&sm.TotalCacheWriteTokens, &sm.TotalReasoningTokens, &sm.TotalCostUSD, &sm.TotalCacheSavedUSD, &sm.MaxContextTokens,
	)
	if err != nil {
		return nil, err
	}
	sm.StartedAt = parseDBTime(startedRaw)
	sm.LastActiveAt = parseDBTime(activeRaw)
	rows, err := s.db.Query(`SELECT
		id, session_id, profile_slug, client_type, protocol_in, protocol_out, translated,
		provider_id, provider_name, model_requested, model_actual, endpoint, status_code, stream,
		ttft_ms, duration_ms, tps,
		input_tokens, output_tokens, cache_write_tokens, cache_read_tokens, reasoning_tokens, total_tokens,
		cache_hit_rate, cost_usd, cache_saved_usd,
		ctx_system_tokens, ctx_tools_tokens, ctx_history_tokens, ctx_current_tokens,
		failover_trace_json, error_message, created_at
	FROM requests WHERE session_id = ? ORDER BY created_at ASC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var turns []RequestRecord
	for rows.Next() {
		rec, err := scanRequestRow(rows)
		if err != nil {
			return nil, err
		}
		turns = append(turns, rec)
	}
	return &SessionDetail{SessionSummary: sm, Turns: turns}, nil
}

// GetOverviewStats aggregates usage. rangeHours == 0 means All Time.
func (s *Store) GetOverviewStats(rangeHours int, profileSlug string) (*OverviewStats, error) {
	var conds []string
	var args []any
	if rangeHours > 0 {
		since := fmtDBTime(time.Now().UTC().Add(-time.Duration(rangeHours) * time.Hour))
		conds = append(conds, "created_at >= ?")
		args = append(args, since)
	}
	if profileSlug != "" {
		conds = append(conds, "profile_slug = ?")
		args = append(args, profileSlug)
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	st := &OverviewStats{
		RangeHours: rangeHours,
		ByProvider: []ProviderBreakdown{},
		ByModel:    []ModelBreakdown{},
		ByProfile:  []ProfileBreakdown{},
		TimeSeries: []TimeBucket{},
	}

	err := s.db.QueryRow(`SELECT
		COUNT(*),
		COALESCE(SUM(CASE WHEN status_code >= 400 OR status_code = 0 THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(input_tokens), 0),
		COALESCE(SUM(output_tokens), 0),
		COALESCE(SUM(cache_write_tokens), 0),
		COALESCE(SUM(cache_read_tokens), 0),
		COALESCE(SUM(reasoning_tokens), 0),
		COALESCE(SUM(total_tokens), 0),
		COALESCE(SUM(cost_usd), 0),
		COALESCE(SUM(cache_saved_usd), 0),
		COALESCE(AVG(CASE WHEN ttft_ms > 0 THEN ttft_ms END), 0)
	FROM requests `+where, args...).Scan(
		&st.TotalRequests, &st.ErrorRequests,
		&st.TotalInputTokens, &st.TotalOutputTokens, &st.TotalCacheWrite, &st.TotalCacheRead,
		&st.TotalReasoning, &st.TotalTokens, &st.TotalCostUSD, &st.TotalCacheSaved, &st.AvgTTFTMs,
	)
	if err != nil {
		return nil, err
	}
	effIn := st.TotalInputTokens + st.TotalCacheWrite + st.TotalCacheRead
	if effIn > 0 {
		st.CacheHitRate = float64(st.TotalCacheRead) / float64(effIn)
	}

	// By provider
	if rows, err := s.db.Query(`SELECT
		provider_id, provider_name, COUNT(*),
		SUM(CASE WHEN status_code >= 400 OR status_code = 0 THEN 1 ELSE 0 END),
		SUM(total_tokens), SUM(cost_usd), COALESCE(AVG(CASE WHEN ttft_ms > 0 THEN ttft_ms END), 0)
	FROM requests `+where+` GROUP BY provider_id, provider_name ORDER BY SUM(cost_usd) DESC`, args...); err == nil {
		defer rows.Close()
		for rows.Next() {
			var pb ProviderBreakdown
			if rows.Scan(&pb.ProviderID, &pb.ProviderName, &pb.Requests, &pb.Errors, &pb.TotalTokens, &pb.CostUSD, &pb.AvgTTFTMs) == nil {
				st.ByProvider = append(st.ByProvider, pb)
			}
		}
	}

	// By model (includes cache_read + cache_write + total_tokens accurately)
	if rows, err := s.db.Query(`SELECT
		model_actual, COUNT(*), SUM(input_tokens), SUM(output_tokens), SUM(cache_read_tokens), SUM(cache_write_tokens), SUM(total_tokens), SUM(cost_usd)
	FROM requests `+where+` GROUP BY model_actual ORDER BY SUM(cost_usd) DESC LIMIT 20`, args...); err == nil {
		defer rows.Close()
		for rows.Next() {
			var mb ModelBreakdown
			if rows.Scan(&mb.Model, &mb.Requests, &mb.InputTokens, &mb.OutputTokens, &mb.CacheRead, &mb.CacheWrite, &mb.TotalTokens, &mb.CostUSD) == nil {
				st.ByModel = append(st.ByModel, mb)
			}
		}
	}

	// By profile
	if rows, err := s.db.Query(`SELECT
		profile_slug, COUNT(*), SUM(total_tokens), SUM(cost_usd)
	FROM requests `+where+` GROUP BY profile_slug ORDER BY SUM(cost_usd) DESC`, args...); err == nil {
		defer rows.Close()
		for rows.Next() {
			var pb ProfileBreakdown
			if rows.Scan(&pb.ProfileSlug, &pb.Requests, &pb.TotalTokens, &pb.CostUSD) == nil {
				st.ByProfile = append(st.ByProfile, pb)
			}
		}
	}

	// Time series (hourly for <= 48h, daily for > 48h or All Time)
	fmtStr := "%Y-%m-%d %H:00"
	if rangeHours == 0 || rangeHours > 48 {
		fmtStr = "%Y-%m-%d"
	}
	if rows, err := s.db.Query(`SELECT
		COALESCE(strftime('`+fmtStr+`', created_at), substr(created_at, 1, 10)) AS bucket,
		COUNT(*), SUM(input_tokens), SUM(output_tokens), SUM(cache_read_tokens), SUM(cost_usd)
	FROM requests `+where+` GROUP BY bucket ORDER BY bucket ASC`, args...); err == nil {
		defer rows.Close()
		for rows.Next() {
			var tb TimeBucket
			if rows.Scan(&tb.Bucket, &tb.Requests, &tb.InputTokens, &tb.OutputToken, &tb.CacheRead, &tb.CostUSD) == nil {
				st.TimeSeries = append(st.TimeSeries, tb)
			}
		}
	}

	return st, nil
}

func (s *Store) GetTodaySpendByProvider(providerID string) float64 {
	startOfDay := fmtDBTime(time.Now().UTC().Truncate(24 * time.Hour))
	var sum float64
	_ = s.db.QueryRow(`SELECT COALESCE(SUM(cost_usd), 0) FROM requests WHERE provider_id = ? AND created_at >= ?`, providerID, startOfDay).Scan(&sum)
	return sum
}

func (s *Store) PruneOldPayloads(retentionDays, maxMB int) (int64, error) {
	var deleted int64
	if retentionDays > 0 {
		cutoff := fmtDBTime(time.Now().UTC().AddDate(0, 0, -retentionDays))
		res, err := s.db.Exec(`DELETE FROM payloads WHERE created_at < ?`, cutoff)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		deleted += n
	}
	if maxMB > 0 {
		limitBytes := int64(maxMB) * 1024 * 1024
		for i := 0; i < 6; i++ {
			var totalBytes int64
			if err := s.db.QueryRow(`SELECT COALESCE(SUM(size_bytes), 0) FROM payloads`).Scan(&totalBytes); err != nil || totalBytes <= limitBytes {
				break
			}
			res, err := s.db.Exec(`DELETE FROM payloads WHERE request_id IN (SELECT request_id FROM payloads ORDER BY created_at ASC LIMIT (SELECT MAX(1, COUNT(*)/5) FROM payloads))`)
			if err != nil {
				break
			}
			n, _ := res.RowsAffected()
			deleted += n
			if n == 0 {
				break
			}
		}
	}
	if deleted > 0 {
		_, _ = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
		_, _ = s.db.Exec(`VACUUM;`)
	}
	return deleted, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanRequestRow(row scanner) (RequestRecord, error) {
	var r RequestRecord
	var translated, stream int
	var traceJSON string
	var createdRaw any
	err := row.Scan(
		&r.ID, &r.SessionID, &r.ProfileSlug, &r.ClientType, &r.ProtocolIn, &r.ProtocolOut, &translated,
		&r.ProviderID, &r.ProviderName, &r.ModelRequested, &r.ModelActual, &r.Endpoint, &r.StatusCode, &stream,
		&r.TTFTMs, &r.DurationMs, &r.TPS,
		&r.InputTokens, &r.OutputTokens, &r.CacheWriteTokens, &r.CacheReadTokens, &r.ReasoningTokens, &r.TotalTokens,
		&r.CacheHitRate, &r.CostUSD, &r.CacheSavedUSD,
		&r.CtxSystemTokens, &r.CtxToolsTokens, &r.CtxHistoryTokens, &r.CtxCurrentTokens,
		&traceJSON, &r.ErrorMessage, &createdRaw,
	)
	if err != nil {
		return r, err
	}
	r.CreatedAt = parseDBTime(createdRaw)
	r.Translated = translated != 0
	r.Stream = stream != 0
	if traceJSON != "" && traceJSON != "[]" {
		_ = json.Unmarshal([]byte(traceJSON), &r.FailoverTrace)
	}
	return r, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func gzipBytes(in []byte) []byte {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write(in)
	_ = zw.Close()
	return buf.Bytes()
}

func gunzipBytes(in []byte) []byte {
	if len(in) == 0 {
		return nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(in))
	if err != nil {
		return in
	}
	defer zr.Close()
	out, err := io.ReadAll(zr)
	if err != nil {
		return in
	}
	return out
}
