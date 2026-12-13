import React, { useEffect, useState } from 'react';
import { Activity, Coins, Cpu, Download, Plus, Sparkles, Zap } from 'lucide-react';
import { api, fmtCost, fmtPct, fmtTokens } from '../api';
import { Lang, t } from '../i18n';
import type { AppConfig, OverviewStats } from '../types';

interface Props {
  lang: Lang;
  config: AppConfig;
  privacyMask: boolean;
  onNavigate: (tab: string) => void;
  onConfigChanged: () => void;
  refreshTick: number;
}

export const OverviewPage: React.FC<Props> = ({ lang, config, onNavigate, onConfigChanged, refreshTick }) => {
  const [hours, setHours] = useState(24);
  const [profile, setProfile] = useState('');
  const [stats, setStats] = useState<OverviewStats | null>(null);
  const [importing, setImporting] = useState(false);
  const [importMsg, setImportMsg] = useState('');

  useEffect(() => {
    let active = true;
    api.getOverview(hours, profile).then((res) => {
      if (active) setStats(res);
    }).catch(() => {});
    return () => { active = false; };
  }, [hours, profile, refreshTick]);

  const handleImport = async () => {
    setImporting(true);
    setImportMsg('');
    try {
      const res = await api.importClients();
      setImportMsg(
        res.imported.length > 0
          ? (lang === 'zh' ? `已成功导入 ${res.imported.length} 个上游渠道` : `Imported ${res.imported.length} provider(s)`)
          : (lang === 'zh' ? '未发现可导入的直连配置，请手动新增渠道' : 'No direct upstream configs found; please add manually')
      );
      onConfigChanged();
    } catch (e: unknown) {
      setImportMsg(String(e));
    } finally {
      setImporting(false);
    }
  };

  const maxBucketTok = Math.max(
    1,
    ...(stats?.time_series ?? []).map((b) => b.input_tokens + b.output_tokens + b.cache_read_tokens)
  );

  return (
    <div className="space-y-5">
      {/* Header filters */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-lg font-semibold tracking-tight">{t(lang, 'navOverview')}</h2>
        <div className="flex items-center gap-2">
          <select
            value={profile}
            onChange={(e) => setProfile(e.target.value)}
            className="rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 px-2.5 py-1.5 text-xs"
          >
            <option value="">{t(lang, 'allProfiles')}</option>
            {config.profiles.map((p) => (
              <option key={p.slug} value={p.slug}>{p.name} ({p.slug})</option>
            ))}
          </select>
          <div className="inline-flex rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-0.5 text-xs">
            {[
              { h: 24, label: t(lang, 'range24h') },
              { h: 168, label: t(lang, 'range7d') },
              { h: 720, label: t(lang, 'range30d') },
            ].map((opt) => (
              <button
                key={opt.h}
                onClick={() => setHours(opt.h)}
                className={`px-2.5 py-1 rounded-md transition ${
                  hours === opt.h
                    ? 'bg-indigo-600 text-white font-medium'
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
        <div className="rounded-xl border border-indigo-500/30 bg-indigo-500/5 p-4 flex flex-wrap items-center justify-between gap-4">
          <div className="space-y-1 max-w-2xl">
            <div className="flex items-center gap-2 text-indigo-600 dark:text-indigo-400 font-semibold text-sm">
              <Sparkles className="w-4 h-4" />
              {t(lang, 'quickStartTitle')}
            </div>
            <p className="text-xs text-slate-600 dark:text-slate-400 leading-relaxed">
              {t(lang, 'quickStartDesc')}
            </p>
            {importMsg && <p className="text-xs text-emerald-500 font-medium">{importMsg}</p>}
          </div>
          <div className="flex items-center gap-2">
            <button
              onClick={handleImport}
              disabled={importing}
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-900 dark:bg-slate-800 hover:bg-slate-800 dark:hover:bg-slate-700 text-white px-3 py-2 text-xs font-medium transition"
            >
              <Download className="w-3.5 h-3.5" />
              {t(lang, 'importNow')}
            </button>
            <button
              onClick={() => onNavigate('providers')}
              className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white px-3 py-2 text-xs font-medium transition"
            >
              <Plus className="w-3.5 h-3.5" />
              {t(lang, 'addProvider')}
            </button>
          </div>
        </div>
      )}

      {/* KPI Grid */}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3.5">
        <KpiCard
          icon={<Coins className="w-4 h-4 text-emerald-500" />}
          label={t(lang, 'totalCost')}
          value={fmtCost(stats?.total_cost_usd ?? 0)}
          sub={`${t(lang, 'cacheSaved')}: ${fmtCost(stats?.total_cache_saved_usd ?? 0)}`}
          accent="emerald"
        />
        <KpiCard
          icon={<Cpu className="w-4 h-4 text-indigo-500" />}
          label={t(lang, 'totalTokens')}
          value={fmtTokens(stats?.total_tokens ?? 0)}
          sub={`In ${fmtTokens(stats?.total_input_tokens ?? 0)} · Out ${fmtTokens(stats?.total_output_tokens ?? 0)} · Think ${fmtTokens(stats?.total_reasoning_tokens ?? 0)}`}
          accent="indigo"
        />
        <KpiCard
          icon={<Zap className="w-4 h-4 text-amber-500" />}
          label={t(lang, 'cacheHitRate')}
          value={fmtPct(stats?.cache_hit_rate ?? 0)}
          sub={`Read ${fmtTokens(stats?.total_cache_read_tokens ?? 0)} · Write ${fmtTokens(stats?.total_cache_write_tokens ?? 0)}`}
          accent="amber"
        />
        <KpiCard
          icon={<Activity className="w-4 h-4 text-sky-500" />}
          label={t(lang, 'requestsAndTtft')}
          value={`${stats?.total_requests ?? 0}`}
          sub={`TTFT ${Math.round(stats?.avg_ttft_ms ?? 0)}ms · ${stats?.error_requests ?? 0} ${t(lang, 'errors')}`}
          accent="sky"
        />
      </div>

      {/* Time Series Chart */}
      <div className="rounded-xl border border-slate-200 dark:border-slate-800/80 bg-white dark:bg-[#111723] p-4">
        <div className="flex items-center justify-between mb-3">
          <span className="text-xs font-semibold uppercase tracking-wider text-slate-500">{t(lang, 'trafficTrend')}</span>
          <div className="flex items-center gap-3 text-[11px] text-slate-500">
            <span className="flex items-center gap-1"><i className="w-2.5 h-2.5 rounded-sm bg-emerald-500 inline-block" />Cache Read</span>
            <span className="flex items-center gap-1"><i className="w-2.5 h-2.5 rounded-sm bg-indigo-500 inline-block" />Input</span>
            <span className="flex items-center gap-1"><i className="w-2.5 h-2.5 rounded-sm bg-amber-400 inline-block" />Output</span>
          </div>
        </div>
        {!stats || stats.time_series.length === 0 ? (
          <div className="h-36 flex items-center justify-center text-xs text-slate-500">{t(lang, 'noDataYet')}</div>
        ) : (
          <div className="h-40 flex items-end gap-1.5 pt-2">
            {stats.time_series.map((b) => {
              const total = b.input_tokens + b.output_tokens + b.cache_read_tokens;
              const pct = Math.max(4, (total / maxBucketTok) * 100);
              const crPct = total > 0 ? (b.cache_read_tokens / total) * 100 : 0;
              const inPct = total > 0 ? (b.input_tokens / total) * 100 : 0;
              const outPct = Math.max(0, 100 - crPct - inPct);
              return (
                <div key={b.bucket} className="flex-1 min-w-[10px] h-full flex flex-col justify-end group relative">
                  <div
                    className="w-full rounded-t overflow-hidden flex flex-col justify-end transition-all"
                    style={{ height: `${pct}%` }}
                  >
                    <div className="bg-amber-400/90 w-full" style={{ height: `${outPct}%` }} />
                    <div className="bg-indigo-500/90 w-full" style={{ height: `${inPct}%` }} />
                    <div className="bg-emerald-500/85 w-full" style={{ height: `${crPct}%` }} />
                  </div>
                  <div className="pointer-events-none opacity-0 group-hover:opacity-100 absolute bottom-full mb-1.5 left-1/2 -translate-x-1/2 z-20 whitespace-nowrap rounded-lg bg-slate-900 text-slate-100 border border-slate-700 px-2 py-1 text-[10px] shadow-lg">
                    <div className="font-mono font-semibold">{b.bucket}</div>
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
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <div className="rounded-xl border border-slate-200 dark:border-slate-800/80 bg-white dark:bg-[#111723] p-4">
          <h3 className="text-xs font-semibold uppercase tracking-wider text-slate-500 mb-3">{t(lang, 'providerUsage')}</h3>
          {(stats?.by_provider ?? []).length === 0 ? (
            <p className="text-xs text-slate-500 py-6 text-center">—</p>
          ) : (
            <div className="space-y-2.5">
              {stats!.by_provider.map((p) => (
                <div key={p.provider_id || p.provider_name} className="flex items-center justify-between text-xs border-b border-slate-100 dark:border-slate-800/60 pb-2 last:border-0">
                  <div>
                    <div className="font-medium">{p.provider_name || 'Unknown'}</div>
                    <div className="text-[11px] text-slate-500">
                      {p.requests} reqs · TTFT {Math.round(p.avg_ttft_ms)}ms
                      {p.errors > 0 && <span className="text-rose-500 ml-1">({p.errors} err)</span>}
                    </div>
                  </div>
                  <div className="text-right font-mono">
                    <div className="font-semibold text-emerald-600 dark:text-emerald-400">{fmtCost(p.cost_usd)}</div>
                    <div className="text-[11px] text-slate-500">{fmtTokens(p.total_tokens)} tok</div>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>

        <div className="rounded-xl border border-slate-200 dark:border-slate-800/80 bg-white dark:bg-[#111723] p-4">
          <h3 className="text-xs font-semibold uppercase tracking-wider text-slate-500 mb-3">{t(lang, 'modelUsage')}</h3>
          {(stats?.by_model ?? []).length === 0 ? (
            <p className="text-xs text-slate-500 py-6 text-center">—</p>
          ) : (
            <div className="space-y-2.5">
              {stats!.by_model.map((m) => (
                <div key={m.model} className="flex items-center justify-between text-xs border-b border-slate-100 dark:border-slate-800/60 pb-2 last:border-0">
                  <div className="min-w-0 pr-2">
                    <div className="font-mono font-medium truncate">{m.model || 'unknown'}</div>
                    <div className="text-[11px] text-slate-500">
                      {m.requests} reqs · Cache {fmtTokens(m.cache_read_tokens)}
                    </div>
                  </div>
                  <div className="text-right font-mono shrink-0">
                    <div className="font-semibold text-indigo-600 dark:text-indigo-400">{fmtCost(m.cost_usd)}</div>
                    <div className="text-[11px] text-slate-500">{fmtTokens(m.input_tokens + m.output_tokens)} tok</div>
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

const KpiCard: React.FC<{ icon: React.ReactNode; label: string; value: string; sub: string; accent: string }> = ({
  icon,
  label,
  value,
  sub,
}) => (
  <div className="rounded-xl border border-slate-200 dark:border-slate-800/80 bg-white dark:bg-[#111723] p-4 space-y-2">
    <div className="flex items-center justify-between text-xs text-slate-500">
      <span>{label}</span>
      {icon}
    </div>
    <div className="text-2xl font-bold font-mono tracking-tight">{value}</div>
    <div className="text-[11px] text-slate-500 truncate">{sub}</div>
  </div>
);
