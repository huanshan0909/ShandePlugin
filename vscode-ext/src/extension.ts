import * as vscode from 'vscode';
import { DaemonManager } from './daemon';
import { openDashboardPanel, SidebarViewProvider } from './webview';

const WORKSPACE_PROFILE_KEY = 'shandeSwitch.workspaceProfile';

function currentLang(): 'zh' | 'en' {
  const cfg = vscode.workspace.getConfiguration('shandeSwitch').get<string>('language', 'auto');
  if (cfg === 'zh' || cfg === 'en') return cfg;
  return vscode.env.language.toLowerCase().startsWith('zh') ? 'zh' : 'en';
}

function tr(zh: string, en: string): string {
  return currentLang() === 'zh' ? zh : en;
}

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
  let dashboardPanel: vscode.WebviewPanel | undefined;

  const getWorkspaceProfile = (): string =>
    context.workspaceState.get<string>(WORKSPACE_PROFILE_KEY, 'default');

  const applyTerminalEnv = () => {
    const cfg = vscode.workspace.getConfiguration('shandeSwitch');
    const inject = cfg.get<boolean>('injectTerminalEnv', false);
    const col = context.environmentVariableCollection;
    col.clear();
    if (!inject) {
      col.description = tr('Shande Switch 终端自动注入已关闭', 'Shande Switch terminal injection disabled');
      return;
    }
    const { baseUrl } = daemon.getEndpoint();
    const profile = getWorkspaceProfile();
    const vKey = `sk-shande-${profile}`;
    col.description = tr(`Shande Switch 本地代理已激活（Profile: ${profile}）`, `Shande Switch proxy active (profile: ${profile})`);
    col.replace('ANTHROPIC_BASE_URL', `${baseUrl}/p/${profile}/anthropic`);
    col.replace('ANTHROPIC_API_KEY', vKey);
    col.replace('ANTHROPIC_AUTH_TOKEN', vKey);
    col.replace('OPENAI_BASE_URL', `${baseUrl}/p/${profile}/openai/v1`);
    col.replace('OPENAI_API_KEY', vKey);
    col.replace('SHANDE_OPENAI_API_KEY', vKey);
  };

  const statusBar = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Right, 100);
  statusBar.command = 'shandeSwitch.quickMenu';
  statusBar.text = `$(arrow-swap) Shande: ${tr('启动中…', 'starting…')}`;
  statusBar.tooltip = tr('Shande Switch — 点击切换 Profile 或打开 Token 透视', 'Shande Switch — Click to switch profile or open Token DevTools');
  statusBar.show();
  context.subscriptions.push(statusBar);

  const refreshStatusBar = async () => {
    const st = await daemon.fetchStatus();
    const profile = getWorkspaceProfile();
    if (!st) {
      statusBar.text = `$(warning) Shande: ${tr('离线', 'Offline')}`;
      statusBar.tooltip = tr('shande-core 未启动，点击启动或重连', 'shande-core is not running. Click to start or configure.');
      return;
    }
    const tok = fmtTokens(st.today?.total_tokens ?? 0);
    const cost = fmtCost(st.today?.total_cost_usd ?? 0);
    const cachePct = Math.round((st.today?.cache_hit_rate ?? 0) * 100);
    statusBar.text = `$(arrow-swap) ${profile} | ${tok} (${cost}) | ${cachePct}%`;
    statusBar.tooltip = tr(
      `Shande Switch v${st.version}\n当前项目 Profile: ${profile}（全局：${st.active_profile}）\n渠道数：${st.provider_count}\n今日：${st.today?.total_requests ?? 0} 次请求 · ${tok} tok · ${cost} · 缓存 ${cachePct}%`,
      `Shande Switch v${st.version}\nProfile: ${profile} (Global: ${st.active_profile})\nProviders: ${st.provider_count}\nToday: ${st.today?.total_requests ?? 0} reqs · ${tok} tokens · ${cost} · Cache ${cachePct}%`
    );
  };

  const sidebar = new SidebarViewProvider(daemon, getWorkspaceProfile(), async (slug) => {
    await context.workspaceState.update(WORKSPACE_PROFILE_KEY, slug);
    applyTerminalEnv();
    await refreshStatusBar();
  });

  context.subscriptions.push(
    output,
    vscode.window.registerWebviewViewProvider('shandeSwitch.sidebarView', sidebar, {
      webviewOptions: { retainContextWhenHidden: true },
    })
  );

  context.subscriptions.push(
    vscode.commands.registerCommand('shandeSwitch.refreshView', async () => {
      const ok = await daemon.ensureRunning();
      if (ok) {
        sidebar.render(getWorkspaceProfile());
        dashboardPanel?.webview.postMessage({ type: 'shande:hostRefresh' });
      }
      await refreshStatusBar();
    }),

    vscode.commands.registerCommand('shandeSwitch.openDashboard', async () => {
      await daemon.ensureRunning();
      const wasExisting = Boolean(dashboardPanel);
      dashboardPanel = openDashboardPanel(daemon, getWorkspaceProfile(), dashboardPanel);
      if (!wasExisting) {
        dashboardPanel.onDidDispose(() => {
          dashboardPanel = undefined;
        });
      }
    }),

    vscode.commands.registerCommand('shandeSwitch.openInBrowser', async () => {
      await daemon.ensureRunning();
      const { baseUrl } = daemon.getEndpoint();
      vscode.env.openExternal(vscode.Uri.parse(`${baseUrl}/?lang=${currentLang()}`));
    }),

    vscode.commands.registerCommand('shandeSwitch.switchProfile', async () => {
      await daemon.ensureRunning();
      const profiles = await daemon.fetchProfiles();
      if (profiles.length === 0) {
        vscode.window.showWarningMessage(tr('无法从 shande-core 获取 Profile 列表。', 'Shande Switch: Could not fetch profiles from shande-core.'));
        return;
      }
      const cur = getWorkspaceProfile();
      const picked = await vscode.window.showQuickPick(
        profiles.map((p) => ({
          label: `${p.slug === cur ? '$(check) ' : ''}${p.name}`,
          description: `/${p.slug}`,
          detail: p.description || `/p/${p.slug}/anthropic & /openai/v1`,
          slug: p.slug,
        })),
        { placeHolder: tr('选择当前工作区的 Shande Switch Profile', 'Select Shande Switch Profile for this Workspace') }
      );
      if (!picked) return;
      await context.workspaceState.update(WORKSPACE_PROFILE_KEY, picked.slug);
      applyTerminalEnv();
      sidebar.render(picked.slug);
      await refreshStatusBar();
      vscode.window.showInformationMessage(
        tr(
          `Shande Switch：当前工作区 Profile 已切换为「${picked.slug}」，新开终端将自动路由至 /p/${picked.slug}。`,
          `Shande Switch: Workspace profile switched to "${picked.slug}". New terminals will automatically route via /p/${picked.slug}.`
        )
      );
    }),

    vscode.commands.registerCommand('shandeSwitch.toggleTerminalInject', async () => {
      const cfg = vscode.workspace.getConfiguration('shandeSwitch');
      const next = !cfg.get<boolean>('injectTerminalEnv', false);
      const target =
        vscode.workspace.workspaceFolders && vscode.workspace.workspaceFolders.length > 0
          ? vscode.ConfigurationTarget.Workspace
          : vscode.ConfigurationTarget.Global;
      await cfg.update('injectTerminalEnv', next, target);
      applyTerminalEnv();
      vscode.window.showInformationMessage(
        tr(
          `Shande Switch：终端环境变量自动注入已${next ? '开启' : '关闭'}。`,
          `Shande Switch: Terminal env auto-injection is now ${next ? 'ENABLED' : 'DISABLED'}.`
        )
      );
    }),

    vscode.commands.registerCommand('shandeSwitch.toggleLanguage', async () => {
      const next: 'zh' | 'en' = currentLang() === 'zh' ? 'en' : 'zh';
      await vscode.workspace.getConfiguration('shandeSwitch').update('language', next, vscode.ConfigurationTarget.Global);
      await daemon.updateLanguage(next);
      sidebar.syncLang(next);
      dashboardPanel?.webview.postMessage({ type: 'shande:hostLang', lang: next });
      await refreshStatusBar();
      vscode.window.showInformationMessage(
        next === 'zh' ? 'Shande Switch：已切换为中文界面。' : 'Shande Switch: Switched UI language to English.'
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
      vscode.window.showInformationMessage(
        tr(`已复制 Profile「${profile}」的 .env 环境变量到剪贴板。`, `Copied .env snippet for profile "${profile}" to clipboard.`)
      );
    }),

    vscode.commands.registerCommand('shandeSwitch.restartDaemon', async () => {
      await daemon.forceStopRunningDaemon();
      await new Promise((r) => setTimeout(r, 250));
      const ok = await daemon.ensureRunning();
      if (ok) {
        sidebar.render(getWorkspaceProfile());
        await refreshStatusBar();
        vscode.window.showInformationMessage(tr('Shande Switch Core 已重启并连接成功。', 'Shande Switch Core restarted and connected.'));
      } else {
        vscode.window.showErrorMessage(tr('无法找到或启动 shande-core 二进制文件。', 'Shande Switch: Failed to locate or start shande-core binary.'));
      }
    }),

    vscode.commands.registerCommand('shandeSwitch.quickMenu', async () => {
      const cfg = vscode.workspace.getConfiguration('shandeSwitch');
      const injectOn = cfg.get<boolean>('injectTerminalEnv', false);
      const profile = getWorkspaceProfile();
      const langSwitch = currentLang() === 'zh' ? '中文 → English' : 'English → 中文';
      const choice = await vscode.window.showQuickPick(
        [
          { label: `$(dashboard) ${tr('打开 Token 透视面板', 'Open Token DevTools Panel')}`, cmd: 'shandeSwitch.openDashboard' },
          { label: `$(link-external) ${tr('在浏览器全屏打开', 'Open Full-Screen in Browser')}`, cmd: 'shandeSwitch.openInBrowser' },
          { label: `$(git-branch) ${tr(`切换工作区 Profile（当前：${profile}）`, `Switch Workspace Profile (current: ${profile})`)}`, cmd: 'shandeSwitch.switchProfile' },
          {
            label: `$(terminal) ${tr(
              `终端环境变量自动注入：${injectOn ? '已开启' : '已关闭'}（点击切换）`,
              `Terminal Auto-Injection: ${injectOn ? 'ON' : 'OFF'} (click to toggle)`
            )}`,
            cmd: 'shandeSwitch.toggleTerminalInject',
          },
          { label: `$(globe) ${tr(`切换界面语言（${langSwitch}）`, `Switch Language (${langSwitch})`)}`, cmd: 'shandeSwitch.toggleLanguage' },
          { label: `$(copy) ${tr('复制当前项目 .env 片段', 'Copy .env Snippet for Custom Scripts')}`, cmd: 'shandeSwitch.copyEnv' },
          { label: `$(sync) ${tr('启动 / 重连 shande-core', 'Start / Reconnect shande-core')}`, cmd: 'shandeSwitch.restartDaemon' },
        ],
        { placeHolder: tr('Shande Switch — 多 API 路由与 Token 透视', 'Shande Switch — Multi-API Router & Token DevTools') }
      );
      if (choice) {
        await vscode.commands.executeCommand(choice.cmd);
      }
    })
  );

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

  applyTerminalEnv();
  const autoStart = vscode.workspace.getConfiguration('shandeSwitch').get<boolean>('autoStart', true);
  if (autoStart) {
    const ok = await daemon.ensureRunning();
    if (ok) {
      sidebar.render(getWorkspaceProfile());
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
