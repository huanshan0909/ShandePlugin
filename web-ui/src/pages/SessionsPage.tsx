import React, { useEffect, useState } from 'react';
import { ArrowRight, Layers, TrendingUp } from 'lucide-react';
import { api, fmtCost, fmtDateTime, fmtPct, fmtTime, fmtTokens } from '../api';
import { Lang, t } from '../i18n';
import type { SessionDetail, SessionSummary } from '../types';

interface Props {
  lang: Lang;
  refreshTick: number;
  onInspectRequest: (requestId: string) => void;
}

export const SessionsPage: React.FC<Props> = ({ lang, refreshTick, onInspectRequest }) => {
  const [sessions, setSessions] = useState<SessionSummary[]>([]);
  const [selectedId, setSelectedId] = useState('');
  const [detail, setDetail] = useState<SessionDetail | null>(null);

  useEffect(() => {
    api.listSessions('', 40).then((res) => {
      setSessions(res.items ?? []);
      if (!selectedId && res.items?.length) {
        setSelectedId(res.items[0].id);
      }
    }).catch(() => {});
  }, [refreshTick]);

  useEffect(() => {
    if (!selectedId) {
      setDetail(null);
      return;
    }
    let active = true;
    api.getSessionDetail(selectedId).then((d) => {
      if (active) setDetail(d);
    }).catch(() => {});
    return () => { active = false; };
  }, [selectedId, refreshTick]);

  const turns = detail?.turns ?? [];
  const maxCtx = Math.max(
    1,
    ...turns.map((x) => x.input_tokens + x.cache_read_tokens + x.cache_write_tokens)
  );

  return (
    <div className="space-y-4">
      <h2 className="text-lg font-semibold tracking-tight">{t(lang, 'sessionsTitle')}</h2>

      <div className="grid grid-cols-1 lg:grid-cols-[320px,1fr] gap-4 min-h-[540px]">
        {/* Left: Session List */}
        <div className="rounded-xl border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] overflow-hidden flex flex-col">
          <div className="divide-y divide-slate-100 dark:divide-slate-800/70 overflow-y-auto max-h-[680px]">
            {sessions.length === 0 ? (
              <div className="p-8 text-center text-xs text-slate-500">{t(lang, 'noDataYet')}</div>
            ) : (
              sessions.map((s) => {
                const active = s.id === selectedId;
                return (
                  <button
                    key={s.id}
                    onClick={() => setSelectedId(s.id)}
                    className={`w-full text-left p-3 space-y-1.5 transition ${
                      active ? 'bg-indigo-500/10 border-l-2 border-l-indigo-500' : 'hover:bg-slate-50 dark:hover:bg-slate-800/40'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-xs font-medium line-clamp-1">{s.title}</span>
                      <span className="font-mono text-[11px] font-semibold text-emerald-500 shrink-0">
                        {fmtCost(s.total_cost_usd)}
                      </span>
                    </div>
                    <div className="flex items-center justify-between text-[10px] text-slate-500 font-mono">
                      <span className="inline-flex items-center gap-1.5">
                        <span className="px-1.5 py-0.5 rounded bg-slate-200/70 dark:bg-slate-800">{s.client_type}</span>
                        <span>/{s.profile_slug}</span>
                        <span>· {s.request_count} {t(lang, 'turns')}</span>
                      </span>
                      <span>{fmtDateTime(s.last_active_at)}</span>
                    </div>
                  </button>
                );
              })
            )}
          </div>
        </div>

        {/* Right: Session Growth Curve & Turns */}
        <div className="rounded-xl border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] p-4 space-y-4">
          {!detail ? (
            <div className="h-full flex flex-col items-center justify-center text-xs text-slate-500 gap-2 py-16">
              <Layers className="w-6 h-6 opacity-40" />
              <span>{t(lang, 'noDataYet')}</span>
            </div>
          ) : (
            <>
              <div className="flex flex-col sm:flex-row sm:items-start justify-between gap-3 border-b border-slate-100 dark:border-[#393b40] pb-3">
                <div className="space-y-1 flex-1 min-w-0">
                  <div className="font-semibold text-sm break-words">{detail.title}</div>
                  <div className="flex flex-wrap gap-2 text-[11px] font-mono text-slate-500">
                    <span>{detail.client_type}</span>
                    <span>· profile:{detail.profile_slug}</span>
                    <span>· {detail.request_count} {t(lang, 'turns')}</span>
                    <span>· {t(lang, 'maxContext')}: {fmtTokens(detail.max_context_tokens)}</span>
                  </div>
                </div>
                <div className="sm:text-right font-mono shrink-0">
                  <div className="text-base font-bold text-emerald-600 dark:text-emerald-400">{fmtCost(detail.total_cost_usd)}</div>
                  <div className="text-[11px] text-slate-500">{t(lang, 'cacheSaved')}: {fmtCost(detail.total_cache_saved_usd)}</div>
                </div>
              </div>

              {/* Context Growth & Cache Curve */}
              <div className="space-y-2">
                <div className="flex items-center justify-between text-xs">
                  <span className="inline-flex items-center gap-1.5 font-medium text-slate-400">
                    <TrendingUp className="w-3.5 h-3.5 text-indigo-400" />
                    {t(lang, 'contextCurve')}
                  </span>
                  <div className="flex items-center gap-3 text-[10px] text-slate-500">
                    <span className="flex items-center gap-1"><i className="w-2.5 h-2.5 rounded-sm bg-emerald-500 inline-block" />{lang === 'zh' ? '缓存命中读' : 'Cache Read'}</span>
                    <span className="flex items-center gap-1"><i className="w-2.5 h-2.5 rounded-sm bg-amber-400 inline-block" />{lang === 'zh' ? '缓存写入' : 'Cache Write'}</span>
                    <span className="flex items-center gap-1"><i className="w-2.5 h-2.5 rounded-sm bg-indigo-500 inline-block" />{lang === 'zh' ? '未缓存输入' : 'Uncached Input'}</span>
                  </div>
                </div>

                <div className="h-36 flex items-end gap-1.5 p-3 rounded-lg bg-slate-50 dark:bg-slate-900/70 border border-slate-200/70 dark:border-[#393b40]">
                  {turns.map((turn, idx) => {
                    const eff = turn.input_tokens + turn.cache_read_tokens + turn.cache_write_tokens;
                    const hPct = Math.max(6, (eff / maxCtx) * 100);
                    const crPct = eff > 0 ? (turn.cache_read_tokens / eff) * 100 : 0;
                    const cwPct = eff > 0 ? (turn.cache_write_tokens / eff) * 100 : 0;
                    const inPct = Math.max(0, 100 - crPct - cwPct);
                    return (
                      <button
                        key={turn.id}
                        onClick={() => onInspectRequest(turn.id)}
                        className="flex-1 min-w-[14px] h-full flex flex-col justify-end group relative"
                      >
                        <div className="w-full rounded-t overflow-hidden flex flex-col justify-end" style={{ height: `${hPct}%` }}>
                          <div className="bg-indigo-500" style={{ height: `${inPct}%` }} />
                          <div className="bg-amber-400" style={{ height: `${cwPct}%` }} />
                          <div className="bg-emerald-500" style={{ height: `${crPct}%` }} />
                        </div>
                        <div className="pointer-events-none opacity-0 group-hover:opacity-100 absolute bottom-full mb-1 left-1/2 -translate-x-1/2 z-20 whitespace-nowrap rounded bg-slate-900 text-slate-100 border border-slate-700 px-2 py-1 text-[10px] font-mono shadow-lg">
                          <div>Turn #{idx + 1} · {fmtTokens(eff)} ctx</div>
                          <div>Cache {fmtPct(turn.cache_hit_rate)} · {fmtCost(turn.cost_usd)}</div>
                        </div>
                      </button>
                    );
                  })}
                </div>
              </div>

              {/* Turns list */}
              <div className="overflow-x-auto">
                <table className="w-full text-xs">
                  <thead>
                    <tr className="text-[10px] uppercase text-slate-500 border-b border-slate-200 dark:border-[#393b40] text-left">
                      <th className="py-2 pr-2">#</th>
                      <th className="py-2 pr-2">{t(lang, 'colTime')}</th>
                      <th className="py-2 pr-2">{t(lang, 'colModelProvider')}</th>
                      <th className="py-2 pr-2 text-right">{t(lang, 'colCtx')}</th>
                      <th className="py-2 pr-2 text-right">{t(lang, 'colOut')}</th>
                      <th className="py-2 pr-2 text-right">{t(lang, 'colCache')}</th>
                      <th className="py-2 pr-2 text-right">{t(lang, 'colCost')}</th>
                      <th className="py-2 text-right"></th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-100 dark:divide-slate-800/60 font-mono text-[11px]">
                    {turns.map((turn, idx) => (
                      <tr key={turn.id} className="hover:bg-slate-50 dark:hover:bg-slate-800/40">
                        <td className="py-2 pr-2 text-slate-500">{idx + 1}</td>
                        <td className="py-2 pr-2 text-slate-500">{fmtTime(turn.created_at)}</td>
                        <td className="py-2 pr-2">
                          <div className="font-medium truncate max-w-[180px]">{turn.model_actual}</div>
                          <div className="text-[10px] text-slate-500">{turn.provider_name}</div>
                        </td>
                        <td className="py-2 pr-2 text-right">
                          {fmtTokens(turn.input_tokens)} / <span className="text-emerald-500">{fmtTokens(turn.cache_read_tokens)}</span> / {fmtTokens(turn.cache_write_tokens)}
                        </td>
                        <td className="py-2 pr-2 text-right">{fmtTokens(turn.output_tokens)}</td>
                        <td className={`py-2 pr-2 text-right ${turn.cache_hit_rate < 0.3 && idx > 0 ? 'text-rose-400 font-semibold' : 'text-emerald-500'}`}>
                          {fmtPct(turn.cache_hit_rate)}
                        </td>
                        <td className="py-2 pr-2 text-right">{fmtCost(turn.cost_usd)}</td>
                        <td className="py-2 text-right">
                          <button
                            onClick={() => onInspectRequest(turn.id)}
                            className="inline-flex items-center gap-0.5 text-indigo-400 hover:underline font-sans"
                          >
                            {t(lang, 'inspectTurn')} <ArrowRight className="w-3 h-3" />
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
};
