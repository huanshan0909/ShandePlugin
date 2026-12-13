import React, { useEffect, useState } from 'react';
import { Check, Copy, Download, RotateCcw, Save, ShieldCheck, Terminal } from 'lucide-react';
import { api } from '../api';
import { Lang, t } from '../i18n';
import type { AppConfig, BackupInfo, DiscoveredClient } from '../types';

interface Props {
  lang: Lang;
  config: AppConfig;
  privacyMask: boolean;
  onConfigChanged: () => void;
}

export const SettingsPage: React.FC<Props> = ({ lang, config, privacyMask, onConfigChanged }) => {
  const [clients, setClients] = useState<DiscoveredClient[]>([]);
  const [backups, setBackups] = useState<BackupInfo[]>([]);
  const [syncProfile, setSyncProfile] = useState(config.active_profile || 'default');
  const [envMap, setEnvMap] = useState<Record<string, string>>({});
  const [envMode, setEnvMode] = useState<'dotenv' | 'pwsh' | 'bash'>('dotenv');
  const [copied, setCopied] = useState(false);
  const [msg, setMsg] = useState('');
  const [retDays, setRetDays] = useState(config.retention_days);
  const [maxMB, setMaxMB] = useState(config.max_payload_mb);

  const load = async () => {
    const [d, b] = await Promise.all([api.detectClients(), api.listBackups()]);
    setClients(d.clients ?? []);
    setBackups(b.backups ?? []);
  };

  useEffect(() => { load().catch(() => {}); }, []);

  useEffect(() => {
    api.getEnvSnippet(syncProfile).then((res) => setEnvMap(res.env ?? {})).catch(() => {});
  }, [syncProfile]);

  const handleImport = async () => {
    const res = await api.importClients();
    setMsg(`Imported ${res.imported.length} provider(s)`);
    onConfigChanged();
    await load();
  };

  const handleApply = async (client: 'claude-code' | 'codex') => {
    const res = await api.applySync(client, syncProfile);
    setMsg(`Applied to ${client} (backup saved: ${res.backup.id})`);
    await load();
  };

  const handleRollback = async (id: string) => {
    await api.rollbackBackup(id);
    setMsg(`Restored backup ${id}`);
    await load();
  };

  const handleSaveRetention = async () => {
    await api.updateConfig({ retention_days: retDays, max_payload_mb: maxMB });
    onConfigChanged();
    setMsg('Saved retention policy');
  };

  const renderEnvText = () => {
    const entries = Object.entries(envMap);
    if (envMode === 'pwsh') return entries.map(([k, v]) => `$env:${k}="${v}"`).join('\n');
    if (envMode === 'bash') return entries.map(([k, v]) => `export ${k}="${v}"`).join('\n');
    return entries.map(([k, v]) => `${k}=${v}`).join('\n');
  };

  const copyEnv = () => {
    navigator.clipboard.writeText(renderEnvText());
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
        <div className="rounded-lg border border-emerald-500/30 bg-emerald-500/10 text-emerald-400 px-3 py-2 text-xs flex items-center gap-2">
          <ShieldCheck className="w-4 h-4 shrink-0" />
          <span>{msg}</span>
        </div>
      )}

      {/* Detected CLI Cards */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-3.5">
        {clients.map((c) => (
          <div key={c.client} className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#111723] p-4 space-y-3">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2">
                <Terminal className="w-4 h-4 text-indigo-400" />
                <span className="font-semibold text-sm uppercase">{c.client}</span>
              </div>
              {c.exists ? (
                <span
                  className={`px-2 py-0.5 rounded-full text-[10px] font-medium ${
                    c.is_proxied ? 'bg-emerald-500/15 text-emerald-400' : 'bg-amber-500/15 text-amber-400'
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
            <button
              onClick={() => handleApply(c.client)}
              className="w-full rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white py-1.5 text-xs font-medium transition"
            >
              {t(lang, 'applyProxy')} ({syncProfile})
            </button>
          </div>
        ))}
      </div>

      {/* Env Snippet */}
      <div className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#111723] p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs font-semibold">{t(lang, 'envSnippetTitle')}</span>
          <div className="flex items-center gap-2">
            <div className="inline-flex rounded-lg border border-slate-200 dark:border-slate-700 p-0.5 text-[11px]">
              {(['dotenv', 'pwsh', 'bash'] as const).map((m) => (
                <button
                  key={m}
                  onClick={() => setEnvMode(m)}
                  className={`px-2 py-0.5 rounded ${envMode === m ? 'bg-indigo-600 text-white' : 'text-slate-500'}`}
                >
                  {m}
                </button>
              ))}
            </div>
            <button
              onClick={copyEnv}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-xs hover:bg-slate-800"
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
      <div className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#111723] p-4 space-y-2.5">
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
                  className="inline-flex items-center gap-1 rounded-md border border-slate-700 px-2.5 py-1 text-[11px] hover:border-amber-400 hover:text-amber-400"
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
      <div className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#111723] p-4 space-y-3">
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
            className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white py-1.5 px-3 text-xs font-medium"
          >
            <Save className="w-3.5 h-3.5" />
            {t(lang, 'save')}
          </button>
        </div>
      </div>
    </div>
  );
};
