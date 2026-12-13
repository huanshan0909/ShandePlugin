import React, { useEffect, useState } from 'react';
import { ArrowDown, ArrowUp, Check, Copy, Plus, Save, Star, Trash2 } from 'lucide-react';
import { api } from '../api';
import { Lang, t } from '../i18n';
import type { AppConfig, ModelMapping, Profile, Provider, RoutePolicy } from '../types';
import { copyToClipboard } from '../utils/clipboard';

interface Props {
  lang: Lang;
  config: AppConfig;
  onConfigChanged: () => void;
}

export const RoutesPage: React.FC<Props> = ({ lang, config, onConfigChanged }) => {
  const [selectedSlug, setSelectedSlug] = useState(config.active_profile || 'default');
  const [draft, setDraft] = useState<Profile | null>(null);
  const [dirty, setDirty] = useState(false);
  const [newName, setNewName] = useState('');
  const [copiedKey, setCopiedKey] = useState('');
  const [savedToast, setSavedToast] = useState(false);
  const [errMsg, setErrMsg] = useState('');
  const [confirmDeleteSlug, setConfirmDeleteSlug] = useState('');

  useEffect(() => {
    if (dirty && draft && draft.slug === selectedSlug) return;
    const found = config.profiles.find((p) => p.slug === selectedSlug) ?? config.profiles[0];
    if (found) {
      setSelectedSlug(found.slug);
      setDraft(JSON.parse(JSON.stringify(found)));
      setDirty(false);
    }
  }, [config.profiles, selectedSlug]);

  const updateDraft = (next: Profile) => {
    setDraft(next);
    setDirty(true);
  };

  const handleCreateProfile = async () => {
    const trimmed = newName.trim();
    if (!trimmed) return;
    setErrMsg('');
    const candidateSlug = trimmed.toLowerCase().replace(/[^a-z0-9-_]+/g, '-').replace(/^-+|-+$/g, '');
    if (
      config.profiles.some(
        (p) => (candidateSlug && p.slug === candidateSlug) || p.name.trim().toLowerCase() === trimmed.toLowerCase()
      )
    ) {
      setErrMsg(lang === 'zh' ? `环境「${trimmed}」已存在，请换一个名称。` : `Profile "${trimmed}" already exists.`);
      return;
    }
    try {
      const created = await api.saveProfile({
        name: trimmed,
        slug: candidateSlug,
        anthropic_route: {
          strategy: 'priority',
          provider_ids: config.providers.filter((p) => p.protocol === 'anthropic').map((p) => p.id),
          enable_failover: true,
          cooldown_sec: 30,
          allow_cross_protocol: true,
        },
        openai_route: {
          strategy: 'priority',
          provider_ids: config.providers.filter((p) => p.protocol === 'openai').map((p) => p.id),
          enable_failover: true,
          cooldown_sec: 30,
          allow_cross_protocol: false,
        },
      });
      setNewName('');
      setDirty(false);
      setSelectedSlug(created.slug);
      onConfigChanged();
    } catch (e: unknown) {
      setErrMsg(e instanceof Error ? e.message : String(e));
    }
  };

  const handleSave = async () => {
    if (!draft) return;
    setErrMsg('');
    try {
      await api.saveProfile(draft);
      setDirty(false);
      onConfigChanged();
      setSavedToast(true);
      setTimeout(() => setSavedToast(false), 1800);
    } catch (e: unknown) {
      setErrMsg(e instanceof Error ? e.message : String(e));
    }
  };

  const handleSetActive = async (slug: string) => {
    setErrMsg('');
    try {
      await api.updateConfig({ active_profile: slug });
      onConfigChanged();
    } catch (e: unknown) {
      setErrMsg(e instanceof Error ? e.message : String(e));
    }
  };

  const handleDeleteProfile = async (slug: string) => {
    if (slug === 'default') return;
    if (confirmDeleteSlug !== slug) {
      setConfirmDeleteSlug(slug);
      setTimeout(() => setConfirmDeleteSlug((cur) => (cur === slug ? '' : cur)), 8000);
      return;
    }
    setConfirmDeleteSlug('');
    setErrMsg('');
    try {
      await api.deleteProfile(slug);
      setDirty(false);
      setSelectedSlug('default');
      onConfigChanged();
    } catch (e: unknown) {
      setErrMsg(e instanceof Error ? e.message : String(e));
    }
  };

  const copyText = (k: string, val: string) => {
    copyToClipboard(val);
    setCopiedKey(k);
    setTimeout(() => setCopiedKey(''), 1500);
  };

  const base = `http://${config.host}:${config.port}`;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-lg font-semibold tracking-tight">{t(lang, 'profilesTitle')}</h2>
        <div className="flex items-center gap-2">
          <input
            value={newName}
            onChange={(e) => setNewName(e.target.value)}
            placeholder={t(lang, 'newProfilePlaceholder')}
            className="rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 px-2.5 py-1.5 text-xs w-44"
          />
          <button
            onClick={handleCreateProfile}
            className="inline-flex items-center gap-1 rounded-lg bg-blue-600 hover:bg-blue-700 text-white px-3 py-1.5 text-xs font-medium"
          >
            <Plus className="w-3.5 h-3.5" />
            {t(lang, 'newProfile')}
          </button>
        </div>
      </div>

      {/* Profile pills */}
      {errMsg && (
        <div className="rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-400 px-3 py-2 text-xs">
          {errMsg}
        </div>
      )}
      <div className="flex flex-wrap gap-2">
        {config.profiles.map((p) => {
          const isSel = p.slug === selectedSlug;
          const isAct = p.slug === config.active_profile;
          return (
            <button
              key={p.slug}
              onClick={() => {
                setDirty(false);
                setSelectedSlug(p.slug);
              }}
              className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs border transition ${
                isSel
                  ? 'border-blue-500 bg-blue-50 dark:bg-blue-500/15 text-blue-600 dark:text-blue-300 font-semibold'
                  : 'border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] text-slate-600 dark:text-slate-400'
              }`}
            >
              {isAct && <Star className="w-3 h-3 text-amber-400 fill-amber-400" />}
              <span>{p.name}</span>
              <span className="font-mono text-[10px] opacity-60">/{p.slug}</span>
            </button>
          );
        })}
      </div>

      {draft && (
        <div className="space-y-4">
          {/* Profile header + Virtual endpoints */}
          <div className="rounded-xl border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <span className="font-semibold text-sm">{draft.name}</span>
                <span className="font-mono text-xs text-slate-500">({draft.slug})</span>
                {draft.slug === config.active_profile ? (
                  <span className="px-2 py-0.5 rounded-full bg-amber-500/15 text-amber-400 text-[10px] font-medium">
                    {t(lang, 'activeBadge')}
                  </span>
                ) : (
                  <button
                    onClick={() => handleSetActive(draft.slug)}
                    className="px-2 py-0.5 rounded-full border border-slate-300 dark:border-slate-700 text-slate-600 dark:text-slate-300 text-[10px] hover:border-amber-500 hover:text-amber-600 dark:hover:text-amber-400"
                  >
                    {t(lang, 'setActive')}
                  </button>
                )}
              </div>
              <div className="flex items-center gap-2">
                {draft.slug !== 'default' && (
                  <button
                    onClick={() => handleDeleteProfile(draft.slug)}
                    className={`inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg border text-xs whitespace-nowrap ${
                      confirmDeleteSlug === draft.slug
                        ? 'bg-rose-600 border-rose-600 text-white font-medium'
                        : 'border-rose-500/30 text-rose-500 hover:bg-rose-500/10'
                    }`}
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                    {confirmDeleteSlug === draft.slug ? (lang === 'zh' ? '再点一次确认删除' : 'Confirm Delete') : t(lang, 'delete')}
                  </button>
                )}
                <button
                  onClick={handleSave}
                  className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-xs font-medium"
                >
                  {savedToast ? <Check className="w-3.5 h-3.5" /> : <Save className="w-3.5 h-3.5" />}
                  {savedToast ? t(lang, 'saved') : t(lang, 'save')}
                </button>
              </div>
            </div>

            <div className="text-[11px] font-medium text-slate-500">{t(lang, 'virtualEndpoints')}</div>
            <div className="grid grid-cols-1 md:grid-cols-3 gap-2">
              {[
                { k: 'anth', label: 'Anthropic Base URL', val: `${base}/p/${draft.slug}/anthropic` },
                { k: 'oai', label: 'OpenAI / Codex Base URL', val: `${base}/p/${draft.slug}/openai/v1` },
                { k: 'key', label: 'Virtual API Key', val: `sk-shande-${draft.slug}` },
              ].map((item) => (
                <div
                  key={item.k}
                  className="flex items-center justify-between gap-2 rounded-lg bg-slate-100 dark:bg-slate-900/90 border border-slate-200 dark:border-[#393b40] px-2.5 py-2"
                >
                  <div className="min-w-0">
                    <div className="text-[10px] text-slate-500">{item.label}</div>
                    <div className="font-mono text-[11px] truncate">{item.val}</div>
                  </div>
                  <button
                    onClick={() => copyText(item.k, item.val)}
                    className="shrink-0 p-1 rounded hover:bg-slate-200 dark:hover:bg-slate-800 text-slate-500"
                  >
                    {copiedKey === item.k ? <Check className="w-3.5 h-3.5 text-emerald-500" /> : <Copy className="w-3.5 h-3.5" />}
                  </button>
                </div>
              ))}
            </div>
          </div>

          {/* Anthropic & OpenAI Route Policy Editors */}
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            <RoutePolicyCard
              title={t(lang, 'anthropicRouteTitle')}
              protocol="anthropic"
              policy={draft.anthropic_route}
              providers={config.providers}
              lang={lang}
              onChange={(next) => updateDraft({ ...draft, anthropic_route: next })}
            />
            <RoutePolicyCard
              title={t(lang, 'openaiRouteTitle')}
              protocol="openai"
              policy={draft.openai_route}
              providers={config.providers}
              lang={lang}
              onChange={(next) => updateDraft({ ...draft, openai_route: next })}
            />
          </div>
        </div>
      )}
    </div>
  );
};

const RoutePolicyCard: React.FC<{
  title: string;
  protocol: 'anthropic' | 'openai';
  policy: RoutePolicy;
  providers: Provider[];
  lang: Lang;
  onChange: (p: RoutePolicy) => void;
}> = ({ title, protocol, policy, providers, lang, onChange }) => {
  const eligible = providers.filter(
    (p) => p.protocol === protocol || (protocol === 'anthropic' && policy.allow_cross_protocol && p.protocol === 'openai')
  );
  const selectedIds = policy.provider_ids ?? [];
  const mappings = policy.model_mappings ?? [];

  const toggleProvider = (id: string) => {
    const next = selectedIds.includes(id) ? selectedIds.filter((x) => x !== id) : [...selectedIds, id];
    onChange({ ...policy, provider_ids: next });
  };

  const moveProvider = (idx: number, dir: -1 | 1) => {
    const next = [...selectedIds];
    const target = idx + dir;
    if (target < 0 || target >= next.length) return;
    [next[idx], next[target]] = [next[target], next[idx]];
    onChange({ ...policy, provider_ids: next });
  };

  const updateMapping = (idx: number, patch: Partial<ModelMapping>) => {
    const next = mappings.map((m, i) => (i === idx ? { ...m, ...patch } : m));
    onChange({ ...policy, model_mappings: next });
  };

  return (
    <div className="rounded-xl border border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] p-4 space-y-3.5">
      <h3 className="text-xs font-semibold">{title}</h3>

      <div className="grid grid-cols-2 gap-2.5 text-xs">
        <label className="space-y-1">
          <span className="text-[11px] text-slate-500">{t(lang, 'strategy')}</span>
          <select
            value={policy.strategy}
            onChange={(e) => onChange({ ...policy, strategy: e.target.value as RoutePolicy['strategy'] })}
            className="w-full rounded-lg border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-900 px-2 py-1.5 text-xs"
          >
            <option value="priority">{t(lang, 'strategyPriority')}</option>
            <option value="weighted_round_robin">{t(lang, 'strategyWeighted')}</option>
          </select>
        </label>
        <label className="space-y-1">
          <span className="text-[11px] text-slate-500">{t(lang, 'cooldownSec')}</span>
          <input
            type="number"
            min="5"
            value={policy.cooldown_sec}
            onChange={(e) => onChange({ ...policy, cooldown_sec: Number(e.target.value) })}
            className="w-full rounded-lg border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-900 px-2 py-1.5 text-xs font-mono"
          />
        </label>
      </div>

      <div className="flex flex-wrap gap-4 text-xs">
        <label className="inline-flex items-center gap-2 cursor-pointer">
          <input
            type="checkbox"
            checked={policy.enable_failover}
            onChange={(e) => onChange({ ...policy, enable_failover: e.target.checked })}
            className="rounded border-slate-600"
          />
          <span>{t(lang, 'enableFailover')}</span>
        </label>
        {protocol === 'anthropic' && (
          <label className="inline-flex items-center gap-2 cursor-pointer">
            <input
              type="checkbox"
              checked={policy.allow_cross_protocol}
              onChange={(e) => onChange({ ...policy, allow_cross_protocol: e.target.checked })}
              className="rounded border-slate-600"
            />
            <span className="text-indigo-400">{t(lang, 'allowCrossProto')}</span>
          </label>
        )}
      </div>

      {/* Ordered provider chain */}
      <div className="space-y-1.5">
        <div className="text-[11px] font-medium text-slate-500">{t(lang, 'providerChain')}</div>
        <div className="space-y-1">
          {selectedIds.map((pid, idx) => {
            const p = providers.find((x) => x.id === pid);
            if (!p) return null;
            return (
              <div key={pid} className="flex items-center justify-between rounded-lg bg-indigo-500/10 border border-indigo-500/25 px-2.5 py-1.5 text-xs">
                <div className="flex items-center gap-2">
                  <span className="font-mono text-[10px] text-indigo-400">#{idx + 1}</span>
                  <span className="font-medium">{p.name}</span>
                  <span className="text-[10px] font-mono text-slate-500">({p.protocol} · w{p.weight})</span>
                </div>
                <div className="flex items-center gap-1">
                  <button type="button" onClick={() => moveProvider(idx, -1)} className="p-0.5 hover:text-indigo-400"><ArrowUp className="w-3.5 h-3.5" /></button>
                  <button type="button" onClick={() => moveProvider(idx, 1)} className="p-0.5 hover:text-indigo-400"><ArrowDown className="w-3.5 h-3.5" /></button>
                  <button type="button" onClick={() => toggleProvider(pid)} className="p-0.5 text-rose-400"><Trash2 className="w-3.5 h-3.5" /></button>
                </div>
              </div>
            );
          })}
          {eligible
            .filter((p) => !selectedIds.includes(p.id))
            .map((p) => (
              <button
                key={p.id}
                type="button"
                onClick={() => toggleProvider(p.id)}
                className="w-full flex items-center justify-between rounded-lg border border-dashed border-slate-300 dark:border-slate-700 px-2.5 py-1.5 text-xs text-slate-500 hover:border-indigo-500 hover:text-indigo-400 transition"
              >
                <span>+ {p.name} ({p.protocol})</span>
              </button>
            ))}
        </div>
      </div>

      {/* Model Mappings */}
      <div className="space-y-1.5 pt-1">
        <div className="flex items-center justify-between">
          <span className="text-[11px] font-medium text-slate-500">{t(lang, 'modelMappings')}</span>
          <button
            type="button"
            onClick={() => onChange({ ...policy, model_mappings: [...mappings, { pattern: '', target_model: '' }] })}
            className="text-[11px] text-indigo-400 hover:underline"
          >
            + {t(lang, 'addMapping')}
          </button>
        </div>
        {mappings.map((m, idx) => (
          <div key={idx} className="grid grid-cols-[1fr,1fr,auto] gap-1.5 items-center">
            <input
              value={m.pattern}
              onChange={(e) => updateMapping(idx, { pattern: e.target.value })}
              placeholder="claude-haiku-*"
              className="rounded border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-900 px-2 py-1 text-[11px] font-mono"
            />
            <input
              value={m.target_model}
              onChange={(e) => updateMapping(idx, { target_model: e.target.value })}
              placeholder="deepseek-chat"
              className="rounded border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-900 px-2 py-1 text-[11px] font-mono"
            />
            <button
              type="button"
              onClick={() => onChange({ ...policy, model_mappings: mappings.filter((_, i) => i !== idx) })}
              className="p-1 text-slate-500 hover:text-rose-500"
            >
              <Trash2 className="w-3.5 h-3.5" />
            </button>
          </div>
        ))}
      </div>
    </div>
  );
};
