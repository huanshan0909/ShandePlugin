import React, { useEffect, useState } from 'react';
import {
  Activity,
  ExternalLink,
  Eye,
  EyeOff,
  GitFork,
  Layers,
  LayoutDashboard,
  Moon,
  RefreshCw,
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
import { SidebarMode } from './pages/SidebarMode';

type TabKey = 'overview' | 'providers' | 'routes' | 'sessions' | 'inspector' | 'settings';

const BrandMark: React.FC<{ size?: number }> = ({ size = 22 }) => (
  <svg width={size} height={size} viewBox="0 0 40 40" fill="none" className="shrink-0">
    <defs>
      <linearGradient id="ss-bg" x1="0" y1="0" x2="40" y2="40" gradientUnits="userSpaceOnUse">
        <stop offset="0%" stopColor="#0F172A" />
        <stop offset="100%" stopColor="#1E1B4B" />
      </linearGradient>
      <linearGradient id="ss-a" x1="8" y1="14" x2="32" y2="14" gradientUnits="userSpaceOnUse">
        <stop offset="0%" stopColor="#38BDF8" />
        <stop offset="100%" stopColor="#A78BFA" />
      </linearGradient>
      <linearGradient id="ss-b" x1="32" y1="26" x2="8" y2="26" gradientUnits="userSpaceOnUse">
        <stop offset="0%" stopColor="#34D399" />
        <stop offset="100%" stopColor="#38BDF8" />
      </linearGradient>
    </defs>
    <rect x="1" y="1" width="38" height="38" rx="9" fill="url(#ss-bg)" stroke="#334155" strokeWidth="1.5" />
    <path d="M9 14.5H27.5M27.5 14.5L22.5 9.5M27.5 14.5L22.5 19.5" stroke="url(#ss-a)" strokeWidth="2.8" strokeLinecap="round" strokeLinejoin="round" />
    <path d="M31 25.5H12.5M12.5 25.5L17.5 20.5M12.5 25.5L17.5 30.5" stroke="url(#ss-b)" strokeWidth="2.8" strokeLinecap="round" strokeLinejoin="round" />
    <circle cx="31" cy="14.5" r="2.2" fill="#A78BFA" />
    <circle cx="9" cy="25.5" r="2.2" fill="#34D399" />
  </svg>
);

export const App: React.FC = () => {
  const params = new URLSearchParams(window.location.search);
  const isEmbed = params.get('embed') === '1';
  const explicitMode = params.get('mode');
  const [viewportWidth, setViewportWidth] = useState(() =>
    typeof window !== 'undefined' ? window.innerWidth : 1280
  );
  useEffect(() => {
    const onResize = () => setViewportWidth(window.innerWidth);
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);
  // Automatically switch to dedicated SidebarMode whenever embedded in any narrow IDE panel (< 680px),
  // even if an older IDE extension shell did not explicitly pass ?mode=sidebar!
  const isSidebarMode =
    explicitMode === 'sidebar' || (isEmbed && explicitMode !== 'full' && viewportWidth < 680);
  const savedTheme = typeof window !== 'undefined' ? window.localStorage.getItem('shande_theme') : null;
  const paramTheme = params.get('theme');
  const initialTheme = savedTheme === 'dark' || savedTheme === 'light'
    ? savedTheme
    : paramTheme === 'dark'
      ? 'dark'
      : 'light';
  const urlLang = params.get('lang') as Lang | null;
  const initialProfile = params.get('profile') || undefined;
  const initialReq = params.get('req') || undefined;

  const [tab, setTab] = useState<TabKey>((params.get('tab') as TabKey) || (initialReq ? 'inspector' : 'overview'));
  const [inspectReqId, setInspectReqId] = useState<string | undefined>(initialReq);
  const [config, setConfig] = useState<AppConfig | null>(null);
  const [lang, setLang] = useState<Lang>(urlLang === 'en' ? 'en' : 'zh');
  const [dark, setDark] = useState(initialTheme === 'dark');
  const [privacyMask, setPrivacyMask] = useState(false);
  const [refreshTick, setRefreshTick] = useState(0);
  const [refreshing, setRefreshing] = useState(false);
  const [liveToast, setLiveToast] = useState('');
  const [coreVersion, setCoreVersion] = useState('');
  const [connected, setConnected] = useState(false);
  const [connError, setConnError] = useState(false);

  useEffect(() => {
    document.documentElement.classList.toggle('dark', dark);
  }, [dark]);

  const toggleTheme = () => {
    setDark((prev) => {
      const next = !prev;
      try {
        window.localStorage.setItem('shande_theme', next ? 'dark' : 'light');
      } catch {
        // ignore
      }
      return next;
    });
  };

  const loadConfig = async () => {
    try {
      const [c, st] = await Promise.all([api.getConfig(), api.getStatus().catch(() => null)]);
      setConfig(c);
      setConnected(true);
      setConnError(false);
      if (st?.version) setCoreVersion(st.version);
      if (!urlLang) {
        setLang((c.language as Lang) || 'zh');
      }
      setPrivacyMask(Boolean(c.privacy_mask));
    } catch {
      setConnected(false);
      setConnError(true);
    }
  };

  const triggerManualRefresh = async () => {
    setRefreshing(true);
    try {
      await api.syncLocalWatch().catch(() => {});
      await loadConfig();
      setRefreshTick((n) => n + 1);
    } finally {
      setTimeout(() => setRefreshing(false), 350);
    }
  };

  useEffect(() => {
    const onMsg = (ev: MessageEvent) => {
      if (ev.data?.type === 'shande:theme') {
        // Respect explicit user choice saved in localStorage; only apply host theme when user has not overridden
        let hasUserPref = false;
        try {
          const pref = window.localStorage.getItem('shande_theme');
          hasUserPref = pref === 'dark' || pref === 'light';
        } catch {
          // ignore
        }
        if (!hasUserPref) {
          setDark(ev.data.theme !== 'light');
        }
      } else if (ev.data?.type === 'shande:lang' && (ev.data.lang === 'zh' || ev.data.lang === 'en')) {
        setLang(ev.data.lang);
      } else if (ev.data?.type === 'shande:navigate' && ev.data.tab) {
        setTab(ev.data.tab);
      } else if (ev.data?.type === 'shande:refresh') {
        triggerManualRefresh();
      }
    };
    window.addEventListener('message', onMsg);
    return () => window.removeEventListener('message', onMsg);
  }, []);

  useEffect(() => {
    loadConfig().catch(() => {});
    const unsub = connectLiveEvents((ev) => {
      if (ev.type === 'request_completed') {
        setRefreshTick((n) => n + 1);
      } else if (ev.type === 'config_updated') {
        loadConfig().catch(() => {});
        setRefreshTick((n) => n + 1);
      } else if (ev.type === 'failover') {
        const p = ev.payload as { from?: string; status?: number };
        setLiveToast(`Failover: ${p.from} (${p.status})`);
        setTimeout(() => setLiveToast(''), 4000);
      }
    });
    return unsub;
  }, []);

  const switchLang = async (next: Lang) => {
    setLang(next);
    await api.updateConfig({ language: next }).catch(() => {});
  };

  const togglePrivacy = async () => {
    const next = !privacyMask;
    setPrivacyMask(next);
    await api.updateConfig({ privacy_mask: next }).catch(() => {});
  };

  // Works reliably across:
  // 1. VS Code Webview iframe -> posts to parent wrapper -> vscode.env.openExternal
  // 2. PyCharm JCEF top-level -> window.open intercepted by CefLifeSpanHandler.onBeforePopup -> BrowserUtil.browse
  // 3. Standalone browser -> opens new tab
  const openExternal = (pathWithQuery?: string) => {
    const suffix = pathWithQuery || `/?lang=${lang}`;
    const url = `${api.getBaseUrl()}${suffix.startsWith('/') ? suffix : '/' + suffix}`;
    if (window.parent && window.parent !== window) {
      window.parent.postMessage({ type: 'shande:openExternal', url }, '*');
      return;
    }
    window.open(url, '_blank', 'noopener');
  };

  const navItems: Array<{ key: TabKey; label: string; shortLabel: string; icon: React.ReactNode }> = [
    { key: 'overview', label: t(lang, 'navOverview'), shortLabel: lang === 'zh' ? '总览' : 'Home', icon: <LayoutDashboard className="w-3.5 h-3.5 shrink-0" /> },
    { key: 'providers', label: t(lang, 'navProviders'), shortLabel: lang === 'zh' ? '渠道' : 'APIs', icon: <Server className="w-3.5 h-3.5 shrink-0" /> },
    { key: 'routes', label: t(lang, 'navRoutes'), shortLabel: lang === 'zh' ? '路由' : 'Route', icon: <GitFork className="w-3.5 h-3.5 shrink-0" /> },
    { key: 'sessions', label: t(lang, 'navSessions'), shortLabel: lang === 'zh' ? '会话' : 'Sess', icon: <Layers className="w-3.5 h-3.5 shrink-0" /> },
    { key: 'inspector', label: t(lang, 'navInspector'), shortLabel: lang === 'zh' ? '透视' : 'Token', icon: <Activity className="w-3.5 h-3.5 shrink-0" /> },
    { key: 'settings', label: t(lang, 'navSettings'), shortLabel: lang === 'zh' ? '设置' : 'Sync', icon: <Settings className="w-3.5 h-3.5 shrink-0" /> },
  ];

  const handleInspectRequest = (reqId: string) => {
    setInspectReqId(reqId);
    setTab('inspector');
  };

  // Dedicated IDE Sidebar Mode (VS Code Activity Bar & PyCharm Side ToolWindow)
  if (isSidebarMode) {
    return (
      <div className="min-h-screen flex flex-col overflow-x-hidden bg-slate-50 dark:bg-[#1e1f22] text-slate-900 dark:text-[#dfe1e5]">
        <header className="sticky top-0 z-30 h-9 border-b border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] px-2 flex items-center justify-between gap-1">
          <div className="flex items-center gap-1.5 min-w-0">
            <div className="relative shrink-0">
              <BrandMark size={18} />
              <span className="absolute -bottom-0.5 -right-0.5 w-2 h-2 rounded-full bg-emerald-500 ring-2 ring-white dark:ring-[#2b2d30]" />
            </div>
            <span className="font-semibold text-[11px] tracking-tight truncate">Shande Switch</span>
            {coreVersion && (
              <span className="font-mono text-[9px] text-slate-400 dark:text-slate-500 shrink-0">v{coreVersion}</span>
            )}
          </div>
          <div className="flex items-center gap-1 shrink-0">
            <button
              onClick={() => switchLang(lang === 'zh' ? 'en' : 'zh')}
              className="px-1.5 py-0.5 rounded border border-slate-200 dark:border-[#4e5157] text-[10px] font-semibold text-blue-600 dark:text-blue-400 whitespace-nowrap"
            >
              {lang === 'zh' ? '中/EN' : 'EN/中'}
            </button>
            <button
              aria-label={dark ? 'Switch to Light Mode' : 'Switch to Dark Mode'}
              title={dark ? 'Light' : 'Dark'}
              onClick={toggleTheme}
              className="p-1 rounded border border-slate-200 dark:border-[#4e5157] text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white"
            >
              {dark ? <Sun className="w-3 h-3" /> : <Moon className="w-3 h-3" />}
            </button>
            <button
              onClick={() => openExternal(`/?tab=overview&lang=${lang}`)}
              title={t(lang, 'openBrowser')}
              className="p-1 rounded bg-blue-600 hover:bg-blue-700 text-white"
            >
              <ExternalLink className="w-3 h-3" />
            </button>
          </div>
        </header>
        <main className="flex-1 p-2 overflow-y-auto overflow-x-hidden">
          {!config ? (
            <div className="py-16 flex flex-col items-center justify-center gap-2 text-xs text-slate-500 text-center">
              {!connError ? (
                <>
                  <div className="w-5 h-5 rounded-full border-2 border-blue-500/30 border-t-blue-500 animate-spin" />
                  <span>{t(lang, 'connecting')}</span>
                </>
              ) : (
                <>
                  <span className="text-rose-500">{lang === 'zh' ? '无法连接到 shande-core' : 'Cannot reach shande-core'}</span>
                  <button
                    onClick={() => loadConfig()}
                    className="px-2.5 py-1 rounded-md bg-blue-600 text-white text-[11px] font-medium"
                  >
                    {lang === 'zh' ? '重试连接' : 'Retry'}
                  </button>
                </>
              )}
            </div>
          ) : (
            <SidebarMode
              lang={lang}
              config={config}
              initialProfile={initialProfile}
              refreshTick={refreshTick}
              refreshing={refreshing}
              onRefresh={triggerManualRefresh}
              onConfigChanged={loadConfig}
              onOpenExternal={openExternal}
            />
          )}
        </main>
      </div>
    );
  }

  // Full Web DevTools Dashboard Mode (Browser or VS Code Main Editor Tab)
  return (
    <div className="min-h-screen flex flex-col overflow-x-hidden bg-slate-50 dark:bg-[#1e1f22] text-slate-900 dark:text-[#dfe1e5]">
      <header className="sticky top-0 z-30 h-11 border-b border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] px-3 flex items-center justify-between gap-2">
        <div className="flex items-center gap-2 min-w-0">
          <div className="relative shrink-0">
            <BrandMark size={22} />
            <span className="absolute -bottom-0.5 -right-0.5 w-2 h-2 rounded-full bg-emerald-500 ring-2 ring-white dark:ring-[#0d121d]" />
          </div>
          <span className="font-semibold text-[13px] tracking-tight truncate">{t(lang, 'appTitle')}</span>
          {coreVersion && (
            <span className="hidden sm:inline font-mono text-[10px] px-1.5 py-0.5 rounded bg-slate-100 dark:bg-[#393b40] text-slate-500 dark:text-slate-400 shrink-0">
              v{coreVersion}
            </span>
          )}
          <span
            className={`hidden sm:inline-flex items-center gap-1 px-1.5 py-0.5 rounded-full border text-[10px] font-medium whitespace-nowrap shrink-0 ${
              connected
                ? 'bg-emerald-500/12 border-emerald-500/20 text-emerald-600 dark:text-emerald-400'
                : 'bg-rose-500/12 border-rose-500/20 text-rose-600 dark:text-rose-400'
            }`}
          >
            {connected ? t(lang, 'liveConnected') : (lang === 'zh' ? '已断开' : 'Offline')}
          </span>
          {config && (
            <span className="hidden lg:inline font-mono text-[10px] text-slate-500 whitespace-nowrap">
              127.0.0.1:{config.port} · /{config.active_profile}
            </span>
          )}
        </div>

        <div className="flex items-center gap-1.5 shrink-0">
          {liveToast && (
            <span className="hidden md:inline px-2 py-0.5 rounded bg-amber-500/15 border border-amber-500/30 text-amber-400 text-[10px] font-mono whitespace-nowrap">
              {liveToast}
            </span>
          )}

          <button
            onClick={triggerManualRefresh}
            title={t(lang, 'refresh')}
            className="p-1.5 rounded-lg border border-slate-200 dark:border-slate-800 text-slate-500 hover:text-indigo-400 transition shrink-0"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${refreshing ? 'animate-spin text-indigo-400' : ''}`} />
          </button>

          <div className="inline-flex items-center rounded-lg border border-slate-200 dark:border-[#4e5157] bg-slate-100 dark:bg-[#1e1f22] p-0.5 text-[11px]">
            <button
              onClick={() => switchLang('zh')}
              className={`px-2 py-0.5 rounded-md transition whitespace-nowrap ${
                lang === 'zh' ? 'bg-blue-600 text-white font-medium shadow-sm' : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100'
              }`}
            >
              中文
            </button>
            <button
              onClick={() => switchLang('en')}
              className={`px-2 py-0.5 rounded-md transition whitespace-nowrap ${
                lang === 'en' ? 'bg-blue-600 text-white font-medium shadow-sm' : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100'
              }`}
            >
              EN
            </button>
          </div>

          <button
            onClick={togglePrivacy}
            title={t(lang, 'privacyMask')}
            className={`inline-flex items-center gap-1 px-2 py-1 rounded-lg border text-[11px] whitespace-nowrap transition ${
              privacyMask
                ? 'border-amber-500/40 bg-amber-500/10 text-amber-600 dark:text-amber-400'
                : 'border-slate-200 dark:border-[#4e5157] text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white'
            }`}
          >
            {privacyMask ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
            <span className="hidden xl:inline">{t(lang, 'privacyMask')}</span>
          </button>

          <button
            aria-label={dark ? 'Switch to Light Mode' : 'Switch to Dark Mode'}
            title={dark ? 'Light' : 'Dark'}
            onClick={toggleTheme}
            className="p-1.5 rounded-lg border border-slate-200 dark:border-[#4e5157] text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white transition"
          >
            {dark ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
          </button>

          {isEmbed && (
            <button
              onClick={() => openExternal(`/?tab=${tab}&lang=${lang}`)}
              title={t(lang, 'openBrowser')}
              className="inline-flex items-center gap-1 px-2 py-1 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-[11px] font-medium whitespace-nowrap transition"
            >
              <ExternalLink className="w-3 h-3" />
              <span className="hidden sm:inline">{t(lang, 'openBrowser')}</span>
            </button>
          )}
        </div>
      </header>

      <div className="flex-1 flex flex-col lg:flex-row min-h-0">
        <nav className="lg:w-52 shrink-0 border-b lg:border-b-0 lg:border-r border-slate-200 dark:border-[#393b40] bg-white dark:bg-[#2b2d30] p-2 grid grid-cols-3 sm:flex lg:flex-col gap-1">
          {navItems.map((item) => {
            const active = tab === item.key;
            return (
              <button
                key={item.key}
                onClick={() => setTab(item.key)}
                className={`flex items-center justify-center sm:justify-start gap-2 px-2.5 py-1.5 rounded-lg text-xs font-medium whitespace-nowrap transition ${
                  active
                    ? 'bg-blue-50 dark:bg-blue-500/15 text-blue-600 dark:text-blue-300 border border-blue-200 dark:border-blue-500/30 font-semibold'
                    : 'text-slate-600 dark:text-slate-300 border border-transparent hover:bg-slate-100 dark:hover:bg-[#393b40] hover:text-slate-900 dark:hover:text-white'
                }`}
              >
                {item.icon}
                <span className="sm:hidden">{item.shortLabel}</span>
                <span className="hidden sm:inline">{item.label}</span>
              </button>
            );
          })}
        </nav>

        <main className="flex-1 overflow-y-auto overflow-x-hidden p-3 sm:p-5 md:p-6 max-w-[1440px] w-full mx-auto">
          {!config ? (
            <div className="py-24 flex flex-col items-center justify-center gap-3 text-xs text-slate-500">
              {!connError ? (
                <>
                  <div className="w-6 h-6 rounded-full border-2 border-blue-500/30 border-t-blue-500 animate-spin" />
                  <span>{t(lang, 'connecting')}</span>
                </>
              ) : (
                <>
                  <span className="text-rose-500">{lang === 'zh' ? '无法连接到本地 shande-core 服务' : 'Unable to connect to local shande-core daemon'}</span>
                  <button
                    onClick={() => loadConfig()}
                    className="px-3 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-xs font-medium"
                  >
                    {lang === 'zh' ? '重试连接' : 'Retry'}
                  </button>
                </>
              )}
            </div>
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
            <ProvidersPage lang={lang} privacyMask={privacyMask} refreshTick={refreshTick} onConfigChanged={loadConfig} />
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
            <SettingsPage
              lang={lang}
              config={config}
              privacyMask={privacyMask}
              refreshTick={refreshTick}
              onConfigChanged={loadConfig}
              onDataChanged={() => setRefreshTick((n) => n + 1)}
            />
          )}
        </main>
      </div>
    </div>
  );
};
