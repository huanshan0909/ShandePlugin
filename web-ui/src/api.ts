import type {
  AppConfig,
  BackupInfo,
  DiscoveredClient,
  OverviewStats,
  Profile,
  Provider,
  RequestDetail,
  RequestRecord,
  SessionDetail,
  SessionSummary,
} from './types';

function getApiBase(): string {
  const params = new URLSearchParams(window.location.search);
  const override = params.get('apiBase');
  if (override) return override.replace(/\/$/, '');
  return '';
}

async function req<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(getApiBase() + path, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  });
  const text = await res.text();
  if (!res.ok) {
    let msg = text;
    try {
      const parsed = JSON.parse(text);
      if (parsed.error) msg = parsed.error;
    } catch {
      // ignore
    }
    throw new Error(msg || `HTTP ${res.status}`);
  }
  return text ? (JSON.parse(text) as T) : ({} as T);
}

export const api = {
  getBaseUrl: () => getApiBase() || window.location.origin,
  getStatus: () => req<{ version: string; active_profile: string; provider_count: number }>('/api/v1/status'),
  getConfig: () => req<AppConfig>('/api/v1/config'),
  updateConfig: (patch: Partial<AppConfig>) =>
    req<AppConfig>('/api/v1/config', { method: 'PATCH', body: JSON.stringify(patch) }),

  listProviders: () => req<{ providers: Provider[]; cooldowns: Record<string, string> }>('/api/v1/providers'),
  createProvider: (p: Partial<Provider>) =>
    req<Provider>('/api/v1/providers', { method: 'POST', body: JSON.stringify(p) }),
  updateProvider: (id: string, p: Partial<Provider>) =>
    req<Provider>(`/api/v1/providers/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(p) }),
  deleteProvider: (id: string) =>
    req<{ deleted: string }>(`/api/v1/providers/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  testProvider: (id: string) =>
    req<{ ok: boolean; status_code?: number; latency_ms: number; error?: string; probe_url?: string }>(
      `/api/v1/providers/${encodeURIComponent(id)}/test`,
      { method: 'POST' }
    ),

  listProfiles: () => req<{ profiles: Profile[]; active_profile: string }>('/api/v1/profiles'),
  saveProfile: (prof: Partial<Profile>) =>
    req<Profile>('/api/v1/profiles', { method: 'POST', body: JSON.stringify(prof) }),
  promoteProvider: (slug: string, protocol: 'anthropic' | 'openai', provider_id: string, sync_direct = true) =>
    req<{ profile: Profile; direct_synced?: boolean; client?: string }>(`/api/v1/profiles/${encodeURIComponent(slug)}/promote`, {
      method: 'POST',
      body: JSON.stringify({ protocol, provider_id, sync_direct }),
    }),
  deleteProfile: (slug: string) =>
    req<{ deleted: string }>(`/api/v1/profiles/${encodeURIComponent(slug)}`, { method: 'DELETE' }),

  getOverview: (hours = 24, profile = '') => {
    const q = new URLSearchParams({ hours: String(hours) });
    if (profile) q.set('profile', profile);
    return req<OverviewStats>(`/api/v1/stats/overview?${q.toString()}`);
  },

  listRequests: (params: Record<string, string | number | undefined>) => {
    const q = new URLSearchParams();
    Object.entries(params).forEach(([k, v]) => {
      if (v !== undefined && v !== '') q.set(k, String(v));
    });
    return req<{ items: RequestRecord[]; total: number }>(`/api/v1/requests?${q.toString()}`);
  },
  getRequestDetail: (id: string) => req<RequestDetail>(`/api/v1/requests/${encodeURIComponent(id)}`),

  listSessions: (profile = '', limit = 30) => {
    const q = new URLSearchParams({ limit: String(limit) });
    if (profile) q.set('profile', profile);
    return req<{ items: SessionSummary[]; total: number }>(`/api/v1/sessions?${q.toString()}`);
  },
  getSessionDetail: (id: string) => req<SessionDetail>(`/api/v1/sessions/${encodeURIComponent(id)}`),

  detectClients: () => req<{ clients: DiscoveredClient[] }>('/api/v1/sync/detect'),
  importClients: () => req<{ imported: Provider[] }>('/api/v1/sync/import', { method: 'POST' }),
  applySync: (client: 'claude-code' | 'codex', profile: string) =>
    req<{ ok: boolean; backup: BackupInfo }>('/api/v1/sync/apply', {
      method: 'POST',
      body: JSON.stringify({ client, profile }),
    }),
  applyDirectSync: (client: 'claude-code' | 'codex', provider_id: string) =>
    req<{ ok: boolean; backup: BackupInfo }>('/api/v1/sync/apply-direct', {
      method: 'POST',
      body: JSON.stringify({ client, provider_id }),
    }),
  syncLocalWatch: () => req<{ ok: boolean; ingested: number }>('/api/v1/localwatch/sync', { method: 'POST' }),
  listBackups: () => req<{ backups: BackupInfo[] }>('/api/v1/sync/backups'),
  rollbackBackup: (backup_id: string) =>
    req<{ ok: boolean }>('/api/v1/sync/rollback', { method: 'POST', body: JSON.stringify({ backup_id }) }),
  getEnvSnippet: (profile: string) =>
    req<{ env: Record<string, string> }>(`/api/v1/sync/env?profile=${encodeURIComponent(profile)}`),
};

export function connectLiveEvents(onEvent: (ev: { type: string; payload: unknown }) => void): () => void {
  let closed = false;
  let ws: WebSocket | null = null;
  let timer: number | undefined;

  const connect = () => {
    if (closed) return;
    const base = getApiBase() || window.location.origin;
    const wsUrl = base.replace(/^http/, 'ws') + '/api/v1/ws';
    ws = new WebSocket(wsUrl);
    ws.onmessage = (m) => {
      try {
        onEvent(JSON.parse(m.data));
      } catch {
        // ignore
      }
    };
    ws.onclose = () => {
      if (!closed) timer = window.setTimeout(connect, 2500);
    };
    ws.onerror = () => ws?.close();
  };
  connect();

  return () => {
    closed = true;
    if (timer) window.clearTimeout(timer);
    ws?.close();
  };
}

export function fmtTokens(n: number): string {
  if (!n) return '0';
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return String(Math.round(n));
}

export function fmtCost(usd: number): string {
  if (!usd) return '$0.00';
  if (usd < 0.01) return `$${usd.toFixed(4)}`;
  return `$${usd.toFixed(3)}`;
}

export function fmtPct(rate: number): string {
  return `${(rate * 100).toFixed(1)}%`;
}

export function fmtTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

export function fmtDateTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString([], { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' });
}
