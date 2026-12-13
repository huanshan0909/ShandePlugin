import * as vscode from 'vscode';
import { DaemonManager } from './daemon';

function buildEmbedHtml(baseUrl: string, theme: 'dark' | 'light', tab = 'overview'): string {
  const src = `${baseUrl}/?embed=1&theme=${theme}&tab=${encodeURIComponent(tab)}`;
  return `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <style>
    html, body, iframe {
      margin: 0; padding: 0; width: 100%; height: 100%; border: 0; overflow: hidden;
      background: ${theme === 'dark' ? '#0b0f17' : '#f8fafc'};
    }
  </style>
</head>
<body>
  <iframe id="shande-frame" src="${src}" allow="clipboard-read; clipboard-write"></iframe>
  <script>
    const vscode = acquireVsCodeApi();
    const frame = document.getElementById('shande-frame');
    window.addEventListener('message', (ev) => {
      if (ev.data && ev.data.type === 'shande:openExternal') {
        vscode.postMessage({ type: 'openExternal', url: ev.data.url || '${baseUrl}' });
      } else if (ev.data && ev.data.type === 'shande:hostTheme') {
        frame.contentWindow?.postMessage({ type: 'shande:theme', theme: ev.data.theme }, '*');
      }
    });
  </script>
</body>
</html>`;
}

function currentTheme(): 'dark' | 'light' {
  const kind = vscode.window.activeColorTheme.kind;
  return kind === vscode.ColorThemeKind.Light || kind === vscode.ColorThemeKind.HighContrastLight
    ? 'light'
    : 'dark';
}

export class SidebarViewProvider implements vscode.WebviewViewProvider {
  private view?: vscode.WebviewView;
  private readonly daemon: DaemonManager;

  constructor(daemon: DaemonManager) {
    this.daemon = daemon;
  }

  resolveWebviewView(webviewView: vscode.WebviewView): void {
    this.view = webviewView;
    webviewView.webview.options = { enableScripts: true };
    this.render();

    webviewView.webview.onDidReceiveMessage((msg) => {
      if (msg?.type === 'openExternal' && msg.url) {
        vscode.env.openExternal(vscode.Uri.parse(msg.url));
      }
    });
  }

  render(): void {
    if (!this.view) return;
    const { baseUrl } = this.daemon.getEndpoint();
    this.view.webview.html = buildEmbedHtml(baseUrl, currentTheme(), 'overview');
  }

  syncTheme(): void {
    this.view?.webview.postMessage({ type: 'shande:hostTheme', theme: currentTheme() });
  }
}

export function openDashboardPanel(daemon: DaemonManager, existing?: vscode.WebviewPanel): vscode.WebviewPanel {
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
  panel.webview.html = buildEmbedHtml(baseUrl, currentTheme(), 'inspector');
  panel.webview.onDidReceiveMessage((msg) => {
    if (msg?.type === 'openExternal' && msg.url) {
      vscode.env.openExternal(vscode.Uri.parse(msg.url));
    }
  });
  return panel;
}
