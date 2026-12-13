import React, { useEffect, useState } from 'react';
import { CheckCircle2, Download, Edit3, Gauge, Plus, Power, Trash2, X, XCircle } from 'lucide-react';
import { api } from '../api';
import { Lang, t } from '../i18n';
import type { AuthStyle, Protocol, Provider } from '../types';

interface Props {
  lang: Lang;
  privacyMask: boolean;
  refreshTick: number;
  onConfigChanged: () => void;
}

const emptyProvider = (): Partial<Provider> => ({
  name: '',
  protocol: 'anthropic',
  base_url: 'https://api.anthropic.com',
  api_key: '',
  auth_style: 'x-api-key',
  custom_auth_header: '',
  enabled: true,
  priority: 10,
  weight: 1,
  price_multiplier: 1.0,
  currency: 'USD',
  daily_budget_usd: 0,
  timeout_sec: 180,
  notes: '',
});

const PRESETS: Array<{ label: string; patch: Partial<Provider> }> = [
  { label: 'Anthropic', patch: { name: 'Anthropic Relay', protocol: 'anthropic', base_url: 'https://api.anthropic.com', auth_style: 'x-api-key', price_multiplier: 1.0 } },
  { label: 'OpenAI / Codex', patch: { name: 'OpenAI / Codex', protocol: 'openai', base_url: 'https://api.openai.com/v1', auth_style: 'bearer', price_multiplier: 1.0 } },
  { label: 'DeepSeek', patch: { name: 'DeepSeek', protocol: 'openai', base_url: 'https://api.deepseek.com/v1', auth_style: 'bearer', price_multiplier: 1.0 } },
  { label: 'OpenRouter', patch: { name: 'OpenRouter', protocol: 'openai', base_url: 'https://openrouter.ai/api/v1', auth_style: 'bearer', price_multiplier: 1.0 } },
];

export const ProvidersPage: React.FC<Props> = ({ lang, privacyMask, refreshTick, onConfigChanged }) => {
  const [providers, setProviders] = useState<Provider[]>([]);
  const [cooldowns, setCooldowns] = useState<Record<string, string>>({});
  const [editing, setEditing] = useState<Partial<Provider> | null>(null);
  const [testing, setTesting] = useState<Record<string, { loading?: boolean; ok?: boolean; ms?: number; msg?: string }>>({});
  const [confirmDeleteId, setConfirmDeleteId] = useState<string>('');
  const [saving, setSaving] = useState(false);
  const [importing, setImporting] = useState(false);
  const [toast, setToast] = useState<{ msg: string; isError?: boolean } | null>(null);
  const [error, setError] = useState('');

  const showToast = (msg: string, isError = false) => {
    setToast({ msg, isError });
    setTimeout(() => setToast(null), 2800);
  };

  const load = async () => {
    const res = await api.listProviders();
    setProviders(res.providers ?? []);
    setCooldowns(res.cooldowns ?? {});
  };

  useEffect(() => { load().catch(() => {}); }, [refreshTick]);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editing || saving) return;
    setError('');
    setSaving(true);
    try {
      if (editing.id) {
        await api.updateProvider(editing.id, editing);
      } else {
        await api.createProvider(editing);
      }
      setEditing(null);
      await load();
      onConfigChanged();
      showToast(t(lang, 'saved'));
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  const handleImport = async () => {
    setImporting(true);
    try {
      const res = await api.importClients();
      await load();
      onConfigChanged();
      showToast(res.imported.length > 0 ? `${t(lang, 'importSuccess')}${res.imported.length}` : t(lang, 'importNone'));
    } catch (err: unknown) {
      showToast(err instanceof Error ? err.message : String(err), true);
    } finally {
      setImporting(false);
    }
  };

  const handleToggle = async (p: Provider) => {
    try {
      await api.updateProvider(p.id, { ...p, enabled: !p.enabled });
      await load();
      onConfigChanged();
      showToast(!p.enabled ? t(lang, 'enabled') : t(lang, 'disabled'));
    } catch (err: unknown) {
      showToast(err instanceof Error ? err.message : String(err), true);
    }
  };

  const handleDelete = async (p: Provider) => {
    if (confirmDeleteId !== p.id) {
      setConfirmDeleteId(p.id);
      setTimeout(() => setConfirmDeleteId((cur) => (cur === p.id ? '' : cur)), 8000);
      return;
    }
    setConfirmDeleteId('');
    try {
      await api.deleteProvider(p.id);
      await load();
      onConfigChanged();
      showToast(`${t(lang, 'delete')}: ${p.name}`);
    } catch (err: unknown) {
      showToast(err instanceof Error ? err.message : String(err), true);
    }
  };

  const handleTest = async (p: Provider) => {
    setTesting((prev) => ({ ...prev, [p.id]: { loading: true } }));
    try {
      const res = await api.testProvider(p.id);
      setTesting((prev) => ({
        ...prev,
        [p.id]: {
          loading: false,
          ok: res.ok,
          ms: res.latency_ms,
          msg: res.error || `HTTP ${res.status_code}`,
        },
      }));
      await load();
    } catch (err: unknown) {
      setTesting((prev) => ({ ...prev, [p.id]: { loading: false, ok: false, msg: String(err) } }));
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2 min-w-0">
          <h2 className="text-sm sm:text-base font-semibold tracking-tight truncate">{t(lang, 'navProviders')}</h2>
          {toast && (
            <span
              className={`px-2 py-0.5 rounded text-[11px] whitespace-nowrap ${
                toast.isError
                  ? 'bg-rose-500/15 text-rose-600 dark:text-rose-400'
                  : 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-400'
              }`}
            >
              {toast.msg}
            </span>
          )}
        </div>
        <button
          onClick={() => setEditing(emptyProvider())}
          className="inline-flex items-center gap-1 rounded-lg bg-blue-600 hover:bg-blue-700 text-white px-2.5 py-1.5 text-xs font-medium whitespace-nowrap shrink-0 shadow-sm transition"
        >
          <Plus className="w-3.5 h-3.5 shrink-0" />
          {t(lang, 'addProvider')}
        </button>
      </div>

      {providers.length === 0 ? (
        <div className="rounded-xl border border-dashed border-slate-300 dark:border-[#393b40] p-8 text-center space-y-3">
          <div className="text-xs text-slate-500">{t(lang, 'quickStartDesc')}</div>
          <div className="flex items-center justify-center gap-2">
            <button
              onClick={handleImport}
              disabled={importing}
              className="inline-flex items-center gap-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-white px-3 py-1.5 text-xs font-medium"
            >
              <Download className="w-3.5 h-3.5" />
              {t(lang, 'importNow')}
            </button>
            <button
              onClick={() => setEditing(emptyProvider())}
              className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white px-3 py-1.5 text-xs font-medium"
            >
              <Plus className="w-3.5 h-3.5" />
              {t(lang, 'addProvider')}
            </button>
          </div>
        </div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
          {providers.map((p) => {
            const test = testing[p.id];
            const isCooling = Boolean(cooldowns[p.id]);
            return (
              <div
                key={p.id}
                className={`rounded-xl border bg-white dark:bg-[#2b2d30] p-3 sm:p-4 space-y-2.5 transition min-w-0 ${
                  p.enabled
                    ? 'border-slate-200/80 dark:border-[#393b40]/90 hover:border-slate-300 dark:hover:border-slate-700'
                    : 'border-slate-200/60 dark:border-[#393b40]/40 opacity-60'
                }`}
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2 flex-wrap">
                      <span className="font-semibold text-sm truncate">{p.name}</span>
                      <span
                        className={`px-1.5 py-0.5 rounded text-[10px] font-mono uppercase font-semibold ${
                          p.protocol === 'anthropic'
                            ? 'bg-orange-500/15 text-orange-400'
                            : 'bg-emerald-500/15 text-emerald-400'
                        }`}
                      >
                        {p.protocol}
                      </span>
                      {p.price_multiplier !== 1 && (
                        <span className="px-1.5 py-0.5 rounded bg-indigo-500/15 text-indigo-400 text-[10px] font-mono">
                          {p.price_multiplier}x
                        </span>
                      )}
                      {isCooling && (
                        <span className="px-1.5 py-0.5 rounded bg-rose-500/15 text-rose-400 text-[10px]">
                          {t(lang, 'coolingDown')}
                        </span>
                      )}
                    </div>
                    <div className={`text-xs font-mono text-slate-500 truncate mt-1 ${privacyMask ? 'privacy-blur' : ''}`}>
                      {p.base_url}
                    </div>
                  </div>
                  <button
                    onClick={() => handleToggle(p)}
                    title={p.enabled ? t(lang, 'enabled') : t(lang, 'disabled')}
                    className={`p-1.5 rounded-lg border transition ${
                      p.enabled
                        ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400'
                        : 'border-slate-300 dark:border-slate-700 text-slate-500'
                    }`}
                  >
                    <Power className="w-3.5 h-3.5" />
                  </button>
                </div>

                <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-slate-500 font-mono">
                  <span className={privacyMask ? 'privacy-blur' : ''}>Key: {p.api_key || '—'}</span>
                  <span>Auth: {p.auth_style}</span>
                  <span>P{p.priority} · W{p.weight}</span>
                </div>

                {p.notes && <div className="text-xs text-slate-500">{p.notes}</div>}

                <div className="flex items-center justify-between pt-2 border-t border-slate-100 dark:border-[#393b40]/60">
                  <div className="flex items-center gap-2 text-xs">
                    <button
                      onClick={() => handleTest(p)}
                      disabled={test?.loading}
                      className="inline-flex items-center gap-1 rounded-md border border-slate-200 dark:border-slate-700 px-2 py-1 text-[11px] whitespace-nowrap shrink-0 hover:bg-slate-100 dark:hover:bg-slate-800 transition"
                    >
                      <Gauge className="w-3 h-3 shrink-0" />
                      {test?.loading ? '...' : t(lang, 'testLatency')}
                    </button>
                    {test && !test.loading && (
                      <span className={`inline-flex items-center gap-1 text-[11px] font-mono ${test.ok ? 'text-emerald-500' : 'text-rose-500'}`}>
                        {test.ok ? <CheckCircle2 className="w-3.5 h-3.5" /> : <XCircle className="w-3.5 h-3.5" />}
                        {test.ms}ms ({test.msg})
                      </span>
                    )}
                  </div>
                  <div className="flex items-center gap-1">
                    <button
                      onClick={() => setEditing({ ...p, api_key: '' })}
                      title={t(lang, 'edit')}
                      className="p-1.5 rounded-md hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-500 hover:text-slate-900 dark:hover:text-slate-200"
                    >
                      <Edit3 className="w-3.5 h-3.5" />
                    </button>
                    <button
                      onClick={() => handleDelete(p)}
                      title={confirmDeleteId === p.id ? (lang === 'zh' ? '再点一次确认删除' : 'Click again to confirm') : t(lang, 'delete')}
                      className={`px-2 py-1 rounded-md text-[11px] whitespace-nowrap transition ${
                        confirmDeleteId === p.id
                          ? 'bg-rose-600 text-white font-medium'
                          : 'hover:bg-rose-500/10 text-slate-500 hover:text-rose-500'
                      }`}
                    >
                      {confirmDeleteId === p.id ? (lang === 'zh' ? '确认删除?' : 'Confirm?') : <Trash2 className="w-3.5 h-3.5" />}
                    </button>
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}

      {/* Modal Editor */}
      {editing && (
        <div className="fixed inset-0 z-50 bg-black/60 backdrop-blur-sm flex items-center justify-center p-4">
          <form
            onSubmit={handleSave}
            className="w-full max-w-lg rounded-2xl border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] p-5 space-y-3.5 shadow-2xl max-h-[90vh] overflow-y-auto"
          >
            <div className="flex items-center justify-between">
              <h3 className="font-semibold text-sm">{editing.id ? t(lang, 'edit') : t(lang, 'addProvider')}</h3>
              <button type="button" onClick={() => setEditing(null)} className="text-slate-500 hover:text-slate-900 dark:hover:text-slate-200">
                <X className="w-4 h-4" />
              </button>
            </div>

            {!editing.id && (
              <div className="space-y-1.5">
                <span className="text-[11px] font-medium text-slate-500">{t(lang, 'quickPresets')}</span>
                <div className="flex flex-wrap gap-1.5">
                  {PRESETS.map((pr) => (
                    <button
                      key={pr.label}
                      type="button"
                      onClick={() => setEditing({ ...editing, ...pr.patch })}
                      className="px-2.5 py-1 rounded-lg border border-slate-200 dark:border-slate-700/80 bg-slate-50 dark:bg-slate-900 hover:border-indigo-500/60 hover:text-indigo-400 text-[11px] transition"
                    >
                      {pr.label}
                    </button>
                  ))}
                </div>
              </div>
            )}

            {error && <div className="text-xs text-rose-500 bg-rose-500/10 rounded-lg px-3 py-2">{error}</div>}

            <div className="grid grid-cols-2 gap-3">
              <Field label={t(lang, 'providerName')}>
                <input
                  required
                  value={editing.name ?? ''}
                  onChange={(e) => setEditing({ ...editing, name: e.target.value })}
                  placeholder="Claude Relay A"
                  className={inputCls}
                />
              </Field>
              <Field label={t(lang, 'protocol')}>
                <select
                  value={editing.protocol ?? 'anthropic'}
                  onChange={(e) => {
                    const proto = e.target.value as Protocol;
                    setEditing({
                      ...editing,
                      protocol: proto,
                      auth_style: proto === 'anthropic' ? 'x-api-key' : 'bearer',
                    });
                  }}
                  className={inputCls}
                >
                  <option value="anthropic">Anthropic (/v1/messages)</option>
                  <option value="openai">OpenAI / Codex (/v1/chat & /responses)</option>
                </select>
              </Field>
            </div>

            <Field label={t(lang, 'baseUrl')}>
              <input
                required
                value={editing.base_url ?? ''}
                onChange={(e) => setEditing({ ...editing, base_url: e.target.value })}
                placeholder="https://relay.example.com 或 https://relay.example.com/v1"
                className={`${inputCls} font-mono`}
              />
            </Field>

            <div className="grid grid-cols-2 gap-3">
              <Field label={t(lang, 'apiKey')}>
                <input
                  type="password"
                  value={editing.api_key ?? ''}
                  onChange={(e) => setEditing({ ...editing, api_key: e.target.value })}
                  placeholder={editing.id ? t(lang, 'apiKeyUnchanged') : 'sk-...'}
                  className={`${inputCls} font-mono`}
                />
              </Field>
              <Field label={t(lang, 'authStyle')}>
                <select
                  value={editing.auth_style ?? 'x-api-key'}
                  onChange={(e) => setEditing({ ...editing, auth_style: e.target.value as AuthStyle })}
                  className={inputCls}
                >
                  <option value="x-api-key">x-api-key (Anthropic)</option>
                  <option value="bearer">Authorization: Bearer</option>
                  <option value="custom">Custom Header</option>
                </select>
              </Field>
            </div>

            {editing.auth_style === 'custom' && (
              <Field label={t(lang, 'customAuthHeader')}>
                <input
                  value={editing.custom_auth_header ?? ''}
                  onChange={(e) => setEditing({ ...editing, custom_auth_header: e.target.value })}
                  placeholder="X-Relay-Token"
                  className={`${inputCls} font-mono`}
                />
              </Field>
            )}

            <div className="grid grid-cols-3 gap-3">
              <Field label={t(lang, 'priceMultiplier')}>
                <input
                  type="number"
                  step="any"
                  min="0"
                  value={editing.price_multiplier ?? 1}
                  onChange={(e) => setEditing({ ...editing, price_multiplier: Number(e.target.value) })}
                  className={`${inputCls} font-mono`}
                />
              </Field>
              <Field label={t(lang, 'priority')}>
                <input
                  type="number"
                  value={editing.priority ?? 10}
                  onChange={(e) => setEditing({ ...editing, priority: Number(e.target.value) })}
                  className={`${inputCls} font-mono`}
                />
              </Field>
              <Field label={t(lang, 'weight')}>
                <input
                  type="number"
                  min="1"
                  max="20"
                  value={editing.weight ?? 1}
                  onChange={(e) => setEditing({ ...editing, weight: Number(e.target.value) })}
                  className={`${inputCls} font-mono`}
                />
              </Field>
            </div>

            <Field label={t(lang, 'notes')}>
              <input
                value={editing.notes ?? ''}
                onChange={(e) => setEditing({ ...editing, notes: e.target.value })}
                className={inputCls}
              />
            </Field>

            <div className="flex justify-end gap-2 pt-2">
              <button
                type="button"
                onClick={() => setEditing(null)}
                className="px-3.5 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 text-xs"
              >
                {t(lang, 'cancel')}
              </button>
              <button
                type="submit"
                disabled={saving}
                className="px-4 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white text-xs font-medium"
              >
                {saving ? '...' : t(lang, 'save')}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
};

const inputCls =
  'w-full rounded-lg border border-slate-200 dark:border-slate-700/80 bg-slate-50 dark:bg-slate-900/80 px-2.5 py-1.5 text-xs focus:outline-none focus:ring-2 focus:ring-indigo-500/40';

const Field: React.FC<{ label: string; children: React.ReactNode }> = ({ label, children }) => (
  <label className="block space-y-1">
    <span className="text-[11px] font-medium text-slate-500">{label}</span>
    {children}
  </label>
);
