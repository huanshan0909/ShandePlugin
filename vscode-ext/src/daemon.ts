import * as fs from 'fs';
import * as http from 'http';
import * as os from 'os';
import * as path from 'path';
import { spawn } from 'child_process';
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

export const EXPECTED_CORE_VERSION = '0.2.1';

export class DaemonManager {
  private readonly extPath: string;
  private readonly output: vscode.OutputChannel;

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

  async checkHealth(): Promise<{ ok: boolean; version?: string }> {
    const { baseUrl } = this.getEndpoint();
    try {
      const res = await this.httpGet(`${baseUrl}/healthz`, 1200);
      if (res.status === 200) {
        const parsed = JSON.parse(res.body) as { version?: string };
        return { ok: true, version: parsed.version };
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

  async ensureRunning(): Promise<boolean> {
    const health = await this.checkHealth();
    const bin = this.resolveBinary();
    if (health.ok) {
      // Auto-upgrade older running daemon cleanly when plugin updates
      if (bin && health.version && health.version !== EXPECTED_CORE_VERSION) {
        this.output.appendLine(`[Shande Switch] Upgrading running daemon v${health.version} -> v${EXPECTED_CORE_VERSION}`);
        await this.requestShutdown();
        for (let i = 0; i < 12; i++) {
          await new Promise((r) => setTimeout(r, 150));
          if (!(await this.isHealthy())) break;
        }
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

    for (let i = 0; i < 25; i++) {
      await new Promise((r) => setTimeout(r, 200));
      if (await this.isHealthy()) {
        this.output.appendLine(`[Shande Switch] Daemon ready on http://${host}:${port}`);
        return true;
      }
    }
    return false;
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
