import * as fs from 'fs';
import * as http from 'http';
import * as os from 'os';
import * as path from 'path';
import { execFileSync, spawn } from 'child_process';
import * as vscode from 'vscode';

export interface DaemonStatus {
  version: string;
  host: string;
  port: number;
  active_profile: string;
  provider_count: number;
  profile_count: number;
  today?: {
    total_requests: number;
    total_tokens: number;
    total_cost_usd: number;
    cache_hit_rate: number;
  };
}

export interface ProfileSummary {
  id: string;
  slug: string;
  name: string;
  description?: string;
}

export const EXPECTED_CORE_VERSION = '0.2.4';

export function compareSemver(a?: string, b?: string): number {
  const pa = (a || '0.0.0').replace(/^v/i, '').split('.').map((x) => parseInt(x, 10) || 0);
  const pb = (b || '0.0.0').replace(/^v/i, '').split('.').map((x) => parseInt(x, 10) || 0);
  const len = Math.max(pa.length, pb.length, 3);
  for (let i = 0; i < len; i++) {
    const da = pa[i] ?? 0;
    const db = pb[i] ?? 0;
    if (da !== db) return da - db;
  }
  return 0;
}

export class DaemonManager {
  private readonly extPath: string;
  private readonly output: vscode.OutputChannel;
  private startInFlight?: Promise<boolean>;

  constructor(extPath: string, output: vscode.OutputChannel) {
    this.extPath = extPath;
    this.output = output;
  }

  getEndpoint(): { host: string; port: number; baseUrl: string } {
    const cfg = vscode.workspace.getConfiguration('shandeSwitch');
    const host = cfg.get<string>('host', '127.0.0.1');
    const port = cfg.get<number>('port', 18765);
    return { host, port, baseUrl: `http://${host}:${port}` };
  }

  async checkHealth(): Promise<{ ok: boolean; version?: string; service?: string }> {
    const { baseUrl } = this.getEndpoint();
    try {
      const res = await this.httpGet(`${baseUrl}/healthz`, 1200);
      if (res.status === 200) {
        const parsed = JSON.parse(res.body) as { version?: string; service?: string };
        return { ok: true, version: parsed.version, service: parsed.service };
      }
    } catch {
      // ignore
    }
    return { ok: false };
  }

  async isHealthy(): Promise<boolean> {
    return (await this.checkHealth()).ok;
  }

  async requestShutdown(): Promise<void> {
    const { host, port } = this.getEndpoint();
    await new Promise<void>((resolve) => {
      const req = http.request({ hostname: host, port, path: '/api/v1/shutdown', method: 'POST', timeout: 1500 }, (res) => {
        res.resume();
        resolve();
      });
      req.on('error', () => resolve());
      req.on('timeout', () => { req.destroy(); resolve(); });
      req.end();
    });
  }

  private readDaemonPid(expectedHost: string, expectedPort: number): number | null {
    try {
      const p = path.join(os.homedir(), '.shande-switch', 'daemon.json');
      if (!fs.existsSync(p)) return null;
      const parsed = JSON.parse(fs.readFileSync(p, 'utf8')) as { pid?: number; host?: string; port?: number };
      if (parsed.host && parsed.host !== expectedHost) return null;
      if (typeof parsed.port === 'number' && parsed.port !== expectedPort) return null;
      return typeof parsed.pid === 'number' && parsed.pid > 0 ? parsed.pid : null;
    } catch {
      return null;
    }
  }

  private killPid(pid: number): void {
    try {
      if (process.platform === 'win32') {
        execFileSync('taskkill', ['/F', '/PID', String(pid)], { stdio: 'ignore', windowsHide: true });
      } else {
        process.kill(pid, 'SIGKILL');
      }
    } catch {
      // ignore if process already exited
    }
  }

  private killAllShandeCore(): void {
    try {
      if (process.platform === 'win32') {
        execFileSync('taskkill', ['/F', '/IM', 'shande-core.exe'], { stdio: 'ignore', windowsHide: true });
      } else {
        execFileSync('pkill', ['-9', '-x', 'shande-core'], { stdio: 'ignore' });
      }
    } catch {
      // ignore
    }
  }

  async forceStopRunningDaemon(): Promise<void> {
    const { host, port } = this.getEndpoint();
    // Step 1: graceful HTTP shutdown (supported on shande-core >= 0.2.0)
    await this.requestShutdown();
    for (let i = 0; i < 8; i++) {
      await new Promise((r) => setTimeout(r, 150));
      if (!(await this.isHealthy())) return;
    }

    // Step 2: zombie daemon without /api/v1/shutdown (e.g. v0.1.0) — kill PID only if daemon.json matches our host:port
    const pid = this.readDaemonPid(host, port);
    if (pid) {
      this.output.appendLine(`[Shande Switch] Force-stopping legacy daemon PID ${pid} (${host}:${port})`);
      this.killPid(pid);
      for (let i = 0; i < 8; i++) {
        await new Promise((r) => setTimeout(r, 150));
        if (!(await this.isHealthy())) return;
      }
    }

    // Step 3: final fallback on default port if healthz confirmed it's shande-core holding the port
    const still = await this.checkHealth();
    if (port === 18765 && still.ok && still.service === 'shande-core') {
      this.output.appendLine('[Shande Switch] Force-stopping remaining shande-core process on default port');
      this.killAllShandeCore();
      for (let i = 0; i < 10; i++) {
        await new Promise((r) => setTimeout(r, 150));
        if (!(await this.isHealthy())) return;
      }
    }
  }

  async ensureRunning(): Promise<boolean> {
    if (this.startInFlight) {
      return this.startInFlight;
    }
    this.startInFlight = this.ensureRunningInternal().finally(() => {
      this.startInFlight = undefined;
    });
    return this.startInFlight;
  }

  private async ensureRunningInternal(): Promise<boolean> {
    const health = await this.checkHealth();
    const bin = this.resolveBinary();
    if (health.ok) {
      const runningVer = health.version || '0.0.0';
      // Upgrade ONLY when running daemon is OLDER than EXPECTED_CORE_VERSION (never downgrade a newer sibling IDE's daemon!)
      if (bin && compareSemver(runningVer, EXPECTED_CORE_VERSION) < 0) {
        this.output.appendLine(`[Shande Switch] Upgrading running daemon v${runningVer} -> v${EXPECTED_CORE_VERSION}`);
        await this.forceStopRunningDaemon();
      } else {
        return true;
      }
    }
    if (!bin) {
      this.output.appendLine('[Shande Switch] shande-core binary not found.');
      return false;
    }

    const { host, port } = this.getEndpoint();
    this.output.appendLine(`[Shande Switch] Launching ${bin} on ${host}:${port}`);

    if (process.platform !== 'win32') {
      try {
        fs.chmodSync(bin, 0o755);
      } catch {
        // ignore if read-only
      }
    }

    const child = spawn(bin, ['-host', host, '-port', String(port)], {
      detached: true,
      stdio: 'ignore',
      windowsHide: true,
    });
    child.unref();

    for (let i = 0; i < 30; i++) {
      await new Promise((r) => setTimeout(r, 200));
      const h = await this.checkHealth();
      if (h.ok && compareSemver(h.version || '0.0.0', EXPECTED_CORE_VERSION) >= 0) {
        this.output.appendLine(`[Shande Switch] Daemon v${h.version} ready on http://${host}:${port}`);
        return true;
      }
    }
    const finalH = await this.checkHealth();
    this.output.appendLine(`[Shande Switch] Warning: expected v${EXPECTED_CORE_VERSION} but saw ${JSON.stringify(finalH)}`);
    return finalH.ok;
  }

  resolveBinary(): string | null {
    const cfgPath = vscode.workspace.getConfiguration('shandeSwitch').get<string>('coreBinaryPath', '').trim();
    if (cfgPath && fs.existsSync(cfgPath)) {
      return cfgPath;
    }

    const ext = process.platform === 'win32' ? '.exe' : '';
    const binName = `shande-core${ext}`;
    const platKey = `${process.platform}-${process.arch}`;

    const candidates = [
      path.join(this.extPath, 'bin', platKey, binName),
      path.join(this.extPath, 'bin', binName),
      path.join(this.extPath, '..', 'core', binName),
      path.join(os.homedir(), '.shande-switch', 'bin', binName),
    ];

    for (const c of candidates) {
      if (fs.existsSync(c)) {
        return c;
      }
    }
    return null;
  }

  async fetchStatus(): Promise<DaemonStatus | null> {
    const { baseUrl } = this.getEndpoint();
    try {
      const res = await this.httpGet(`${baseUrl}/api/v1/status`, 2500);
      if (res.status === 200) {
        return JSON.parse(res.body) as DaemonStatus;
      }
    } catch {
      // ignore
    }
    return null;
  }

  async fetchProfiles(): Promise<ProfileSummary[]> {
    const { baseUrl } = this.getEndpoint();
    try {
      const res = await this.httpGet(`${baseUrl}/api/v1/profiles`, 2500);
      if (res.status === 200) {
        const parsed = JSON.parse(res.body) as { profiles?: ProfileSummary[] };
        return parsed.profiles ?? [];
      }
    } catch {
      // ignore
    }
    return [];
  }

  async updateLanguage(lang: 'zh' | 'en'): Promise<void> {
    const { host, port } = this.getEndpoint();
    const payload = JSON.stringify({ language: lang });
    await new Promise<void>((resolve) => {
      const req = http.request(
        {
          hostname: host,
          port,
          path: '/api/v1/config',
          method: 'PATCH',
          timeout: 2000,
          headers: {
            'Content-Type': 'application/json',
            'Content-Length': Buffer.byteLength(payload),
          },
        },
        (res) => {
          res.resume();
          resolve();
        }
      );
      req.on('error', () => resolve());
      req.on('timeout', () => {
        req.destroy();
        resolve();
      });
      req.write(payload);
      req.end();
    });
  }

  private httpGet(url: string, timeoutMs: number): Promise<{ status: number; body: string }> {
    return new Promise((resolve, reject) => {
      const req = http.get(url, { timeout: timeoutMs }, (res) => {
        let body = '';
        res.on('data', (chunk) => (body += chunk));
        res.on('end', () => resolve({ status: res.statusCode ?? 0, body }));
      });
      req.on('error', reject);
      req.on('timeout', () => {
        req.destroy();
        reject(new Error('timeout'));
      });
    });
  }
}
