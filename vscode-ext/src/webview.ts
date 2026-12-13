import * as vscode from 'vscode';
import { DaemonManager, EXPECTED_CORE_VERSION } from './daemon';

function getLang(): 'zh' | 'en' {
  const cfg = vscode.workspace.getConfiguration('shandeSwitch').get<string>('language', 'auto');
  if (cfg === 'zh' || cfg === 'en') return cfg;
  return vscode.env.language.toLowerCase().startsWith('zh') ? 'zh' : 'en';
}

function buildEmbedHtml(
  baseUrl: string,
  theme: 'dark' | 'light',
  mode: 'sidebar' | 'full',
  profile = 'default',
  tab = 'overview',
  nonce = 0
): string {
  const lang = getLang();
  const src = `${baseUrl}/?mode=${mode}&embed=1&theme=${theme}&lang=${lang}&profile=${encodeURIComponent(profile)}&tab=${encodeURIComponent(tab)}&v=${EXPECTED_CORE_VERSION}&_r=${nonce}`;
  return `<!DOCTYPE html>
<html lang="${lang}">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <style>
    html, body, iframe {
      margin: 0; padding: 0; width: 100%; height: 100%; border: 0; overflow: hidden;
      background: ${theme === 'dark' ? '#090d14' : '#f8fafc'};
    }
  </style>
</head>
<body>
  <iframe id="shande-frame" src="${src}" allow="clipboard-read; clipboard-write"></iframe>
  <script>
    const vscode = acquireVsCodeApi();
    const frame = document.getElementById('shande-frame');
    let latestTheme = '${theme}';
    let latestLang = '${lang}';

    frame.addEventListener('load', () => {
      frame.contentWindow?.postMessage({ type: 'shande:lang', lang: latestLang }, '*');
    });

    window.addEventListener('message', (ev) => {
      const data = ev.data;
      if (!data || !data.type) return;
      if (data.type === 'shande:openExternal') {
        vscode.postMessage({ type: 'openExternal', url: data.url || '${baseUrl}' });
      } else if (data.type === 'shande:profileChanged' && data.slug) {
        vscode.postMessage({ type: 'profileChanged', slug: data.slug });
      } else if (data.type === 'shande:hostTheme') {
        latestTheme = data.theme;
        frame.contentWindow?.postMessage({ type: 'shande:theme', theme: latestTheme }, '*');
      } else if (data.type === 'shande:hostLang') {
        latestLang = data.lang;
        frame.contentWindow?.postMessage({ type: 'shande:lang', lang: latestLang }, '*');
      } else if (data.type === 'shande:hostRefresh') {
        frame.contentWindow?.postMessage({ type: 'shande:refresh' }, '*');
      }
    });
  </script>
</body>
</html>`;
}

function currentTheme(): 'dark' | 'light' {
  // Default to crisp Light theme for sharpest font rendering across Windows/macOS;
  // users can toggle to neutral Dark mode anytime inside the panel (persisted in localStorage).
  return 'light';
}

export class SidebarViewProvider implements vscode.WebviewViewProvider {
  private view?: vscode.WebviewView;
  private readonly daemon: DaemonManager;
  private readonly onProfileChange?: (slug: string) => void;
  private profileSlug = 'default';
  private renderSeq = 0;

  constructor(daemon: DaemonManager, initialProfile = 'default', onProfileChange?: (slug: string) => void) {
    this.daemon = daemon;
    this.profileSlug = initialProfile || 'default';
    this.onProfileChange = onProfileChange;
  }

  resolveWebviewView(webviewView: vscode.WebviewView): void {
    this.view = webviewView;
    webviewView.webview.options = { enableScripts: true };
    this.render(this.profileSlug);

    webviewView.webview.onDidReceiveMessage((msg) => {
      if (msg?.type === 'openExternal' && msg.url) {
        vscode.env.openExternal(vscode.Uri.parse(msg.url));
      } else if (msg?.type === 'profileChanged' && msg.slug) {
        this.profileSlug = msg.slug;
        this.onProfileChange?.(msg.slug);
      }
    });
    webviewView.onDidChangeVisibility(() => {
      if (webviewView.visible) {
        // Do NOT force-reset theme on visibility change (preserves user's chosen Light/Dark mode in localStorage)
        this.refresh();
      }
    });
  }

  render(profile?: string): void {
    if (profile) this.profileSlug = profile;
    if (!this.view) return;
    const { baseUrl } = this.daemon.getEndpoint();
    this.renderSeq += 1;
    this.view.webview.html = buildEmbedHtml(baseUrl, currentTheme(), 'sidebar', this.profileSlug, 'overview', this.renderSeq);
  }

  refresh(): void {
    this.view?.webview.postMessage({ type: 'shande:hostRefresh' });
  }

  syncTheme(): void {
    this.view?.webview.postMessage({ type: 'shande:hostTheme', theme: currentTheme() });
  }

  syncLang(lang: 'zh' | 'en'): void {
    this.view?.webview.postMessage({ type: 'shande:hostLang', lang });
  }
}

export function openDashboardPanel(
  daemon: DaemonManager,
  profile = 'default',
  existing?: vscode.WebviewPanel
): vscode.WebviewPanel {
  if (existing) {
    existing.reveal(vscode.ViewColumn.One);
    return existing;
  }
  const { baseUrl } = daemon.getEndpoint();
  const panel = vscode.window.createWebviewPanel(
    'shandeSwitch.dashboard',
    'Shande Switch — Token DevTools',
    vscode.ViewColumn.One,
    { enableScripts: true, retainContextWhenHidden: true }
  );
  panel.webview.html = buildEmbedHtml(baseUrl, currentTheme(), 'full', profile, 'inspector');
  panel.webview.onDidReceiveMessage((msg) => {
    if (msg?.type === 'openExternal' && msg.url) {
      vscode.env.openExternal(vscode.Uri.parse(msg.url));
    }
  });
  return panel;
}
