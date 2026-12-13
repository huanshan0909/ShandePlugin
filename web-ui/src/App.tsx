import React, { useEffect, useState } from 'react';
import {
  Activity,
  ExternalLink,
  Eye,
  EyeOff,
  GitFork,
  Globe,
  Layers,
  LayoutDashboard,
  Moon,
  Server,
  Settings,
  Sun,
} from 'lucide-react';
import { api, connectLiveEvents } from './api';
import { Lang, t } from './i18n';
import type { AppConfig } from './types';
import { OverviewPage } from './pages/OverviewPage';
import { ProvidersPage } from './pages/ProvidersPage';
import { RoutesPage } from './pages/RoutesPage';
import { SessionsPage } from './pages/SessionsPage';
import { InspectorPage } from './pages/InspectorPage';
import { SettingsPage } from './pages/SettingsPage';

type TabKey = 'overview' | 'providers' | 'routes' | 'sessions' | 'inspector' | 'settings';

export const App: React.FC = () => {
  const params = new URLSearchParams(window.location.search);
  const isEmbed = params.get('embed') === '1';
  const initialTheme = params.get('theme') === 'light' ? 'light' : 'dark';

  const [tab, setTab] = useState<TabKey>((params.get('tab') as TabKey) || 'overview');
  const [inspectReqId, setInspectReqId] = useState<string | undefined>(undefined);
  const [config, setConfig] = useState<AppConfig | null>(null);
  const [lang, setLang] = useState<Lang>('zh');
  const [dark, setDark] = useState(initialTheme === 'dark');
  const [privacyMask, setPrivacyMask] = useState(false);
  const [refreshTick, setRefreshTick] = useState(0);
  const [liveToast, setLiveToast] = useState('');

  useEffect(() => {
    document.documentElement.classList.toggle('dark', dark);
  }, [dark]);

  // Listen for IDE theme sync messages (VS Code Webview / PyCharm JCEF)
  useEffect(() => {
    const onMsg = (ev: MessageEvent) => {
      if (ev.data?.type === 'shande:theme') {
        setDark(ev.data.theme !== 'light');
      } else if (ev.data?.type === 'shande:navigate' && ev.data.tab) {
        setTab(ev.data.tab);
      }
    };
    window.addEventListener('message', onMsg);
    return () => window.removeEventListener('message', onMsg);
  }, []);

  const loadConfig = async () => {
    const c = await api.getConfig();
    setConfig(c);
    setLang((c.language as Lang) || 'zh');
    setPrivacyMask(Boolean(c.privacy_mask));
  };

  useEffect(() => {
    loadConfig().catch(() => {});
    const unsub = connectLiveEvents((ev) => {
      if (ev.type === 'request_completed') {
        setRefreshTick((n) => n + 1);
      } else if (ev.type === 'config_updated') {
        loadConfig().catch(() => {});
      } else if (ev.type === 'failover') {
        const p = ev.payload as { from?: string; status?: number };
        setLiveToast(`Failover: ${p.from} (HTTP ${p.status})`);
        setTimeout(() => setLiveToast(''), 4000);
      }
    });
    return unsub;
  }, []);

  const toggleLang = async () => {
    const next: Lang = lang === 'zh' ? 'en' : 'zh';
    setLang(next);
    await api.updateConfig({ language: next }).catch(() => {});
  };

  const togglePrivacy = async () => {
    const next = !privacyMask;
    setPrivacyMask(next);
    await api.updateConfig({ privacy_mask: next }).catch(() => {});
  };

  const openInBrowser = () => {
    const url = api.getBaseUrl();
    // Notify VS Code host if running inside Webview; fallback to window.open
    try {
      const w = window as unknown as { acquireVsCodeApi?: () => { postMessage: (m: unknown) => void } };
      if (w.acquireVsCodeApi) {
        window.parent.postMessage({ type: 'shande:openExternal', url }, '*');
      }
    } catch {
      // ignore
    }
    window.open(url, '_blank', 'noopener');
  };

  const navItems: Array<{ key: TabKey; label: string; icon: React.ReactNode }> = [
    { key: 'overview', label: t(lang, 'navOverview'), icon: <LayoutDashboard className="w-4 h-4" /> },
    { key: 'providers', label: t(lang, 'navProviders'), icon: <Server className="w-4 h-4" /> },
    { key: 'routes', label: t(lang, 'navRoutes'), icon: <GitFork className="w-4 h-4" /> },
    { key: 'sessions', label: t(lang, 'navSessions'), icon: <Layers className="w-4 h-4" /> },
    { key: 'inspector', label: t(lang, 'navInspector'), icon: <Activity className="w-4 h-4" /> },
    { key: 'settings', label: t(lang, 'navSettings'), icon: <Settings className="w-4 h-4" /> },
  ];

  const handleInspectRequest = (reqId: string) => {
    setInspectReqId(reqId);
    setTab('inspector');
  };

  return (
    <div className="min-h-screen flex flex-col bg-slate-50 dark:bg-[#0b0f17] text-slate-900 dark:text-slate-100">
      {/* Top Bar */}
      <header className="sticky top-0 z-30 h-12 border-b border-slate-200 dark:border-slate-800/80 bg-white/90 dark:bg-[#0e131e]/90 backdrop-blur px-3.5 flex items-center justify-between gap-2">
        <div className="flex items-center gap-2.5 min-w-0">
          <div className="w-7 h-7 rounded-lg bg-gradient-to-br from-indigo-500 to-emerald-500 flex items-center justify-center text-white font-bold text-xs shadow-sm shrink-0">
            S
          </div>
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <span className="font-bold text-sm tracking-tight truncate">{t(lang, 'appTitle')}</span>
              <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-full bg-emerald-500/15 text-emerald-500 text-[10px] font-medium">
                <span className="w-1.5 h-1.5 rounded-full bg-emerald-500 animate-pulse" />
                {t(lang, 'liveConnected')}
              </span>
              {config && (
                <span className="hidden sm:inline font-mono text-[10px] text-slate-500">
                  :{config.port} · /{config.active_profile}
                </span>
              )}
            </div>
          </div>
        </div>

        <div className="flex items-center gap-1.5">
          {liveToast && (
            <span className="px-2 py-1 rounded bg-amber-500/15 text-amber-400 text-[11px] font-mono">
              {liveToast}
            </span>
          )}
          <button
            onClick={togglePrivacy}
            title={t(lang, 'privacyMask')}
            className={`inline-flex items-center gap-1 px-2 py-1 rounded-lg border text-xs transition ${
              privacyMask
                ? 'border-amber-500/40 bg-amber-500/10 text-amber-400'
                : 'border-slate-200 dark:border-slate-800 text-slate-500 hover:text-slate-200'
            }`}
          >
            {privacyMask ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
            <span className="hidden md:inline">{t(lang, 'privacyMask')}</span>
          </button>
          <button
            onClick={toggleLang}
            className="inline-flex items-center gap-1 px-2 py-1 rounded-lg border border-slate-200 dark:border-slate-800 text-xs text-slate-500 hover:text-slate-200"
          >
            <Globe className="w-3.5 h-3.5" />
            <span>{lang.toUpperCase()}</span>
          </button>
          <button
            onClick={() => setDark(!dark)}
            className="p-1.5 rounded-lg border border-slate-200 dark:border-slate-800 text-slate-500 hover:text-slate-200"
          >
            {dark ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
          </button>
          {isEmbed && (
            <button
              onClick={openInBrowser}
              className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white text-xs font-medium"
            >
              <ExternalLink className="w-3.5 h-3.5" />
              <span className="hidden sm:inline">{t(lang, 'openBrowser')}</span>
            </button>
          )}
        </div>
      </header>

      {/* Body Shell */}
      <div className="flex-1 flex flex-col md:flex-row min-h-0">
        {/* Sidebar / Compact Top Nav */}
        <nav className={`${isEmbed ? 'md:w-44' : 'md:w-52'} shrink-0 border-b md:border-b-0 md:border-r border-slate-200 dark:border-slate-800/80 bg-white dark:bg-[#0e131e] p-2 flex md:flex-col gap-1 overflow-x-auto`}>
          {navItems.map((item) => {
            const active = tab === item.key;
            return (
              <button
                key={item.key}
                onClick={() => setTab(item.key)}
                className={`flex items-center gap-2.5 px-3 py-2 rounded-lg text-xs font-medium whitespace-nowrap transition ${
                  active
                    ? 'bg-indigo-600/15 text-indigo-500 dark:text-indigo-400'
                    : 'text-slate-600 dark:text-slate-400 hover:bg-slate-100 dark:hover:bg-slate-800/50'
                }`}
              >
                {item.icon}
                <span>{item.label}</span>
              </button>
            );
          })}
        </nav>

        {/* Main Content */}
        <main className="flex-1 p-4 md:p-5 overflow-y-auto">
          {!config ? (
            <div className="py-20 text-center text-xs text-slate-500">Connecting to shande-core…</div>
          ) : tab === 'overview' ? (
            <OverviewPage
              lang={lang}
              config={config}
              privacyMask={privacyMask}
              onNavigate={(k) => setTab(k as TabKey)}
              onConfigChanged={loadConfig}
              refreshTick={refreshTick}
            />
          ) : tab === 'providers' ? (
            <ProvidersPage lang={lang} privacyMask={privacyMask} onConfigChanged={loadConfig} />
          ) : tab === 'routes' ? (
            <RoutesPage lang={lang} config={config} onConfigChanged={loadConfig} />
          ) : tab === 'sessions' ? (
            <SessionsPage lang={lang} refreshTick={refreshTick} onInspectRequest={handleInspectRequest} />
          ) : tab === 'inspector' ? (
            <InspectorPage
              lang={lang}
              config={config}
              privacyMask={privacyMask}
              initialRequestId={inspectReqId}
              refreshTick={refreshTick}
            />
          ) : (
            <SettingsPage lang={lang} config={config} privacyMask={privacyMask} onConfigChanged={loadConfig} />
          )}
        </main>
      </div>
    </div>
  );
};
