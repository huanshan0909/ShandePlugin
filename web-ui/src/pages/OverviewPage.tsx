import React, { useEffect, useState } from 'react';
import { Activity, Check, Coins, Copy, Cpu, Download, Plus, Sparkles, Zap } from 'lucide-react';
import { api, fmtCost, fmtPct, fmtTokens } from '../api';
import { Lang, t } from '../i18n';
import type { AppConfig, OverviewStats } from '../types';
import { copyToClipboard } from '../utils/clipboard';

interface Props {
  lang: Lang;
  config: AppConfig;
  privacyMask: boolean;
  onNavigate: (tab: string) => void;
  onConfigChanged: () => void;
  refreshTick: number;
}

export const OverviewPage: React.FC<Props> = ({ lang, config, onNavigate, onConfigChanged, refreshTick }) => {
  const [hours, setHours] = useState(168); // default 7D; auto-expands to All if 7D is empty while history exists
  const [autoExpanded, setAutoExpanded] = useState(false);
  const [profile, setProfile] = useState('');
  const [stats, setStats] = useState<OverviewStats | null>(null);
  const [importing, setImporting] = useState(false);
  const [importMsg, setImportMsg] = useState('');
  const [copiedKey, setCopiedKey] = useState('');

  useEffect(() => {
    let active = true;
    api.getOverview(hours, profile).then((res) => {
      if (!active) return;
      if (!autoExpanded && hours === 168 && (res.total_requests ?? 0) === 0) {
        api.getOverview(0, profile).then((allRes) => {
          if (!active) return;
          setAutoExpanded(true);
          if ((allRes.total_requests ?? 0) > 0) {
            setHours(0);
            setStats(allRes);
          } else {
            setStats(res);
          }
        }).catch(() => {
          if (active) setStats(res);
        });
        return;
      }
      setStats(res);
    }).catch(() => {});
    return () => { active = false; };
  }, [hours, profile, refreshTick, autoExpanded]);

  const handleImport = async () => {
    setImporting(true);
    setImportMsg('');
    try {
      const res = await api.importClients();
      setImportMsg(
        res.imported.length > 0
          ? `${t(lang, 'importSuccess')}${res.imported.length}`
          : t(lang, 'importNone')
      );
      onConfigChanged();
    } catch (e: unknown) {
      setImportMsg(String(e));
    } finally {
      setImporting(false);
    }
  };

  const copyVal = (k: string, val: string) => {
    copyToClipboard(val);
    setCopiedKey(k);
    setTimeout(() => setCopiedKey(''), 1400);
  };

  const activeSlug = profile || config.active_profile || 'default';
  const baseUrl = `http://${config.host}:${config.port}`;

  const maxBucketTok = Math.max(
    1,
    ...(stats?.time_series ?? []).map((b) => b.input_tokens + b.output_tokens + b.cache_read_tokens)
  );

  return (
    <div className="space-y-4">
      {/* Header filters */}
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        <h2 className="text-base font-semibold tracking-tight">{t(lang, 'navOverview')}</h2>
        <div className="flex items-center gap-2 flex-wrap">
          <select
            value={profile}
            onChange={(e) => setProfile(e.target.value)}
            className="rounded-lg border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] px-2.5 py-1 text-xs"
          >
            <option value="">{t(lang, 'allProfiles')}</option>
            {config.profiles.map((p) => (
              <option key={p.slug} value={p.slug}>{p.name} ({p.slug})</option>
            ))}
          </select>
          <div className="inline-flex rounded-lg border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] p-0.5 text-[11px]">
            {[
              { h: 24, label: t(lang, 'range24h') },
              { h: 168, label: t(lang, 'range7d') },
              { h: 720, label: t(lang, 'range30d') },
              { h: 0, label: lang === 'zh' ? '全部' : 'All' },
            ].map((opt) => (
              <button
                key={opt.h}
                onClick={() => setHours(opt.h)}
                className={`px-2.5 py-1 rounded-md transition ${
                  hours === opt.h
                    ? 'bg-blue-600 text-white font-medium shadow-sm'
                    : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100'
                }`}
              >
                {opt.label}
              </button>
            ))}
          </div>
        </div>
      </div>

      {/* Onboarding Banner */}
      {config.providers.length === 0 && (
        <div className="rounded-xl border border-indigo-500/30 bg-gradient-to-r from-indigo-500/10 via-sky-500/5 to-emerald-500/10 p-4 flex flex-wrap items-center justify-between gap-3">
          <div className="space-y-1 max-w-xl">
            <div className="flex items-center gap-1.5 text-indigo-400 font-semibold text-sm">
              <Sparkles className="w-4 h-4" />
              {t(lang, 'quickStartTitle')}
            </div>
            <p className="text-xs text-slate-600 dark:text-slate-400 leading-relaxed">
              {t(lang, 'quickStartDesc')}
            </p>
            {importMsg && <p className="text-xs text-emerald-400 font-medium">{importMsg}</p>}
          </div>
          <div className="flex items-center gap-2">
            <button
              onClick={handleImport}
              disabled={importing}
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 border border-slate-700 text-white px-3 py-1.5 text-xs font-medium transition"
            >
              <Download className="w-3.5 h-3.5" />
              {t(lang, 'importNow')}
            </button>
            <button
              onClick={() => onNavigate('providers')}
              className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white px-3 py-1.5 text-xs font-medium shadow-sm transition"
            >
              <Plus className="w-3.5 h-3.5" />
              {t(lang, 'addProvider')}
            </button>
          </div>
        </div>
      )}

      {/* KPI Grid: 2x2 even in narrow VS Code sidebar */}
      <div className="grid grid-cols-2 xl:grid-cols-4 gap-2 sm:gap-3">
        <KpiCard
          icon={<Coins className="w-4 h-4 text-emerald-400" />}
          label={t(lang, 'totalCost')}
          value={fmtCost(stats?.total_cost_usd ?? 0)}
          sub={`${t(lang, 'cacheSaved')}: ${fmtCost(stats?.total_cache_saved_usd ?? 0)}`}
          topBar="from-emerald-500 to-teal-400"
        />
        <KpiCard
          icon={<Cpu className="w-4 h-4 text-indigo-400" />}
          label={t(lang, 'totalTokens')}
          value={fmtTokens(stats?.total_tokens ?? 0)}
          sub={`In ${fmtTokens(stats?.total_input_tokens ?? 0)} · Out ${fmtTokens(stats?.total_output_tokens ?? 0)} · Think ${fmtTokens(stats?.total_reasoning_tokens ?? 0)}`}
          topBar="from-indigo-500 to-violet-400"
        />
        <KpiCard
          icon={<Zap className="w-4 h-4 text-amber-400" />}
          label={t(lang, 'cacheHitRate')}
          value={fmtPct(stats?.cache_hit_rate ?? 0)}
          sub={`Read ${fmtTokens(stats?.total_cache_read_tokens ?? 0)} · Write ${fmtTokens(stats?.total_cache_write_tokens ?? 0)}`}
          topBar="from-amber-400 to-orange-500"
        />
        <KpiCard
          icon={<Activity className="w-4 h-4 text-sky-400" />}
          label={t(lang, 'requestsAndTtft')}
          value={`${stats?.total_requests ?? 0}`}
          sub={`TTFT ${Math.round(stats?.avg_ttft_ms ?? 0)}ms · ${stats?.error_requests ?? 0} ${t(lang, 'errors')}`}
          topBar="from-sky-400 to-cyan-400"
        />
      </div>

      {/* Quick Local Proxy Endpoints Strip */}
      <div className="rounded-xl border border-slate-200/80 dark:border-[#393b40]/80 bg-white dark:bg-[#2b2d30] p-3 space-y-2">
        <div className="text-[11px] font-medium text-slate-500">{t(lang, 'localProxyBar')} (/{activeSlug})</div>
        <div className="grid grid-cols-1 md:grid-cols-3 gap-2">
          {[
            { k: 'anth', label: 'Anthropic (Claude Code)', val: `${baseUrl}/p/${activeSlug}/anthropic` },
            { k: 'oai', label: 'OpenAI / Codex', val: `${baseUrl}/p/${activeSlug}/openai/v1` },
            { k: 'vkey', label: 'API Key', val: `sk-shande-${activeSlug}` },
          ].map((it) => (
            <button
              key={it.k}
              onClick={() => copyVal(it.k, it.val)}
              className="group flex items-center justify-between gap-2 rounded-lg bg-slate-50 dark:bg-slate-900/80 border border-slate-200/80 dark:border-[#393b40] hover:border-indigo-500/40 px-2.5 py-1.5 text-left transition"
            >
              <div className="min-w-0">
                <div className="text-[10px] text-slate-500">{it.label}</div>
                <div className="font-mono text-[11px] truncate text-slate-700 dark:text-slate-300">{it.val}</div>
              </div>
              {copiedKey === it.k ? (
                <Check className="w-3.5 h-3.5 text-emerald-500 shrink-0" />
              ) : (
                <Copy className="w-3.5 h-3.5 text-slate-400 group-hover:text-indigo-400 shrink-0" />
              )}
            </button>
          ))}
        </div>
      </div>

      {/* Time Series Chart */}
      <div className="rounded-xl border border-slate-200/80 dark:border-[#393b40]/80 bg-white dark:bg-[#2b2d30] p-4">
        <div className="flex flex-wrap items-center justify-between gap-2 mb-3">
          <span className="text-xs font-semibold text-slate-600 dark:text-slate-300">{t(lang, 'trafficTrend')}</span>
          <div className="flex items-center gap-3 text-[11px] text-slate-500">
            <span className="flex items-center gap-1"><i className="w-2.5 h-2.5 rounded-sm bg-emerald-500 inline-block" />Cache Read</span>
            <span className="flex items-center gap-1"><i className="w-2.5 h-2.5 rounded-sm bg-indigo-500 inline-block" />Input</span>
            <span className="flex items-center gap-1"><i className="w-2.5 h-2.5 rounded-sm bg-amber-400 inline-block" />Output</span>
          </div>
        </div>
        {!stats || stats.time_series.length === 0 ? (
          <div className="h-32 flex items-center justify-center text-xs text-slate-500 text-center px-4">{t(lang, 'noDataYet')}</div>
        ) : (
          <div className="h-40 flex items-end gap-1.5 pt-2 border-b border-slate-200/50 dark:border-[#393b40]/70 pb-1">
            {stats.time_series.map((b) => {
              const total = b.input_tokens + b.output_tokens + b.cache_read_tokens;
              const pct = Math.max(5, (total / maxBucketTok) * 100);
              const crPct = total > 0 ? (b.cache_read_tokens / total) * 100 : 0;
              const inPct = total > 0 ? (b.input_tokens / total) * 100 : 0;
              const outPct = Math.max(0, 100 - crPct - inPct);
              return (
                <div key={b.bucket} className="flex-1 min-w-[10px] h-full flex flex-col justify-end group relative">
                  <div
                    className="w-full rounded-t-md overflow-hidden flex flex-col justify-end transition-all group-hover:brightness-110"
                    style={{ height: `${pct}%` }}
                  >
                    <div className="bg-amber-400/90 w-full" style={{ height: `${outPct}%` }} />
                    <div className="bg-indigo-500/90 w-full" style={{ height: `${inPct}%` }} />
                    <div className="bg-emerald-500/85 w-full" style={{ height: `${crPct}%` }} />
                  </div>
                  <div className="pointer-events-none opacity-0 group-hover:opacity-100 absolute bottom-full mb-1.5 left-1/2 -translate-x-1/2 z-20 whitespace-nowrap rounded-lg bg-slate-900 text-slate-100 border border-slate-700 px-2.5 py-1.5 text-[10px] font-mono shadow-xl">
                    <div className="font-semibold text-indigo-300">{b.bucket}</div>
                    <div>{b.requests} reqs · {fmtCost(b.cost_usd)}</div>
                    <div>In {fmtTokens(b.input_tokens)} · Cache {fmtTokens(b.cache_read_tokens)} · Out {fmtTokens(b.output_tokens)}</div>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Breakdown Grid */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-3.5">
        <div className="rounded-xl border border-slate-200/80 dark:border-[#393b40]/80 bg-white dark:bg-[#2b2d30] p-4">
          <h3 className="text-xs font-semibold text-slate-600 dark:text-slate-300 mb-3">{t(lang, 'providerUsage')}</h3>
          {(stats?.by_provider ?? []).length === 0 ? (
            <p className="text-xs text-slate-500 py-5 text-center">—</p>
          ) : (
            <div className="space-y-2.5">
              {stats!.by_provider.map((p) => (
                <div key={`${p.provider_id}:${p.provider_name}`} className="flex items-center justify-between text-xs border-b border-slate-100 dark:border-[#393b40]/60 pb-2 last:border-0">
                  <div>
                    <div className="font-medium">{p.provider_name || 'Unknown'}</div>
                    <div className="text-[11px] text-slate-500 tabular-nums">
                      {p.requests} reqs · TTFT {Math.round(p.avg_ttft_ms)}ms
                      {p.errors > 0 && <span className="text-rose-500 ml-1">({p.errors} {t(lang, 'errors')})</span>}
                    </div>
                  </div>
                  <div className="text-right font-mono tabular-nums">
                    <div className="font-semibold text-emerald-500">{fmtCost(p.cost_usd)}</div>
                    <div className="text-[11px] text-slate-500">{fmtTokens(p.total_tokens)} tok</div>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>

        <div className="rounded-xl border border-slate-200/80 dark:border-[#393b40]/80 bg-white dark:bg-[#2b2d30] p-4">
          <h3 className="text-xs font-semibold text-slate-600 dark:text-slate-300 mb-3">{t(lang, 'modelUsage')}</h3>
          {(stats?.by_model ?? []).length === 0 ? (
            <p className="text-xs text-slate-500 py-5 text-center">—</p>
          ) : (
            <div className="space-y-2.5">
              {stats!.by_model.map((m) => (
                <div key={m.model} className="flex items-center justify-between text-xs border-b border-slate-100 dark:border-[#393b40]/60 pb-2 last:border-0">
                  <div className="min-w-0 pr-2">
                    <div className="font-mono font-medium truncate">{m.model || 'unknown'}</div>
                    <div className="text-[11px] text-slate-500 tabular-nums">
                      {m.requests} reqs · Cache {fmtTokens(m.cache_read_tokens)}
                    </div>
                  </div>
                  <div className="text-right font-mono tabular-nums shrink-0">
                    <div className="font-semibold text-indigo-400">{fmtCost(m.cost_usd)}</div>
                    <div className="text-[11px] text-slate-500">
                      {fmtTokens(m.total_tokens ?? (m.input_tokens + m.output_tokens + m.cache_read_tokens + (m.cache_write_tokens ?? 0)))} tok
                    </div>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};

const KpiCard: React.FC<{ icon: React.ReactNode; label: string; value: string; sub: string; topBar: string }> = ({
  icon,
  label,
  value,
  sub,
  topBar,
}) => (
  <div className="relative overflow-hidden rounded-xl border border-slate-200/80 dark:border-[#393b40]/80 bg-white dark:bg-[#2b2d30] p-2.5 sm:p-3.5 space-y-1 hover:border-slate-300 dark:hover:border-slate-700 transition min-w-0">
    <div className={`absolute top-0 inset-x-0 h-[2px] bg-gradient-to-r ${topBar} opacity-80`} />
    <div className="flex items-center justify-between gap-1 text-[10px] sm:text-[11px] text-slate-500">
      <span className="truncate">{label}</span>
      <span className="shrink-0">{icon}</span>
    </div>
    <div className="text-lg sm:text-2xl font-bold font-mono tabular-nums tracking-tight truncate">{value}</div>
    <div className="text-[10px] sm:text-[11px] text-slate-500 truncate tabular-nums">{sub}</div>
  </div>
);
