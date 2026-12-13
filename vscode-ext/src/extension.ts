import * as vscode from 'vscode';
import { DaemonManager } from './daemon';
import { openDashboardPanel, SidebarViewProvider } from './webview';

const WORKSPACE_PROFILE_KEY = 'shandeSwitch.workspaceProfile';

function fmtTokens(n: number): string {
  if (!n) return '0';
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return String(Math.round(n));
}

function fmtCost(usd: number): string {
  if (!usd) return '$0.00';
  return usd < 0.01 ? `$${usd.toFixed(4)}` : `$${usd.toFixed(2)}`;
}

export async function activate(context: vscode.ExtensionContext): Promise<void> {
  const output = vscode.window.createOutputChannel('Shande Switch');
  const daemon = new DaemonManager(context.extensionPath, output);
  const sidebar = new SidebarViewProvider(daemon);
  let dashboardPanel: vscode.WebviewPanel | undefined;

  context.subscriptions.push(
    output,
    vscode.window.registerWebviewViewProvider('shandeSwitch.sidebarView', sidebar, {
      webviewOptions: { retainContextWhenHidden: true },
    })
  );

  // Status Bar Item
  const statusBar = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Right, 100);
  statusBar.command = 'shandeSwitch.quickMenu';
  statusBar.text = '$(zap) Shande: starting…';
  statusBar.tooltip = 'Shande Switch — Click to switch profile or open Token DevTools';
  statusBar.show();
  context.subscriptions.push(statusBar);

  const getWorkspaceProfile = (): string =>
    context.workspaceState.get<string>(WORKSPACE_PROFILE_KEY, 'default');

  const applyTerminalEnv = () => {
    const cfg = vscode.workspace.getConfiguration('shandeSwitch');
    const inject = cfg.get<boolean>('injectTerminalEnv', true);
    const col = context.environmentVariableCollection;
    col.clear();
    if (!inject) {
      col.description = 'Shande Switch terminal injection disabled';
      return;
    }
    const { baseUrl } = daemon.getEndpoint();
    const profile = getWorkspaceProfile();
    const vKey = `sk-shande-${profile}`;
    col.description = `Shande Switch proxy active (profile: ${profile})`;
    col.replace('ANTHROPIC_BASE_URL', `${baseUrl}/p/${profile}/anthropic`);
    col.replace('ANTHROPIC_API_KEY', vKey);
    col.replace('ANTHROPIC_AUTH_TOKEN', vKey);
    col.replace('OPENAI_BASE_URL', `${baseUrl}/p/${profile}/openai/v1`);
    col.replace('OPENAI_API_KEY', vKey);
    col.replace('SHANDE_OPENAI_API_KEY', vKey);
  };

  const refreshStatusBar = async () => {
    const st = await daemon.fetchStatus();
    const profile = getWorkspaceProfile();
    if (!st) {
      statusBar.text = '$(warning) Shande: Offline';
      statusBar.tooltip = 'shande-core is not running. Click to start or configure.';
      return;
    }
    const tok = fmtTokens(st.today?.total_tokens ?? 0);
    const cost = fmtCost(st.today?.total_cost_usd ?? 0);
    const cachePct = Math.round((st.today?.cache_hit_rate ?? 0) * 100);
    statusBar.text = `$(zap) ${profile} | ${tok} (${cost}) | ${cachePct}%`;
    statusBar.tooltip = `Shande Switch v${st.version}\nProfile: ${profile} (Global: ${st.active_profile})\nProviders: ${st.provider_count}\nToday: ${st.today?.total_requests ?? 0} reqs · ${tok} tokens · ${cost} · Cache ${cachePct}%`;
  };

  // Commands
  context.subscriptions.push(
    vscode.commands.registerCommand('shandeSwitch.openDashboard', async () => {
      await daemon.ensureRunning();
      dashboardPanel = openDashboardPanel(daemon, dashboardPanel);
      dashboardPanel.onDidDispose(() => {
        dashboardPanel = undefined;
      });
    }),

    vscode.commands.registerCommand('shandeSwitch.openInBrowser', async () => {
      await daemon.ensureRunning();
      const { baseUrl } = daemon.getEndpoint();
      vscode.env.openExternal(vscode.Uri.parse(baseUrl));
    }),

    vscode.commands.registerCommand('shandeSwitch.switchProfile', async () => {
      await daemon.ensureRunning();
      const profiles = await daemon.fetchProfiles();
      if (profiles.length === 0) {
        vscode.window.showWarningMessage('Shande Switch: Could not fetch profiles from shande-core.');
        return;
      }
      const cur = getWorkspaceProfile();
      const picked = await vscode.window.showQuickPick(
        profiles.map((p) => ({
          label: `${p.slug === cur ? '$(check) ' : ''}${p.name}`,
          description: `/${p.slug}`,
          detail: p.description || `Isolated proxy: /p/${p.slug}/anthropic & /openai/v1`,
          slug: p.slug,
        })),
        { placeHolder: 'Select Shande Switch Profile for this Workspace' }
      );
      if (!picked) return;
      await context.workspaceState.update(WORKSPACE_PROFILE_KEY, picked.slug);
      applyTerminalEnv();
      await refreshStatusBar();
      vscode.window.showInformationMessage(
        `Shande Switch: Workspace profile switched to "${picked.slug}". New terminals will automatically route via /p/${picked.slug}.`
      );
    }),

    vscode.commands.registerCommand('shandeSwitch.toggleTerminalInject', async () => {
      const cfg = vscode.workspace.getConfiguration('shandeSwitch');
      const next = !cfg.get<boolean>('injectTerminalEnv', true);
      await cfg.update('injectTerminalEnv', next, vscode.ConfigurationTarget.Workspace);
      applyTerminalEnv();
      vscode.window.showInformationMessage(
        `Shande Switch: Terminal env auto-injection is now ${next ? 'ENABLED' : 'DISABLED'}.`
      );
    }),

    vscode.commands.registerCommand('shandeSwitch.copyEnv', async () => {
      const { baseUrl } = daemon.getEndpoint();
      const profile = getWorkspaceProfile();
      const vKey = `sk-shande-${profile}`;
      const snippet = [
        `ANTHROPIC_BASE_URL=${baseUrl}/p/${profile}/anthropic`,
        `ANTHROPIC_API_KEY=${vKey}`,
        `ANTHROPIC_AUTH_TOKEN=${vKey}`,
        `OPENAI_BASE_URL=${baseUrl}/p/${profile}/openai/v1`,
        `OPENAI_API_KEY=${vKey}`,
      ].join('\n');
      await vscode.env.clipboard.writeText(snippet);
      vscode.window.showInformationMessage(`Copied .env snippet for profile "${profile}" to clipboard.`);
    }),

    vscode.commands.registerCommand('shandeSwitch.restartDaemon', async () => {
      const ok = await daemon.ensureRunning();
      if (ok) {
        sidebar.render();
        await refreshStatusBar();
        vscode.window.showInformationMessage('Shande Switch Core is running and connected.');
      } else {
        vscode.window.showErrorMessage('Shande Switch: Failed to locate or start shande-core binary.');
      }
    }),

    vscode.commands.registerCommand('shandeSwitch.quickMenu', async () => {
      const cfg = vscode.workspace.getConfiguration('shandeSwitch');
      const injectOn = cfg.get<boolean>('injectTerminalEnv', true);
      const profile = getWorkspaceProfile();
      const choice = await vscode.window.showQuickPick(
        [
          { label: '$(dashboard) Open Token DevTools Panel', cmd: 'shandeSwitch.openDashboard' },
          { label: '$(link-external) Open Full-Screen in Browser', cmd: 'shandeSwitch.openInBrowser' },
          { label: `$(git-branch) Switch Workspace Profile (current: ${profile})`, cmd: 'shandeSwitch.switchProfile' },
          {
            label: `$(terminal) Terminal Auto-Injection: ${injectOn ? 'ON' : 'OFF'} (click to toggle)`,
            cmd: 'shandeSwitch.toggleTerminalInject',
          },
          { label: '$(copy) Copy .env Snippet for Custom Scripts', cmd: 'shandeSwitch.copyEnv' },
          { label: '$(sync) Start / Reconnect shande-core', cmd: 'shandeSwitch.restartDaemon' },
        ],
        { placeHolder: 'Shande Switch — Multi-API Router & Token DevTools' }
      );
      if (choice) {
        await vscode.commands.executeCommand(choice.cmd);
      }
    })
  );

  // Sync theme changes to embedded webviews
  context.subscriptions.push(
    vscode.window.onDidChangeActiveColorTheme(() => {
      sidebar.syncTheme();
      const theme =
        vscode.window.activeColorTheme.kind === vscode.ColorThemeKind.Light ||
        vscode.window.activeColorTheme.kind === vscode.ColorThemeKind.HighContrastLight
          ? 'light'
          : 'dark';
      dashboardPanel?.webview.postMessage({ type: 'shande:hostTheme', theme });
    }),
    vscode.workspace.onDidChangeConfiguration((e) => {
      if (e.affectsConfiguration('shandeSwitch')) {
        applyTerminalEnv();
        refreshStatusBar();
      }
    })
  );

  // Startup sequence
  applyTerminalEnv();
  const autoStart = vscode.workspace.getConfiguration('shandeSwitch').get<boolean>('autoStart', true);
  if (autoStart) {
    const ok = await daemon.ensureRunning();
    if (ok) {
      sidebar.render();
    }
  }
  await refreshStatusBar();

  const timer = setInterval(() => {
    refreshStatusBar().catch(() => {});
  }, 5000);
  context.subscriptions.push({ dispose: () => clearInterval(timer) });
}

export function deactivate(): void {
  // Keep shande-core running detached so sibling IDE windows (VS Code / PyCharm) stay connected.
}
