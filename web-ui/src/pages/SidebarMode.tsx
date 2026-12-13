import React, { useEffect, useState } from 'react';
import {
  Activity,
  Check,
  Copy,
  ExternalLink,
  Gauge,
  Plus,
  Power,
  RefreshCw,
  Star,
} from 'lucide-react';
import { api, fmtCost, fmtPct, fmtTime, fmtTokens } from '../api';
import { Lang, t } from '../i18n';
import type { AppConfig, OverviewStats, Protocol, Provider, RequestRecord } from '../types';
import { copyToClipboard } from '../utils/clipboard';

interface Props {
  lang: Lang;
  config: AppConfig;
  initialProfile?: string;
  refreshTick: number;
  refreshing: boolean;
  onRefresh: () => void;
  onConfigChanged: () => void;
  onOpenExternal: (pathWithQuery?: string) => void;
}

export const SidebarMode: React.FC<Props> = ({
  lang,
  config,
  initialProfile,
  refreshTick,
  refreshing,
  onRefresh,
  onConfigChanged,
  onOpenExternal,
}) => {
  const [profileSlug, setProfileSlug] = useState(initialProfile || config.active_profile || 'default');
  const [rangeHours, setRangeHours] = useState<number>(168); // 7D default; auto-expands to All if 7D has 0 while history exists
  const [autoExpanded, setAutoExpanded] = useState(false);
  const [proto, setProto] = useState<Protocol>('anthropic');
  const [stats, setStats] = useState<OverviewStats | null>(null);
  const [recent, setRecent] = useState<RequestRecord[]>([]);
  const [testing, setTesting] = useState<Record<string, { loading?: boolean; ok?: boolean; ms?: number }>>({});
  const [copiedEnv, setCopiedEnv] = useState(false);
  const [toast, setToast] = useState<{ msg: string; isError?: boolean } | null>(null);

  useEffect(() => {
    if (initialProfile) setProfileSlug(initialProfile);
  }, [initialProfile]);

  useEffect(() => {
    if (!initialProfile && config.active_profile) {
      setProfileSlug(config.active_profile);
    }
  }, [config.active_profile, initialProfile]);

  useEffect(() => {
    let active = true;
    // Query across all profiles so switching workspace profile never hides local Codex/Claude sessions
    Promise.all([
      api.getOverview(rangeHours, ''),
      api.listRequests({ limit: 8 }),
    ])
      .then(([ov, reqs]) => {
        if (!active) return;
        const list = reqs.items ?? [];
        setRecent(list);
        if (!autoExpanded && rangeHours === 168 && (ov.total_requests ?? 0) === 0 && list.length > 0) {
          setAutoExpanded(true);
          setRangeHours(0);
          return;
        }
        setStats(ov);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, [rangeHours, refreshTick, autoExpanded]);

  const showToast = (msg: string, isError = false) => {
    setToast({ msg, isError });
    setTimeout(() => setToast(null), 2800);
  };

  const currentProfile = config.profiles.find((p) => p.slug === profileSlug) ?? config.profiles[0];
  const routePolicy = proto === 'openai' ? currentProfile?.openai_route : currentProfile?.anthropic_route;
  const orderedIds = routePolicy?.provider_ids ?? [];
  const primaryId = orderedIds[0] || '';

  const matchingProviders = config.providers
    .filter((p) => p.protocol === proto)
    .sort((a, b) => {
      const ia = orderedIds.indexOf(a.id);
      const ib = orderedIds.indexOf(b.id);
      if (ia >= 0 && ib >= 0) return ia - ib;
      if (ia >= 0) return -1;
      if (ib >= 0) return 1;
      return a.priority - b.priority;
    });

  const handlePromote = async (providerId: string) => {
    try {
      const res = await api.promoteProvider(profileSlug, proto, providerId, true);
      onConfigChanged();
      if (res.direct_synced) {
        showToast(lang === 'zh' ? '已切换为主力（已同步直连配置）' : 'Promoted & synced direct config');
      } else {
        showToast(lang === 'zh' ? '已切换为主力渠道' : 'Promoted to primary');
      }
    } catch (e: unknown) {
      showToast(e instanceof Error ? e.message : String(e), true);
    }
  };

  const handleToggleProvider = async (p: Provider) => {
    try {
      await api.updateProvider(p.id, { ...p, enabled: !p.enabled });
      onConfigChanged();
      showToast(!p.enabled ? t(lang, 'enabled') : t(lang, 'disabled'));
    } catch (e: unknown) {
      showToast(e instanceof Error ? e.message : String(e), true);
    }
  };

  const handleTest = async (p: Provider) => {
    setTesting((prev) => ({ ...prev, [p.id]: { loading: true } }));
    try {
      const res = await api.testProvider(p.id);
      setTesting((prev) => ({ ...prev, [p.id]: { loading: false, ok: res.ok, ms: res.latency_ms } }));
    } catch {
      setTesting((prev) => ({ ...prev, [p.id]: { loading: false, ok: false } }));
    }
  };

  const handleProfileChange = async (slug: string) => {
    setProfileSlug(slug);
    try {
      await api.updateConfig({ active_profile: slug });
      if (window.parent && window.parent !== window) {
        window.parent.postMessage({ type: 'shande:profileChanged', slug }, '*');
      }
      onConfigChanged();
    } catch (e: unknown) {
      showToast(e instanceof Error ? e.message : String(e), true);
    }
  };

  const handleCopyEnv = () => {
    const base = `http://${config.host}:${config.port}`;
    const vKey = `sk-shande-${profileSlug}`;
    const text = [
      `ANTHROPIC_BASE_URL=${base}/p/${profileSlug}/anthropic`,
      `ANTHROPIC_API_KEY=${vKey}`,
      `ANTHROPIC_AUTH_TOKEN=${vKey}`,
      `OPENAI_BASE_URL=${base}/p/${profileSlug}/openai/v1`,
      `OPENAI_API_KEY=${vKey}`,
    ].join('\n');
    copyToClipboard(text);
    setCopiedEnv(true);
    setTimeout(() => setCopiedEnv(false), 1500);
  };

  return (
    <div className="space-y-2.5 pb-2">
      {/* Profile Selector + Manual Refresh */}
      <div className="flex items-center gap-1.5">
        <select
          aria-label="Profile"
          value={profileSlug}
          onChange={(e) => handleProfileChange(e.target.value)}
          className="flex-1 min-w-0 rounded-lg border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] px-2 py-1 text-xs font-medium truncate"
        >
          {config.profiles.map((p) => (
            <option key={p.slug} value={p.slug}>
              {p.name} (/{p.slug})
            </option>
          ))}
        </select>
        <button
          onClick={onRefresh}
          aria-label={t(lang, 'refresh')}
          title={t(lang, 'refresh')}
          className="p-1.5 rounded-lg border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] hover:border-blue-500/50 text-slate-500 dark:text-slate-300 hover:text-blue-600 dark:hover:text-blue-400 shrink-0 transition"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${refreshing ? 'animate-spin text-indigo-400' : ''}`} />
        </button>
      </div>

      {toast && (
        <div
          className={`px-2 py-1 rounded-md border text-[10px] truncate ${
            toast.isError
              ? 'bg-rose-500/15 border-rose-500/30 text-rose-600 dark:text-rose-400'
              : 'bg-emerald-500/15 border-emerald-500/30 text-emerald-700 dark:text-emerald-400'
          }`}
        >
          {toast.msg}
        </div>
      )}

      {/* Time Range Mini Switch + 2x2 KPI Strip (designed so ZERO labels truncate even at 240px!) */}
      <div className="space-y-1.5">
        <div className="flex items-center justify-between text-[10px] text-slate-500">
          <span>{lang === 'zh' ? 'Token 统计' : 'Token Usage'}</span>
          <div className="inline-flex rounded-md border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] p-0.5">
            {[
              { h: 24, label: '24H' },
              { h: 168, label: '7D' },
              { h: 0, label: lang === 'zh' ? '全部' : 'All' },
            ].map((opt) => (
              <button
                key={opt.h}
                onClick={() => setRangeHours(opt.h)}
                className={`px-1.5 py-0.5 rounded text-[9px] transition ${
                  rangeHours === opt.h ? 'bg-blue-600 text-white font-medium' : 'text-slate-500 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100'
                }`}
              >
                {opt.label}
              </button>
            ))}
          </div>
        </div>

        <div className="grid grid-cols-2 gap-1.5">
          <MiniKpi
            label={lang === 'zh' ? '估算费用' : 'Cost'}
            value={fmtCost(stats?.total_cost_usd ?? 0)}
            sub={`${lang === 'zh' ? '省' : 'Save'} ${fmtCost(stats?.total_cache_saved_usd ?? 0)}`}
            accent="text-emerald-600 dark:text-emerald-400"
          />
          <MiniKpi
            label={lang === 'zh' ? 'Token 总量' : 'Tokens'}
            value={fmtTokens(stats?.total_tokens ?? 0)}
            sub={`${fmtTokens(stats?.total_input_tokens ?? 0)} / ${fmtTokens(stats?.total_output_tokens ?? 0)}`}
            accent="text-blue-600 dark:text-blue-400"
          />
          <MiniKpi
            label={lang === 'zh' ? '缓存命中' : 'Cache Hit'}
            value={fmtPct(stats?.cache_hit_rate ?? 0)}
            sub={`${lang === 'zh' ? '命中' : 'Read'} ${fmtTokens(stats?.total_cache_read_tokens ?? 0)}`}
            accent="text-amber-600 dark:text-amber-400"
          />
          <MiniKpi
            label={lang === 'zh' ? '请求数' : 'Requests'}
            value={`${stats?.total_requests ?? 0}`}
            sub={`TTFT ${Math.round(stats?.avg_ttft_ms ?? 0)}ms`}
            accent="text-sky-600 dark:text-sky-400"
          />
        </div>
      </div>

      {/* Quick Action Bar right above fold */}
      <div className="grid grid-cols-2 gap-1.5">
        <button
          onClick={handleCopyEnv}
          className="inline-flex items-center justify-center gap-1 rounded-lg border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] hover:border-blue-500/50 py-1.5 px-2 text-[11px] font-medium whitespace-nowrap transition"
        >
          {copiedEnv ? <Check className="w-3 h-3 text-emerald-500 shrink-0" /> : <Copy className="w-3 h-3 text-slate-500 shrink-0" />}
          <span>{copiedEnv ? t(lang, 'copied') : t(lang, 'sidebarCopyEnv')}</span>
        </button>
        <button
          onClick={() => onOpenExternal(`/?tab=overview&lang=${lang}`)}
          className="inline-flex items-center justify-center gap-1 rounded-lg bg-blue-600 hover:bg-blue-700 text-white py-1.5 px-2 text-[11px] font-medium whitespace-nowrap transition"
        >
          <ExternalLink className="w-3 h-3 shrink-0" />
          <span>{t(lang, 'openBrowser')}</span>
        </button>
      </div>

      {/* Quick Provider Switcher (cc-switch style) */}
      <section className="rounded-xl border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] p-2.5 space-y-2">
        <div className="flex items-center justify-between gap-1.5">
          <span className="text-[11px] font-semibold text-slate-700 dark:text-slate-200 truncate">
            {t(lang, 'sidebarProviders')}
          </span>
          <button
            onClick={() => onOpenExternal(`/?tab=providers&lang=${lang}`)}
            className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded-md bg-blue-50 dark:bg-blue-500/15 text-blue-600 dark:text-blue-400 hover:bg-blue-100 dark:hover:bg-blue-500/25 text-[10px] font-medium whitespace-nowrap shrink-0 transition"
          >
            <Plus className="w-3 h-3" />
            <span>{t(lang, 'sidebarManage')}</span>
          </button>
        </div>

        <div className="grid grid-cols-2 gap-1 rounded-lg bg-slate-100 dark:bg-[#1e1f22] p-0.5 text-[11px]">
          {(['anthropic', 'openai'] as const).map((k) => (
            <button
              key={k}
              onClick={() => setProto(k)}
              className={`py-1 rounded-md font-medium transition whitespace-nowrap ${
                proto === k
                  ? 'bg-white dark:bg-[#393b40] text-blue-600 dark:text-blue-300 shadow-sm'
                  : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
              }`}
            >
              {k === 'anthropic' ? 'Anthropic' : 'OpenAI / Codex'}
            </button>
          ))}
        </div>

        {matchingProviders.length === 0 ? (
          <div className="py-3 px-1 text-center text-[10px] text-slate-500 leading-relaxed">
            {lang === 'zh'
              ? '尚未配置该协议渠道，点右上角「+ 管理渠道」去完整面板添加或导入'
              : 'No providers for this protocol yet. Click "+ Manage" above to add or import.'}
          </div>
        ) : (
          <div className="space-y-1.5">
            {matchingProviders.map((p) => {
              const isPrimary = p.id === primaryId && p.enabled;
              const tst = testing[p.id];
              return (
                <div
                  key={p.id}
                  className={`rounded-lg border p-2 space-y-1.5 transition ${
                    isPrimary
                      ? 'border-blue-500/60 bg-blue-50/70 dark:bg-blue-500/10'
                      : 'border-slate-200 dark:border-[#393b40] bg-slate-50/70 dark:bg-[#232528]'
                  } ${!p.enabled ? 'opacity-50' : ''}`}
                >
                  <div className="flex items-center justify-between gap-1.5">
                    <div className="flex items-center gap-1 min-w-0">
                      {isPrimary && <Star className="w-3 h-3 text-amber-400 fill-amber-400 shrink-0" />}
                      <span className="text-xs font-medium truncate">{p.name}</span>
                      {p.price_multiplier !== 1 && (
                        <span className="px-1 rounded bg-indigo-500/15 text-indigo-400 text-[9px] font-mono shrink-0">
                          {p.price_multiplier}x
                        </span>
                      )}
                    </div>
                    <button
                      aria-label={p.enabled ? t(lang, 'enabled') : t(lang, 'disabled')}
                      onClick={() => handleToggleProvider(p)}
                      className={`p-1 rounded border shrink-0 ${
                        p.enabled
                          ? 'border-emerald-500/30 text-emerald-600 dark:text-emerald-400 bg-emerald-500/10'
                          : 'border-slate-300 dark:border-slate-700 text-slate-500'
                      }`}
                    >
                      <Power className="w-3 h-3" />
                    </button>
                  </div>

                  <div className="flex items-center justify-between gap-1.5">
                    <div className="flex items-center gap-1 min-w-0">
                      <button
                        onClick={() => handleTest(p)}
                        disabled={tst?.loading}
                        className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-slate-200 dark:border-slate-700 text-[10px] text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-200 whitespace-nowrap shrink-0"
                      >
                        <Gauge className="w-2.5 h-2.5" />
                        {tst?.loading ? '...' : t(lang, 'testLatency')}
                      </button>
                      {tst && !tst.loading && (
                        <span className={`font-mono text-[10px] truncate ${tst.ok ? 'text-emerald-500' : 'text-rose-500'}`}>
                          {tst.ok ? `${tst.ms}ms` : 'ERR'}
                        </span>
                      )}
                    </div>

                    {isPrimary ? (
                      <span className="px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-400 text-[10px] font-medium whitespace-nowrap shrink-0">
                        {t(lang, 'sidebarPrimary')}
                      </span>
                    ) : (
                      <button
                        onClick={() => handlePromote(p.id)}
                        disabled={!p.enabled}
                        className="px-2 py-0.5 rounded bg-blue-600 hover:bg-blue-700 disabled:opacity-40 text-white text-[10px] font-medium whitespace-nowrap shrink-0 transition"
                      >
                        {t(lang, 'sidebarUse')}
                      </button>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </section>

      {/* Recent Live Requests (Click -> Opens Full Web Inspector at that exact request!) */}
      <section className="rounded-xl border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] p-2.5 space-y-2">
        <div className="flex items-center justify-between gap-1.5">
          <span className="inline-flex items-center gap-1 text-[11px] font-semibold text-slate-700 dark:text-slate-200 truncate">
            <Activity className="w-3 h-3 text-blue-600 dark:text-blue-400 shrink-0" />
            <span className="truncate">{t(lang, 'sidebarRecent')}</span>
          </span>
        </div>

        {recent.length === 0 ? (
          <div className="py-3 text-center space-y-2">
            <div className="text-[11px] text-slate-500">{t(lang, 'noDataYet')}</div>
            <button
              onClick={onRefresh}
              className="px-2.5 py-1 rounded-md bg-indigo-600/15 text-indigo-400 hover:bg-indigo-600/25 text-[10px] font-medium"
            >
              {lang === 'zh' ? '扫描本地 Codex / Claude 日志' : 'Scan Local Codex / Claude Logs'}
            </button>
          </div>
        ) : (
          <div className="divide-y divide-slate-100 dark:divide-slate-800/70">
            {recent.map((r) => {
              const isErr = r.status_code >= 400 || r.status_code === 0;
              return (
                <button
                  key={r.id}
                  onClick={() => onOpenExternal(`/?tab=inspector&req=${encodeURIComponent(r.id)}&lang=${lang}`)}
                  className="w-full text-left py-1.5 px-1 rounded hover:bg-slate-100 dark:hover:bg-slate-800/50 transition space-y-0.5"
                >
                  <div className="flex items-center justify-between gap-1.5">
                    <div className="flex items-center gap-1.5 min-w-0">
                      <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${isErr ? 'bg-rose-500' : 'bg-emerald-500'}`} />
                      <span className="font-mono text-[11px] font-medium truncate">
                        {r.model_actual || r.model_requested}
                      </span>
                    </div>
                    <span className="font-mono text-[10px] text-emerald-500 shrink-0">{fmtCost(r.cost_usd)}</span>
                  </div>
                  <div className="flex items-center justify-between text-[10px] font-mono text-slate-500 pl-3">
                    <span className="truncate">
                      {fmtTokens(r.total_tokens)} · {fmtPct(r.cache_hit_rate)}
                    </span>
                    <span className="shrink-0">{fmtTime(r.created_at)}</span>
                  </div>
                </button>
              );
            })}
          </div>
        )}
      </section>
    </div>
  );
};

const MiniKpi: React.FC<{ label: string; value: string; sub: string; accent: string }> = ({ label, value, sub, accent }) => (
  <div className="rounded-lg border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] p-2 space-y-0.5 min-w-0">
    <div className="text-[10px] text-slate-500 dark:text-slate-400 truncate">{label}</div>
    <div className={`text-sm font-bold font-mono tabular-nums truncate ${accent}`}>{value}</div>
    <div className="text-[10px] text-slate-500 dark:text-slate-400 font-mono truncate">{sub}</div>
  </div>
);
