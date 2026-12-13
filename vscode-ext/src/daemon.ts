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

  async isHealthy(): Promise<boolean> {
    const { baseUrl } = this.getEndpoint();
    try {
      const res = await this.httpGet(`${baseUrl}/healthz`, 1200);
      return res.status === 200;
    } catch {
      return false;
    }
  }

  async ensureRunning(): Promise<boolean> {
    if (await this.isHealthy()) {
      return true;
    }
    const bin = this.resolveBinary();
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
