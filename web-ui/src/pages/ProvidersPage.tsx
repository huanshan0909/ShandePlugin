import React, { useEffect, useState } from 'react';
import { CheckCircle2, Edit3, Gauge, Plus, Power, Trash2, X, XCircle } from 'lucide-react';
import { api } from '../api';
import { Lang, t } from '../i18n';
import type { AuthStyle, Protocol, Provider } from '../types';

interface Props {
  lang: Lang;
  privacyMask: boolean;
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

export const ProvidersPage: React.FC<Props> = ({ lang, privacyMask, onConfigChanged }) => {
  const [providers, setProviders] = useState<Provider[]>([]);
  const [cooldowns, setCooldowns] = useState<Record<string, string>>({});
  const [editing, setEditing] = useState<Partial<Provider> | null>(null);
  const [testing, setTesting] = useState<Record<string, { loading?: boolean; ok?: boolean; ms?: number; msg?: string }>>({});
  const [error, setError] = useState('');

  const load = async () => {
    const res = await api.listProviders();
    setProviders(res.providers ?? []);
    setCooldowns(res.cooldowns ?? {});
  };

  useEffect(() => { load().catch(() => {}); }, []);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editing) return;
    setError('');
    try {
      if (editing.id) {
        await api.updateProvider(editing.id, editing);
      } else {
        await api.createProvider(editing);
      }
      setEditing(null);
      await load();
      onConfigChanged();
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const handleToggle = async (p: Provider) => {
    await api.updateProvider(p.id, { ...p, enabled: !p.enabled });
    await load();
    onConfigChanged();
  };

  const handleDelete = async (p: Provider) => {
    if (!window.confirm(`${t(lang, 'delete')} "${p.name}"?`)) return;
    await api.deleteProvider(p.id);
    await load();
    onConfigChanged();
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
      <div className="flex items-center justify-between">
        <h2 className="text-lg font-semibold tracking-tight">{t(lang, 'navProviders')}</h2>
        <button
          onClick={() => setEditing(emptyProvider())}
          className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white px-3 py-1.5 text-xs font-medium transition"
        >
          <Plus className="w-3.5 h-3.5" />
          {t(lang, 'addProvider')}
        </button>
      </div>

      {providers.length === 0 ? (
        <div className="rounded-xl border border-dashed border-slate-300 dark:border-slate-800 p-10 text-center text-xs text-slate-500">
          {t(lang, 'quickStartDesc')}
        </div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-3.5">
          {providers.map((p) => {
            const test = testing[p.id];
            const isCooling = Boolean(cooldowns[p.id]);
            return (
              <div
                key={p.id}
                className={`rounded-xl border bg-white dark:bg-[#111723] p-4 space-y-3 transition ${
                  p.enabled
                    ? 'border-slate-200 dark:border-slate-800/90'
                    : 'border-slate-200/60 dark:border-slate-800/40 opacity-60'
                }`}
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2 flex-wrap">
                      <span className="font-semibold text-sm truncate">{p.name}</span>
                      <span
                        className={`px-1.5 py-0.5 rounded text-[10px] font-mono uppercase font-semibold ${
                          p.protocol === 'anthropic'
                            ? 'bg-orange-500/15 text-orange-500'
                            : 'bg-emerald-500/15 text-emerald-500'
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
                        ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-500'
                        : 'border-slate-700 text-slate-500'
                    }`}
                  >
                    <Power className="w-3.5 h-3.5" />
                  </button>
                </div>

                <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-slate-500 font-mono">
                  <span className={privacyMask ? 'privacy-blur' : ''}>Key: {p.api_key || '—'}</span>
                  <span>Auth: {p.auth_style}</span>
                  <span>Prio: {p.priority} · W: {p.weight}</span>
                </div>

                {p.notes && <div className="text-xs text-slate-500">{p.notes}</div>}

                <div className="flex items-center justify-between pt-2 border-t border-slate-100 dark:border-slate-800/60">
                  <div className="flex items-center gap-2 text-xs">
                    <button
                      onClick={() => handleTest(p)}
                      disabled={test?.loading}
                      className="inline-flex items-center gap-1 rounded-md border border-slate-200 dark:border-slate-700 px-2 py-1 text-[11px] hover:bg-slate-100 dark:hover:bg-slate-800 transition"
                    >
                      <Gauge className="w-3 h-3" />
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
                      onClick={() => setEditing({ ...p })}
                      className="p-1.5 rounded-md hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-500 hover:text-slate-200"
                    >
                      <Edit3 className="w-3.5 h-3.5" />
                    </button>
                    <button
                      onClick={() => handleDelete(p)}
                      className="p-1.5 rounded-md hover:bg-rose-500/10 text-slate-500 hover:text-rose-500"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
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
            className="w-full max-w-lg rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#111723] p-5 space-y-3.5 shadow-2xl max-h-[90vh] overflow-y-auto"
          >
            <div className="flex items-center justify-between">
              <h3 className="font-semibold text-sm">{editing.id ? t(lang, 'edit') : t(lang, 'addProvider')}</h3>
              <button type="button" onClick={() => setEditing(null)} className="text-slate-500 hover:text-slate-200">
                <X className="w-4 h-4" />
              </button>
            </div>
            {error && <div className="text-xs text-rose-500 bg-rose-500/10 rounded-lg px-3 py-2">{error}</div>}

            <div className="grid grid-cols-2 gap-3">
              <Field label="Name">
                <input
                  required
                  value={editing.name ?? ''}
                  onChange={(e) => setEditing({ ...editing, name: e.target.value })}
                  placeholder="e.g. Claude Relay A"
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
                placeholder="https://relay.example.com or https://relay.example.com/v1"
                className={`${inputCls} font-mono`}
              />
            </Field>

            <div className="grid grid-cols-2 gap-3">
              <Field label={t(lang, 'apiKey')}>
                <input
                  type="password"
                  value={editing.api_key ?? ''}
                  onChange={(e) => setEditing({ ...editing, api_key: e.target.value })}
                  placeholder={editing.id ? '(unchanged)' : 'sk-...'}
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
                  <option value="bearer">Authorization: Bearer (OpenAI / Relay)</option>
                  <option value="custom">Custom Header</option>
                </select>
              </Field>
            </div>

            {editing.auth_style === 'custom' && (
              <Field label="Custom Auth Header Name">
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
                  step="0.05"
                  min="0.01"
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
                placeholder="Optional note (e.g. Company relay, 0.2x RMB rate)"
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
                className="px-4 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-xs font-medium"
              >
                {t(lang, 'save')}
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
