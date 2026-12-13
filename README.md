# Shande Switch

> **All-in-one Multi-API Router, Failover Manager & DevTools-grade Token / Agent Session Inspector** for **VS Code** & **PyCharm (JetBrains)**.
> Built for **Claude Code**, **Codex CLI**, and custom **Anthropic / OpenAI SDK** projects (including third-party relays / non-official Base URLs).

---

## Core Highlights

- **Multi-API Provider Pool**: Manage multiple official & relay endpoints (`Anthropic /v1/messages`, `OpenAI /v1/chat/completions`, `OpenAI /v1/responses`), with automatic Base URL normalization, flexible auth headers (`x-api-key` / `Bearer` / custom), latency testing, and per-provider billing multipliers (e.g. `0.2x`).
- **Smart Routing & Workspace Isolation**:
  - Dedicated project-isolated endpoints (`/p/<profile>/anthropic`, `/p/<profile>/openai/v1`) and virtual keys (`sk-shande-<profile>`) so multiple VS Code / PyCharm windows never conflict.
  - Priority failover & weighted round-robin load balancing with automatic `401/402/403/429/5xx` failover and cooldown circuit breaking.
  - Wildcard model alias mapping (e.g. `claude-haiku-* -> deepseek-chat`) and real-time **Anthropic ↔ OpenAI** cross-protocol SSE translation.
- **DevTools-Grade Token & Agent Session Inspector**:
  - Exact streaming extraction of `input_tokens`, `output_tokens`, `cache_creation_input_tokens`, `cache_read_input_tokens`, and `reasoning/thinking_tokens`, plus TTFT, TPS, cache hit rate, and estimated savings.
  - **Context Anatomy Bar**: Visual breakdown of `System Prompt`, `Tool Definitions`, `History`, and `Current Turn` calibrated to upstream input tokens.
  - **Agent Session Tracking**: Automatically groups multi-turn Claude Code / Codex runs to visualize context growth curves and cache hit drops.
  - **Readable Timeline + Raw JSON Audit**: Collapsible cards for System, Tools, Thinking, Tool Calls, Tool Results, plus gzip-compressed SQLite storage with automatic retention cleanup.
- **Zero-Dependency Local-First Architecture**:
  - Single-instance Go daemon (`shande-core`, ~12 MB, zero external runtime needed, pure-Go SQLite) shared cleanly across VS Code, PyCharm, and standalone browsers.
  - AES-256-GCM local API key encryption, one-click Privacy Mask for screenshots, and snapshot backup + one-click rollback for `~/.claude/settings.json` and `~/.codex/config.toml`.

---

## Repository Layout

- `core/` — Go single-binary local gateway daemon, protocol translator, SSE/context inspector, pure-Go SQLite storage, CLI syncer, and REST/WebSocket API.
- `web-ui/` — Shared React + TypeScript + Tailwind bilingual (`ZH` / `EN`) control panel embedded directly into `shande-core`.
- `vscode-ext/` — VS Code extension (daemon lifecycle, status bar, QuickPick switcher, embedded Webview + browser popout, workspace terminal env injection).
- `jetbrains-plugin/` — PyCharm / IntelliJ Platform plugin (shared daemon, status bar widget, JCEF ToolWindow with Swing fallback, built-in terminal env injection).
- `scripts/build-all.ps1` — One-click full build & packaging script.
- `docs/ARCHITECTURE.md` — Detailed architecture specification.

---

## Quick Installation

### Install from Official Marketplaces (Recommended)
- **VS Code (Visual Studio Marketplace)**: Search **`Shande Switch`** or visit https://marketplace.visualstudio.com/items?itemName=huanshan0909.shande-switch
- **Cursor / Windsurf / Trae / VSCodium (Open VSX)**: Search **`Shande Switch`** or visit https://open-vsx.org/extension/huanshan0909/shande-switch
- **PyCharm / IntelliJ IDEA / GoLand (JetBrains Marketplace)**: Search **`Shande Switch`** or visit https://plugins.jetbrains.com/plugin/37314-shande-switch

### Manual Local Install
### 1. VS Code
1. Build or locate `vscode-ext/shande-switch-0.1.0.vsix`.
2. In VS Code: `Extensions` → `...` → **Install from VSIX...** → select the `.vsix` file.
3. Click the bottom-right status bar **`⚡ default`** or the **Shande Switch** icon in the Activity Bar.

### 2. PyCharm / IntelliJ IDEA
1. Build or locate `jetbrains-plugin/build/distributions/shande-switch-jetbrains-0.1.0.zip`.
2. In PyCharm: `Settings` → `Plugins` → ⚙️ → **Install Plugin from Disk...** → select the `.zip` file.
3. Open the **Shande Switch** Tool Window on the right or click the bottom-right status bar widget.

### 3. Standalone / Browser Mode
Run `core/shande-core.exe` directly and open `http://127.0.0.1:18765`.

---

## Connecting Clients

When terminal env auto-injection is enabled in VS Code or PyCharm, any new integrated terminal automatically routes `claude`, `codex`, and Python/Node SDK scripts to your workspace's selected Profile:

```bash
ANTHROPIC_BASE_URL=http://127.0.0.1:18765/p/default/anthropic
ANTHROPIC_API_KEY=sk-shande-default
OPENAI_BASE_URL=http://127.0.0.1:18765/p/default/openai/v1
OPENAI_API_KEY=sk-shande-default
```

For external terminals, open **CLI Sync & Settings** in the dashboard to auto-import existing `~/.claude` / `~/.codex` providers or apply proxy configs with automatic backup snapshots.

---

## Building From Source

```powershell
.\scripts\build-all.ps1
# Add -AllPlatforms to cross-compile shande-core for Windows, macOS (arm64/amd64), and Linux
```
