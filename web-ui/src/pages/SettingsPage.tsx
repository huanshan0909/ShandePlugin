import React, { useEffect, useState } from 'react';
import { Check, Copy, Download, RotateCcw, Save, ShieldCheck, Terminal } from 'lucide-react';
import { api } from '../api';
import { Lang, t } from '../i18n';
import type { AppConfig, BackupInfo, DiscoveredClient } from '../types';
import { copyToClipboard } from '../utils/clipboard';

interface Props {
  lang: Lang;
  config: AppConfig;
  privacyMask: boolean;
  refreshTick: number;
  onConfigChanged: () => void;
  onDataChanged: () => void;
}

export const SettingsPage: React.FC<Props> = ({ lang, config, privacyMask, refreshTick, onConfigChanged, onDataChanged }) => {
  const [clients, setClients] = useState<DiscoveredClient[]>([]);
  const [backups, setBackups] = useState<BackupInfo[]>([]);
  const [syncProfile, setSyncProfile] = useState(config.active_profile || 'default');
  const [directProviderId, setDirectProviderId] = useState<Record<string, string>>({});
  const [envMap, setEnvMap] = useState<Record<string, string>>({});
  const [envMode, setEnvMode] = useState<'dotenv' | 'pwsh' | 'bash'>('dotenv');
  const [copied, setCopied] = useState(false);
  const [msg, setMsg] = useState<{ text: string; isError?: boolean } | null>(null);
  const [retDays, setRetDays] = useState(config.retention_days);
  const [maxMB, setMaxMB] = useState(config.max_payload_mb);

  const setBanner = (text: string, isError = false) => setMsg({ text, isError });

  const load = async () => {
    const [d, b] = await Promise.all([api.detectClients(), api.listBackups()]);
    setClients(d.clients ?? []);
    setBackups(b.backups ?? []);
  };

  useEffect(() => { load().catch(() => {}); }, [refreshTick]);
  useEffect(() => {
    setRetDays(config.retention_days);
    setMaxMB(config.max_payload_mb);
  }, [config.retention_days, config.max_payload_mb]);

  useEffect(() => {
    api.getEnvSnippet(syncProfile).then((res) => setEnvMap(res.env ?? {})).catch(() => {});
  }, [syncProfile]);

  const handleImport = async () => {
    try {
      const res = await api.importClients();
      setBanner(res.imported.length > 0 ? `${t(lang, 'importSuccess')}${res.imported.length}` : t(lang, 'importNone'));
      onConfigChanged();
      await load();
    } catch (e: unknown) {
      setBanner(e instanceof Error ? e.message : String(e), true);
    }
  };

  const handleApply = async (client: 'claude-code' | 'codex') => {
    try {
      const res = await api.applySync(client, syncProfile);
      setBanner(`${t(lang, 'applySuccess')}${client} (${res.backup.id})`);
      await load();
    } catch (e: unknown) {
      setBanner(e instanceof Error ? e.message : String(e), true);
    }
  };

  const handleApplyDirect = async (client: 'claude-code' | 'codex', explicitPid?: string) => {
    const pid = explicitPid || directProviderId[client];
    if (!pid) return;
    try {
      const res = await api.applyDirectSync(client, pid);
      setBanner(
        lang === 'zh'
          ? `已将真实上游 URL 写入 ${client}（直连模式，原配置已备份：${res.backup.id}）`
          : `Applied direct upstream URL to ${client} (backup: ${res.backup.id})`
      );
      await load();
    } catch (e: unknown) {
      setBanner(e instanceof Error ? e.message : String(e), true);
    }
  };

  const handleScanLocal = async () => {
    try {
      const res = await api.syncLocalWatch();
      setBanner(
        lang === 'zh'
          ? `本地日志扫描完成：新增收录 ${res.ingested} 条 Codex / Claude Code 对话轮次`
          : `Local log scan complete: ingested ${res.ingested} new Codex / Claude Code turn(s)`
      );
      onDataChanged();
    } catch (e: unknown) {
      setBanner(e instanceof Error ? e.message : String(e), true);
    }
  };

  const handleRollback = async (id: string) => {
    try {
      await api.rollbackBackup(id);
      setBanner(`${t(lang, 'rollbackSuccess')}${id}`);
      await load();
    } catch (e: unknown) {
      setBanner(e instanceof Error ? e.message : String(e), true);
    }
  };

  const handleSaveRetention = async () => {
    try {
      await api.updateConfig({ retention_days: retDays, max_payload_mb: maxMB });
      onConfigChanged();
      setBanner(t(lang, 'retentionSaved'));
    } catch (e: unknown) {
      setBanner(e instanceof Error ? e.message : String(e), true);
    }
  };

  const renderEnvText = () => {
    const entries = Object.entries(envMap);
    if (envMode === 'pwsh') return entries.map(([k, v]) => `$env:${k}="${v}"`).join('\n');
    if (envMode === 'bash') return entries.map(([k, v]) => `export ${k}="${v}"`).join('\n');
    return entries.map(([k, v]) => `${k}=${v}`).join('\n');
  };

  const copyEnv = () => {
    copyToClipboard(renderEnvText());
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  };

  return (
    <div className="space-y-5 max-w-4xl">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-lg font-semibold tracking-tight">{t(lang, 'cliSyncTitle')}</h2>
        <div className="flex items-center gap-2">
          <select
            value={syncProfile}
            onChange={(e) => setSyncProfile(e.target.value)}
            className="rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 px-2.5 py-1.5 text-xs"
          >
            {config.profiles.map((p) => (
              <option key={p.slug} value={p.slug}>Profile: {p.name} ({p.slug})</option>
            ))}
          </select>
          <button
            onClick={handleImport}
            className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-white px-3 py-1.5 text-xs font-medium"
          >
            <Download className="w-3.5 h-3.5" />
            {t(lang, 'importNow')}
          </button>
        </div>
      </div>

      {msg && (
        <div
          className={`rounded-lg border px-3 py-2 text-xs flex items-center gap-2 ${
            msg.isError
              ? 'border-rose-500/30 bg-rose-500/10 text-rose-600 dark:text-rose-400'
              : 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400'
          }`}
        >
          <ShieldCheck className="w-4 h-4 shrink-0" />
          <span>{msg.text}</span>
        </div>
      )}

      {/* Zero-Invasive Local Session Watcher Banner */}
      <div className="rounded-xl border border-indigo-500/30 bg-indigo-500/5 p-3.5 flex flex-wrap items-center justify-between gap-3">
        <div className="space-y-1 max-w-2xl">
          <div className="text-xs font-semibold text-indigo-400">
            {lang === 'zh'
              ? '本地会话无感监控已自动运行（无需修改 Codex / Claude Code 的 URL）'
              : 'Zero-Invasive Local Session Watcher Active (No URL change required)'}
          </div>
          <p className="text-[11px] text-slate-500 leading-relaxed">
            {lang === 'zh'
              ? '即使 Codex 插件或 Claude Code 直连你自己的上游 URL，Shande Switch 也会自动读取 ~/.codex/sessions 与 ~/.claude/projects 日志并实时展示完整对话与 Token。只有当你需要「多通道自动 Failover 故障转移 / 负载均衡 / 跨协议转译」时，才需要点击下方的本地代理模式。'
              : 'Even when Codex or Claude Code connects directly to your own URL, Shande Switch tails ~/.codex/sessions and ~/.claude/projects in real time. Only enable Local Proxy Mode if you need multi-provider failover, load balancing, or cross-protocol translation.'}
          </p>
        </div>
        <button
          onClick={handleScanLocal}
          className="px-3 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-xs font-medium whitespace-nowrap transition"
        >
          {lang === 'zh' ? '立即扫描本地对话日志' : 'Scan Local Logs Now'}
        </button>
      </div>

      {/* Detected CLI Cards */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-3.5">
        {clients.map((c) => {
          const matchedProvs = config.providers.filter((p) =>
            c.client === 'claude-code' ? p.protocol === 'anthropic' : p.protocol === 'openai'
          );
          const selPid = directProviderId[c.client] || matchedProvs[0]?.id || '';
          return (
          <div key={c.client} className="rounded-xl border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] p-4 space-y-3">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2">
                <Terminal className="w-4 h-4 text-indigo-400" />
                <span className="font-semibold text-sm uppercase">{c.client}</span>
              </div>
              {c.exists ? (
                <span
                  className={`px-2 py-0.5 rounded-full text-[10px] font-medium ${
                    c.is_proxied
                      ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-400'
                      : 'bg-amber-500/15 text-amber-800 dark:text-amber-300'
                  }`}
                >
                  {c.is_proxied ? t(lang, 'proxiedBadge') : t(lang, 'directBadge')}
                </span>
              ) : (
                <span className="text-[11px] text-slate-500">{t(lang, 'notDetected')}</span>
              )}
            </div>
            <div className="font-mono text-[11px] text-slate-500 space-y-1">
              <div className="truncate">File: {c.config_path}</div>
              {c.base_url && <div className={`truncate ${privacyMask ? 'privacy-blur' : ''}`}>URL: {c.base_url}</div>}
              {c.api_key_masked && <div className={privacyMask ? 'privacy-blur' : ''}>Key: {c.api_key_masked}</div>}
            </div>

            {/* Option 1: Direct Switch (preserves real upstream URL) */}
            {matchedProvs.length > 0 && (
              <div className="flex items-center gap-1.5">
                <select
                  value={selPid}
                  onChange={(e) => setDirectProviderId({ ...directProviderId, [c.client]: e.target.value })}
                  className="flex-1 min-w-0 rounded-lg border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-900 px-2 py-1 text-[11px]"
                >
                  {matchedProvs.map((p) => (
                    <option key={p.id} value={p.id}>{p.name}</option>
                  ))}
                </select>
                <button
                  onClick={() => handleApplyDirect(c.client, selPid)}
                  className="px-2.5 py-1.5 rounded-lg border border-emerald-500/40 bg-emerald-500/10 hover:bg-emerald-500/20 text-emerald-700 dark:text-emerald-400 text-[11px] font-medium whitespace-nowrap transition"
                >
                  {lang === 'zh' ? '直连切换 (不改代理)' : 'Direct Switch'}
                </button>
              </div>
            )}

            {/* Option 2: Proxy Mode (non-destructive) */}
            <button
              onClick={() => handleApply(c.client)}
              className="w-full rounded-lg bg-blue-600 hover:bg-blue-700 text-white py-1.5 text-xs font-medium transition"
            >
              {lang === 'zh'
                ? `启用本地代理模式（无损追加，指向 127.0.0.1:${config.port}）`
                : `Enable Local Proxy Mode (non-destructive -> 127.0.0.1:${config.port})`}
            </button>
          </div>
          );
        })}
      </div>

      {/* Env Snippet */}
      <div className="rounded-xl border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs font-semibold">{t(lang, 'envSnippetTitle')}</span>
          <div className="flex items-center gap-2">
            <div className="inline-flex rounded-lg border border-slate-200 dark:border-slate-700 p-0.5 text-[11px]">
              {(['dotenv', 'pwsh', 'bash'] as const).map((m) => (
                <button
                  key={m}
                  onClick={() => setEnvMode(m)}
                  className={`px-2 py-0.5 rounded ${envMode === m ? 'bg-blue-600 text-white' : 'text-slate-500'}`}
                >
                  {m}
                </button>
              ))}
            </div>
            <button
              onClick={copyEnv}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-300 dark:border-slate-700 px-2.5 py-1 text-xs text-slate-700 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition"
            >
              {copied ? <Check className="w-3.5 h-3.5 text-emerald-500" /> : <Copy className="w-3.5 h-3.5" />}
              {copied ? t(lang, 'copied') : t(lang, 'copy')}
            </button>
          </div>
        </div>
        <pre className="p-3 rounded-lg bg-slate-950 text-emerald-300 text-xs font-mono overflow-x-auto">
          {renderEnvText()}
        </pre>
      </div>

      {/* Backups & Rollback */}
      <div className="rounded-xl border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] p-4 space-y-2.5">
        <h3 className="text-xs font-semibold">{t(lang, 'backupsTitle')}</h3>
        {backups.length === 0 ? (
          <p className="text-xs text-slate-500">—</p>
        ) : (
          <div className="divide-y divide-slate-100 dark:divide-slate-800/60">
            {backups.slice(0, 10).map((b) => (
              <div key={b.id} className="flex items-center justify-between py-2 text-xs">
                <div>
                  <div className="font-mono font-medium">{b.id}</div>
                  <div className="text-[11px] text-slate-500 font-mono">{b.target_path}</div>
                </div>
                <button
                  onClick={() => handleRollback(b.id)}
                  className="inline-flex items-center gap-1 rounded-md border border-slate-300 dark:border-slate-700 px-2.5 py-1 text-[11px] text-slate-700 dark:text-slate-300 hover:border-amber-500 hover:text-amber-600 dark:hover:text-amber-400"
                >
                  <RotateCcw className="w-3 h-3" />
                  {t(lang, 'rollback')}
                </button>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Retention */}
      <div className="rounded-xl border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] p-4 space-y-3">
        <h3 className="text-xs font-semibold">{t(lang, 'storagePolicy')}</h3>
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 items-end">
          <label className="space-y-1 text-xs">
            <span className="text-[11px] text-slate-500">{t(lang, 'retentionDays')}</span>
            <input
              type="number"
              min="1"
              value={retDays}
              onChange={(e) => setRetDays(Number(e.target.value))}
              className="w-full rounded-lg border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-900 px-2.5 py-1.5 font-mono"
            />
          </label>
          <label className="space-y-1 text-xs">
            <span className="text-[11px] text-slate-500">{t(lang, 'maxPayloadMB')}</span>
            <input
              type="number"
              min="50"
              value={maxMB}
              onChange={(e) => setMaxMB(Number(e.target.value))}
              className="w-full rounded-lg border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-900 px-2.5 py-1.5 font-mono"
            />
          </label>
          <button
            onClick={handleSaveRetention}
            className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white py-1.5 px-3 text-xs font-medium"
          >
            <Save className="w-3.5 h-3.5" />
            {t(lang, 'save')}
          </button>
        </div>
      </div>
    </div>
  );
};
