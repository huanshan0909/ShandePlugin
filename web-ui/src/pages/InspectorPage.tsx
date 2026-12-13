import React, { useEffect, useState } from 'react';
import {
  AlertTriangle,
  Brain,
  Check,
  ChevronDown,
  ChevronRight,
  Copy,
  RefreshCw,
  Search,
  Terminal,
  Wrench,
} from 'lucide-react';
import { api, fmtCost, fmtPct, fmtTime, fmtTokens } from '../api';
import { Lang, t } from '../i18n';
import type { AppConfig, RequestDetail, RequestRecord, TimelineItem } from '../types';
import { copyToClipboard } from '../utils/clipboard';

interface Props {
  lang: Lang;
  config: AppConfig;
  privacyMask: boolean;
  initialRequestId?: string;
  refreshTick: number;
}

export const InspectorPage: React.FC<Props> = ({ lang, config, privacyMask, initialRequestId, refreshTick }) => {
  const [items, setItems] = useState<RequestRecord[]>([]);
  const [selectedId, setSelectedId] = useState(initialRequestId || '');
  const [detail, setDetail] = useState<RequestDetail | null>(null);
  const [search, setSearch] = useState('');
  const [profile, setProfile] = useState('');
  const [statusOnly, setStatusOnly] = useState('');
  const [tab, setTab] = useState<'timeline' | 'raw_req' | 'raw_resp'>('timeline');
  const [copied, setCopied] = useState(false);

  const loadList = async () => {
    const res = await api.listRequests({ profile, status: statusOnly, q: search, limit: 80 });
    const list = res.items ?? [];
    setItems(list);
    // Preserve explicit selectedId (e.g. deep-linked from SessionsPage even if older than top 80)
    if (!selectedId && list.length > 0) {
      setSelectedId(list[0].id);
    }
  };

  useEffect(() => {
    if (initialRequestId) setSelectedId(initialRequestId);
  }, [initialRequestId]);

  useEffect(() => {
    loadList().catch(() => {});
  }, [profile, statusOnly, search, refreshTick]);

  useEffect(() => {
    if (!selectedId) {
      setDetail(null);
      return;
    }
    let active = true;
    api.getRequestDetail(selectedId).then((d) => {
      if (active) setDetail(d);
    }).catch(() => {});
    return () => { active = false; };
  }, [selectedId]);

  const copyRaw = (txt: string) => {
    copyToClipboard(txt);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  };

  const prettyJSON = (s: string) => {
    try {
      return JSON.stringify(JSON.parse(s), null, 2);
    } catch {
      return s;
    }
  };

  return (
    <div className="space-y-3">
      {/* Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm sm:text-base font-semibold tracking-tight">{t(lang, 'inspectorTitle')}</h2>
        <div className="flex flex-wrap items-center gap-1.5 w-full sm:w-auto">
          <div className="relative flex-1 min-w-[140px] sm:flex-none">
            <Search className="w-3.5 h-3.5 text-slate-400 absolute left-2.5 top-1/2 -translate-y-1/2" />
            <input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t(lang, 'searchPlaceholder')}
              className="pl-8 pr-2.5 py-1.5 rounded-lg border border-slate-200 dark:border-[#393b40] bg-white dark:bg-slate-900 text-xs w-full sm:w-48"
            />
          </div>
          <select
            value={profile}
            onChange={(e) => setProfile(e.target.value)}
            className="rounded-lg border border-slate-200 dark:border-[#393b40] bg-white dark:bg-slate-900 px-2 py-1.5 text-xs"
          >
            <option value="">{t(lang, 'allProfiles')}</option>
            {config.profiles.map((p) => (
              <option key={p.slug} value={p.slug}>{p.name}</option>
            ))}
          </select>
          <select
            value={statusOnly}
            onChange={(e) => setStatusOnly(e.target.value)}
            className="rounded-lg border border-slate-200 dark:border-[#393b40] bg-white dark:bg-slate-900 px-2 py-1.5 text-xs"
          >
            <option value="">{t(lang, 'statusAll')}</option>
            <option value="ok">{t(lang, 'statusOk')}</option>
            <option value="error">{t(lang, 'statusErr')}</option>
          </select>
          <button
            onClick={() => loadList()}
            className="p-1.5 rounded-lg border border-slate-200 dark:border-[#393b40] hover:bg-slate-100 dark:hover:bg-slate-800"
          >
            <RefreshCw className="w-3.5 h-3.5" />
          </button>
        </div>
      </div>

      {/* Split DevTools Panes */}
      <div className="grid grid-cols-1 xl:grid-cols-[380px,minmax(0,1fr)] gap-3.5 items-start">
        {/* Left: Request Stream */}
        <div className="rounded-xl border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] overflow-hidden min-w-0">
          <div className="divide-y divide-slate-100 dark:divide-slate-800/70 max-h-[72vh] overflow-y-auto">
            {items.length === 0 ? (
              <div className="p-8 text-center text-xs text-slate-500">{t(lang, 'noDataYet')}</div>
            ) : (
              items.map((r) => {
                const isSel = r.id === selectedId;
                const isErr = r.status_code >= 400 || r.status_code === 0;
                return (
                  <button
                    key={r.id}
                    onClick={() => setSelectedId(r.id)}
                    className={`w-full text-left px-3 py-2.5 space-y-1 transition ${
                      isSel ? 'bg-indigo-500/12 border-l-2 border-l-indigo-500' : 'hover:bg-slate-50 dark:hover:bg-slate-800/40'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex items-center gap-1.5 min-w-0">
                        <span
                          className={`px-1.5 py-0.5 rounded font-mono text-[10px] font-semibold ${
                            isErr ? 'bg-rose-500/15 text-rose-500' : 'bg-emerald-500/15 text-emerald-500'
                          }`}
                        >
                          {r.status_code || 'ERR'}
                        </span>
                        <span className="font-mono text-xs font-medium truncate">{r.model_actual || r.model_requested}</span>
                        {r.translated && (
                          <span className="px-1 rounded bg-purple-500/15 text-purple-400 text-[9px] shrink-0">
                            {t(lang, 'translatedBadge')}
                          </span>
                        )}
                      </div>
                      <span className="font-mono text-[11px] font-semibold text-emerald-500 shrink-0">
                        {fmtCost(r.cost_usd)}
                      </span>
                    </div>

                    <div className="flex items-center justify-between text-[10px] font-mono text-slate-500">
                      <span className="truncate">
                        {r.provider_name || '—'} · {r.client_type} · /{r.profile_slug}
                      </span>
                      <span className="shrink-0">{fmtTime(r.created_at)}</span>
                    </div>

                    <div className="flex items-center justify-between text-[10px] font-mono text-slate-500">
                      <span>
                        In {fmtTokens(r.input_tokens)} · Out {fmtTokens(r.output_tokens)}
                        {r.cache_read_tokens > 0 && (
                          <span className="text-emerald-500 ml-1">· Cache {fmtPct(r.cache_hit_rate)}</span>
                        )}
                      </span>
                      <span>{r.ttft_ms}ms / {r.duration_ms}ms</span>
                    </div>
                  </button>
                );
              })
            )}
          </div>
        </div>

        {/* Right: Deep Token & Payload Detail */}
        <div className="rounded-xl border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] p-4 space-y-4 min-h-[60vh] min-w-0 overflow-hidden">
          {!detail ? (
            <div className="h-96 flex items-center justify-center text-xs text-slate-500 text-center px-6">
              {t(lang, 'selectRequestHint')}
            </div>
          ) : (
            <>
              {/* Summary Header */}
              <div className="flex flex-wrap items-start justify-between gap-3 border-b border-slate-100 dark:border-[#393b40] pb-3">
                <div className="space-y-1">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="font-mono text-sm font-bold">{detail.model_actual || detail.model_requested}</span>
                    {detail.model_requested && detail.model_requested !== detail.model_actual && (
                      <span className="text-[11px] font-mono text-slate-500">(req: {detail.model_requested})</span>
                    )}
                    <span className="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 font-mono text-[10px]">
                      {detail.endpoint}
                    </span>
                    {detail.translated && (
                      <span className="px-1.5 py-0.5 rounded bg-purple-500/15 text-purple-400 text-[10px]">
                        {detail.protocol_in} → {detail.protocol_out}
                      </span>
                    )}
                  </div>
                  <div className="text-[11px] font-mono text-slate-600 dark:text-slate-400 flex flex-wrap gap-3">
                    <span>{lang === 'zh' ? '渠道：' : 'Provider: '}<b className="text-slate-900 dark:text-slate-200">{detail.provider_name}</b></span>
                    <span>TTFT: <b className="text-slate-800 dark:text-slate-200">{detail.ttft_ms}ms</b></span>
                    <span>{lang === 'zh' ? '耗时：' : 'Total: '}<b className="text-slate-800 dark:text-slate-200">{detail.duration_ms}ms</b></span>
                    {detail.tps > 0 && <span>{lang === 'zh' ? '速度：' : 'Speed: '}<b className="text-slate-800 dark:text-slate-200">{detail.tps.toFixed(1)} tok/s</b></span>}
                  </div>
                </div>
                <div className="text-right font-mono shrink-0">
                  <div className="text-base font-bold text-emerald-600 dark:text-emerald-400">{fmtCost(detail.cost_usd)}</div>
                  {detail.cache_saved_usd > 0 && (
                    <div className="text-[10px] text-emerald-600 dark:text-emerald-400">
                      {lang === 'zh' ? `缓存节省 ${fmtCost(detail.cache_saved_usd)}` : `Saved ${fmtCost(detail.cache_saved_usd)}`}
                    </div>
                  )}
                </div>
              </div>

              {/* Failover Trace Banner */}
              {detail.failover_trace && detail.failover_trace.length > 0 && (
                <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 p-2.5 text-xs space-y-1">
                  <div className="flex items-center gap-1.5 font-semibold text-amber-700 dark:text-amber-400">
                    <AlertTriangle className="w-3.5 h-3.5" />
                    {t(lang, 'failoverHappened')} ({detail.failover_trace.length} {t(lang, 'retries')})
                  </div>
                  {detail.failover_trace.map((att, i) => (
                    <div key={i} className="font-mono text-[11px] text-amber-900 dark:text-amber-200/90">
                      #{i + 1} {att.provider_name} → HTTP {att.status_code || 'NET'} ({att.duration_ms}ms) {att.error?.slice(0, 120)}
                    </div>
                  ))}
                </div>
              )}

              {/* Token Metrics Pills */}
              <div className="grid grid-cols-2 sm:grid-cols-5 gap-2 font-mono text-xs">
                <MetricPill label={t(lang, 'metricInput')} value={fmtTokens(detail.input_tokens)} color="text-indigo-400" />
                <MetricPill label={t(lang, 'metricCacheRead')} value={fmtTokens(detail.cache_read_tokens)} sub={fmtPct(detail.cache_hit_rate)} color="text-emerald-400" />
                <MetricPill label={t(lang, 'metricCacheWrite')} value={fmtTokens(detail.cache_write_tokens)} color="text-amber-400" />
                <MetricPill label={t(lang, 'metricOutput')} value={fmtTokens(detail.output_tokens)} color="text-sky-400" />
                <MetricPill label={t(lang, 'metricThinking')} value={fmtTokens(detail.reasoning_tokens)} color="text-purple-400" />
              </div>

              {/* Context Anatomy Stacked Bar */}
              <ContextAnatomyBar detail={detail} lang={lang} />

              {/* Sub-tabs */}
              <div className="flex items-center justify-between border-b border-slate-200 dark:border-[#393b40]">
                <div className="flex gap-1">
                  {[
                    { id: 'timeline', label: t(lang, 'tabTimeline') },
                    { id: 'raw_req', label: t(lang, 'tabRawReq') },
                    { id: 'raw_resp', label: t(lang, 'tabRawResp') },
                  ].map((x) => (
                    <button
                      key={x.id}
                      onClick={() => setTab(x.id as typeof tab)}
                      className={`px-3 py-2 text-xs font-medium border-b-2 transition ${
                        tab === x.id
                          ? 'border-blue-600 text-blue-600 dark:border-blue-400 dark:text-blue-400'
                          : 'border-transparent text-slate-500 hover:text-slate-900 dark:hover:text-slate-200'
                      }`}
                    >
                      {x.label}
                    </button>
                  ))}
                </div>
                {tab !== 'timeline' && detail.payload && (
                  <button
                    onClick={() =>
                      copyRaw(
                        tab === 'raw_req'
                          ? prettyJSON(detail.payload!.request_body)
                          : detail.payload!.response_body
                      )
                    }
                    className="inline-flex items-center gap-1 text-[11px] text-slate-400 hover:text-indigo-400 pb-1"
                  >
                    {copied ? <Check className="w-3.5 h-3.5 text-emerald-500" /> : <Copy className="w-3.5 h-3.5" />}
                    {copied ? t(lang, 'copied') : t(lang, 'copy')}
                  </button>
                )}
              </div>

              {/* Tab Content */}
              {!detail.payload ? (
                <div className="py-10 text-center text-xs text-slate-500">
                  {t(lang, 'payloadUnavailable')}
                </div>
              ) : tab === 'timeline' ? (
                <div className="space-y-2 max-h-[55vh] overflow-y-auto pr-1">
                  {(detail.payload.timeline ?? []).map((item, idx) => (
                    <TimelineCard key={idx} item={item} privacyMask={privacyMask} />
                  ))}
                </div>
              ) : tab === 'raw_req' ? (
                <div className="space-y-2 max-h-[55vh] overflow-y-auto">
                  <div className="text-[11px] font-mono text-slate-500">Headers</div>
                  <pre className={`p-3 rounded-lg bg-slate-950 text-slate-300 text-[11px] font-mono overflow-x-auto ${privacyMask ? 'privacy-blur' : ''}`}>
                    {JSON.stringify(detail.payload.request_headers, null, 2)}
                  </pre>
                  <div className="text-[11px] font-mono text-slate-500">Body</div>
                  <pre className="p-3 rounded-lg bg-slate-950 text-slate-200 text-[11px] font-mono overflow-x-auto whitespace-pre-wrap break-all">
                    {prettyJSON(detail.payload.request_body)}
                  </pre>
                </div>
              ) : (
                <div className="space-y-2 max-h-[55vh] overflow-y-auto">
                  <div className="text-[11px] font-mono text-slate-500">Headers</div>
                  <pre className="p-3 rounded-lg bg-slate-950 text-slate-300 text-[11px] font-mono overflow-x-auto">
                    {JSON.stringify(detail.payload.response_headers, null, 2)}
                  </pre>
                  <div className="text-[11px] font-mono text-slate-500">Body (SSE / JSON)</div>
                  <pre className="p-3 rounded-lg bg-slate-950 text-slate-200 text-[11px] font-mono overflow-x-auto whitespace-pre-wrap break-all">
                    {prettyJSON(detail.payload.response_body)}
                  </pre>
                </div>
              )}
            </>
          )}
        </div>
      </div>
    </div>
  );
};

const MetricPill: React.FC<{ label: string; value: string; sub?: string; color: string }> = ({ label, value, sub, color }) => (
  <div className="rounded-lg bg-slate-50 dark:bg-slate-900/80 border border-slate-200/70 dark:border-[#393b40] px-2.5 py-2">
    <div className="text-[10px] font-sans text-slate-500">{label}</div>
    <div className={`text-sm font-bold ${color}`}>
      {value} {sub && <span className="text-[10px] font-normal opacity-80">({sub})</span>}
    </div>
  </div>
);

const ContextAnatomyBar: React.FC<{ detail: RequestDetail; lang: Lang }> = ({ detail, lang }) => {
  const parts = [
    { key: 'sys', label: t(lang, 'ctxSystem'), val: detail.ctx_system_tokens, color: 'bg-sky-500' },
    { key: 'tools', label: t(lang, 'ctxTools'), val: detail.ctx_tools_tokens, color: 'bg-amber-500' },
    { key: 'hist', label: t(lang, 'ctxHistory'), val: detail.ctx_history_tokens, color: 'bg-indigo-500' },
    { key: 'cur', label: t(lang, 'ctxCurrent'), val: detail.ctx_current_tokens, color: 'bg-emerald-500' },
  ];
  const rawSum = parts.reduce((acc, p) => acc + p.val, 0);
  const sum = Math.max(1, rawSum);

  return (
    <div className="space-y-2 rounded-lg bg-slate-50 dark:bg-slate-900/60 border border-slate-200/70 dark:border-[#393b40] p-3 min-w-0">
      <div className="flex items-center justify-between text-[11px]">
        <span className="font-medium text-slate-600 dark:text-slate-400">{t(lang, 'contextAnatomy')}</span>
        <span className="font-mono text-slate-700 dark:text-slate-300 font-medium">
          {lang === 'zh' ? '总上下文：' : 'Total Ctx: '}{fmtTokens(rawSum)}
        </span>
      </div>
      <div className="h-3 w-full rounded-full overflow-hidden flex bg-slate-200 dark:bg-slate-800">
        {parts.map((p) =>
          p.val > 0 ? (
            <div
              key={p.key}
              className={`${p.color} h-full transition-all`}
              style={{ width: `${(p.val / sum) * 100}%` }}
              title={`${p.label}: ${fmtTokens(p.val)} (${((p.val / sum) * 100).toFixed(1)}%)`}
            />
          ) : null
        )}
      </div>
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-[11px] font-mono">
        {parts.map((p) => (
          <span key={p.key} className="inline-flex items-center gap-1.5 text-slate-600 dark:text-slate-400">
            <i className={`w-2 h-2 rounded-full ${p.color}`} />
            <span className="font-sans">{p.label}:</span>
            <b className="text-slate-900 dark:text-slate-100">{fmtTokens(p.val)}</b>
            <span className="text-slate-500">({((p.val / sum) * 100).toFixed(0)}%)</span>
          </span>
        ))}
      </div>
    </div>
  );
};

const TimelineCard: React.FC<{ item: TimelineItem; privacyMask: boolean }> = ({ item, privacyMask }) => {
  const defaultCollapsed = item.role === 'tools' || item.role === 'system' || item.content.length > 900;
  const [open, setOpen] = useState(!defaultCollapsed);

  const badgeStyles: Record<string, string> = {
    system: 'bg-sky-500/15 text-sky-400 border-sky-500/20',
    tools: 'bg-amber-500/15 text-amber-400 border-amber-500/20',
    user: 'bg-emerald-500/15 text-emerald-400 border-emerald-500/20',
    assistant: 'bg-indigo-500/15 text-indigo-400 border-indigo-500/20',
    thinking: 'bg-purple-500/15 text-purple-400 border-purple-500/20',
    tool_use: 'bg-orange-500/15 text-orange-400 border-orange-500/20',
    tool_result: 'bg-slate-500/15 text-slate-400 border-slate-500/20',
  };

  return (
    <div className="rounded-lg border border-slate-200 dark:border-[#393b40]/80 bg-slate-50/70 dark:bg-slate-900/50 overflow-hidden min-w-0">
      <button
        onClick={() => setOpen(!open)}
        className="w-full flex items-center justify-between gap-2 px-3 py-2 text-left hover:bg-slate-100/70 dark:hover:bg-slate-800/40 min-w-0"
      >
        <div className="flex items-center gap-2 min-w-0">
          {open ? <ChevronDown className="w-3.5 h-3.5 text-slate-500 shrink-0" /> : <ChevronRight className="w-3.5 h-3.5 text-slate-500 shrink-0" />}
          <span className={`px-1.5 py-0.5 rounded border text-[10px] font-mono uppercase font-semibold inline-flex items-center gap-1 ${badgeStyles[item.role] ?? badgeStyles.tool_result}`}>
            {item.role === 'thinking' && <Brain className="w-2.5 h-2.5" />}
            {(item.role === 'tool_use' || item.role === 'tools') && <Wrench className="w-2.5 h-2.5" />}
            {item.role === 'tool_result' && <Terminal className="w-2.5 h-2.5" />}
            {item.role}
          </span>
          {item.name && <span className="font-mono text-xs font-medium text-slate-800 dark:text-slate-200 truncate">{item.name}</span>}
          {!open && (
            <span className="text-[11px] text-slate-500 truncate">
              {item.content.slice(0, 100).replace(/\s+/g, ' ')}
            </span>
          )}
        </div>
        <div className="flex items-center gap-2 shrink-0 font-mono text-[10px] text-slate-500">
          <span className={item.source === 'response' ? 'text-indigo-400' : ''}>{item.source}</span>
          <span>~{fmtTokens(item.est_tokens)} tok</span>
        </div>
      </button>
      {open && (
        <pre className={`px-3 pb-3 pt-1 text-xs font-mono whitespace-pre-wrap break-words text-slate-700 dark:text-slate-300 border-t border-slate-200/60 dark:border-[#393b40]/60 max-h-96 overflow-y-auto ${privacyMask && item.role === 'system' ? 'privacy-blur' : ''}`}>
          {item.content}
        </pre>
      )}
    </div>
  );
};
