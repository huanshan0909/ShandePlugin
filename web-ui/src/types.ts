export type Protocol = 'anthropic' | 'openai';
export type AuthStyle = 'x-api-key' | 'bearer' | 'custom';
export type RouteStrategy = 'priority' | 'weighted_round_robin';

export interface ModelPrice {
  input_per_million: number;
  output_per_million: number;
  cache_write_per_million: number;
  cache_read_per_million: number;
}

export interface Provider {
  id: string;
  name: string;
  protocol: Protocol;
  base_url: string;
  api_key: string;
  auth_style: AuthStyle;
  custom_auth_header?: string;
  extra_headers?: Record<string, string>;
  enabled: boolean;
  priority: number;
  weight: number;
  price_multiplier: number;
  currency: string;
  daily_budget_usd: number;
  timeout_sec: number;
  models?: string[];
  model_pricing?: Record<string, ModelPrice>;
  notes?: string;
}

export interface ModelMapping {
  pattern: string;
  target_model: string;
  target_provider_id?: string;
}

export interface RoutePolicy {
  strategy: RouteStrategy;
  provider_ids: string[];
  enable_failover: boolean;
  cooldown_sec: number;
  allow_cross_protocol: boolean;
  model_mappings?: ModelMapping[];
}

export interface Profile {
  id: string;
  slug: string;
  name: string;
  description?: string;
  workspace_paths?: string[];
  anthropic_route: RoutePolicy;
  openai_route: RoutePolicy;
  daily_budget_usd: number;
}

export interface AppConfig {
  version: number;
  host: string;
  port: number;
  language: 'zh' | 'en';
  privacy_mask: boolean;
  retention_days: number;
  max_payload_mb: number;
  active_profile: string;
  providers: Provider[];
  profiles: Profile[];
}

export interface FailoverAttempt {
  provider_id: string;
  provider_name: string;
  status_code: number;
  error?: string;
  duration_ms: number;
}

export interface RequestRecord {
  id: string;
  session_id: string;
  profile_slug: string;
  client_type: string;
  protocol_in: string;
  protocol_out: string;
  translated: boolean;
  provider_id: string;
  provider_name: string;
  model_requested: string;
  model_actual: string;
  endpoint: string;
  status_code: number;
  stream: boolean;
  ttft_ms: number;
  duration_ms: number;
  tps: number;
  input_tokens: number;
  output_tokens: number;
  cache_write_tokens: number;
  cache_read_tokens: number;
  reasoning_tokens: number;
  total_tokens: number;
  cache_hit_rate: number;
  cost_usd: number;
  cache_saved_usd: number;
  ctx_system_tokens: number;
  ctx_tools_tokens: number;
  ctx_history_tokens: number;
  ctx_current_tokens: number;
  failover_trace?: FailoverAttempt[];
  error_message?: string;
  created_at: string;
}

export interface TimelineItem {
  role: string;
  name?: string;
  call_id?: string;
  content: string;
  est_tokens: number;
  source: 'request' | 'response';
}

export interface RequestPayload {
  request_id: string;
  request_headers: Record<string, string>;
  request_body: string;
  response_headers: Record<string, string>;
  response_body: string;
  timeline: TimelineItem[];
}

export interface RequestDetail extends RequestRecord {
  payload?: RequestPayload;
}

export interface SessionSummary {
  id: string;
  profile_slug: string;
  client_type: string;
  title: string;
  fingerprint: string;
  started_at: string;
  last_active_at: string;
  request_count: number;
  total_input_tokens: number;
  total_output_tokens: number;
  total_cache_read_tokens: number;
  total_cache_write_tokens: number;
  total_reasoning_tokens: number;
  total_cost_usd: number;
  total_cache_saved_usd: number;
  max_context_tokens: number;
}

export interface SessionDetail extends SessionSummary {
  turns: RequestRecord[];
}

export interface OverviewStats {
  range_hours: number;
  total_requests: number;
  error_requests: number;
  total_input_tokens: number;
  total_output_tokens: number;
  total_cache_write_tokens: number;
  total_cache_read_tokens: number;
  total_reasoning_tokens: number;
  total_tokens: number;
  cache_hit_rate: number;
  total_cost_usd: number;
  total_cache_saved_usd: number;
  avg_ttft_ms: number;
  by_provider: Array<{
    provider_id: string;
    provider_name: string;
    requests: number;
    errors: number;
    total_tokens: number;
    cost_usd: number;
    avg_ttft_ms: number;
  }>;
  by_model: Array<{
    model: string;
    requests: number;
    input_tokens: number;
    output_tokens: number;
    cache_read_tokens: number;
    cache_write_tokens?: number;
    total_tokens?: number;
    cost_usd: number;
  }>;
  by_profile: Array<{
    profile_slug: string;
    requests: number;
    total_tokens: number;
    cost_usd: number;
  }>;
  time_series: Array<{
    bucket: string;
    requests: number;
    input_tokens: number;
    output_tokens: number;
    cache_read_tokens: number;
    cost_usd: number;
  }>;
}

export interface DiscoveredClient {
  client: 'claude-code' | 'codex';
  config_path: string;
  exists: boolean;
  base_url?: string;
  api_key_masked?: string;
  has_key: boolean;
  is_proxied: boolean;
}

export interface BackupInfo {
  id: string;
  client: string;
  target_path: string;
  backup_path: string;
  created_at: string;
}
