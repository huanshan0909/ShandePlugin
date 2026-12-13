# Changelog

## 0.2.4 — Deep Full-Stack Audit Overhaul (DB Size, Cost Accuracy, Security & Polish)
- **95%+ SQLite Size Reduction & 10x Faster Startup**: Eliminated $O(N^2)$ duplicate history storage in local watcher (reducing real-world `shande.db` from 445 MB to single-digit MBs and cold scan from 27s to ~2.5s), plus automatic startup/save retention pruning with `VACUUM`.
- **Accurate Codex SQLite Costing & Zero Double-Counting**: Added realistic cache-read split, capped output estimation, prevented re-ingestion when Codex prunes `.jsonl` rollouts, sanitized `<environment_context>` / punctuation-only session titles, and parsed subagent JSON source labels cleanly.
- **Safer Defaults & Real Direct-Mode Switching**: `injectTerminalEnv` now defaults to `false` (opt-in only for Local Proxy Mode so terminals are never unexpectedly hijacked); Sidebar "Switch to Primary" now automatically syncs Direct Mode `~/.claude/settings.json` / `~/.codex/config.toml` when clients are not proxied.
- **Security & Syncer Accuracy**: Restricted localhost CORS and WebSocket `CheckOrigin` strictly to loopback/IDE origins; fixed `detectCodex` to read active `[model_providers.<active>]` instead of first `base_url`; fixed `ANTHROPIC_AUTH_TOKEN` Bearer auth import + deduplication; safe TOML escaping & sub-table preservation; millisecond backup IDs.
- **Cross-Protocol & IDE Reliability**: Fixed Anthropic SSE `content_block_stop` before `tool_use` and non-streaming cache subtraction; fixed Light-mode contrast across Inspector & Settings, `InspectorPage` deep-link preservation, Settings error handling, VS Code theme preservation on sidebar reopen, and PyCharm non-EDT refresh + synchronized daemon startup + `ActionUpdateThread.BGT`.

## 0.2.3 — Bulletproof Legacy Daemon Upgrade, WAL Watcher & Version Visibility
- Fixed critical upgrade bug where upgrading from `v0.1.0` (which lacked `/api/v1/shutdown`) left the old zombie `shande-core` process holding port `18765`, causing VS Code to keep rendering old `v0.1.0` UI, broken `window.confirm` deletes, and missing token history.
- Enforced strict SemVer comparison (`running < expected`) so older sibling IDEs (e.g. PyCharm `0.2.1`) never downgrade a newer `shande-core` daemon, plus PID/process fallback kill for legacy daemons and strict post-launch version verification.
- Added `Cache-Control: no-store` on embedded `index.html`, versioned Webview/JCEF URLs, live core version badge (`v0.2.3`) in Sidebar & Web header, dynamic `state_*.sqlite` + `-wal` tracking, and automatic `7D -> All` expansion when older history exists.

## 0.2.2 — VS Code Codex SQLite History Watcher & Auto-Sidebar Detection
- Added read-only SQLite watcher for `~/.codex/state_5.sqlite` + `~/.codex/thread_history_1.sqlite` to capture ALL VS Code Codex conversations, tool calls, reasoning, and tokens even when JSONL rollout files were pruned.
- Auto-activates compact IDE SidebarMode whenever embedded in any narrow panel (`< 680px`), guaranteeing a dedicated sidebar layout instead of the full web layout.

## 0.2.1 — Crisp Light Default, Neutral Palette & Strict Protocol Filter
- Sidebar Quick Switcher now strictly displays only matching providers per protocol tab (`Anthropic` vs `OpenAI / Codex`).
- Defaulted to crisp Light theme with sharp ClearType font rendering (removed fuzzy antialiased/blur artifacts), replaced purple dark-mode tint with neutral charcoal + blue palette, and persisted user theme preference.

## 0.2.0 — Dedicated IDE Sidebar Mode, Local Codex/Claude Watcher & Full QA Overhaul
- **Zero-Invasive Local Session Watcher**: Automatically tails `~/.codex/sessions` and `~/.claude/projects` in real time — inspect full conversations, exact cache/reasoning tokens, and costs even when using direct URLs without proxy.
- **Dedicated IDE Sidebar Mode (`?mode=sidebar`)**: Engineered specifically for 220px–420px VS Code & PyCharm sidebars with 0px horizontal overflow, 2×2 compact token KPIs (`24H / 7D / All`), quick `cc-switch` primary provider switcher, and click-to-inspect deep links to Full Web DevTools.
- **Native IDE Controls & Shortcuts**: Added VS Code `view/title` icons (Refresh, Switch Profile, 中/EN, Open in Browser), `Ctrl+Alt+B` / `Cmd+Alt+B` browser shortcut, fixed iframe → host `openExternal` bridge, and automatic `shande-core` version hot-upgrade.
- **Non-Destructive Codex Config Sync**: Preserves existing MCP servers, projects, plugins, and custom providers; adds explicit Direct Switch vs Local Proxy mode.
- **Critical Bug Fixes**: Fixed Overview SQLite trend chart, Provider modal default `1.0` step validation, replaced all `window.confirm` with inline 2-step delete, fixed Chinese profile names, WebSocket write mutex, and Token Inspector right-edge wrapping.

## 0.1.1 — UI Polish, Icons & Full Bilingual Experience
- Redesigned Dual-Node API Switch icons across VS Code Activity Bar, PyCharm New UI sidebar (monochrome dark/light adaptive), and Marketplace listings.
- Full Chinese / English (`中文 / EN`) switching across Web UI, VS Code QuickPick/Status Bar, and PyCharm Tool Window/Status Bar.
- Fixed PyCharm JCEF blank panel initialization with auto-retry and replaced clunky Swing toolbar with native JetBrains title bar actions.
- Upgraded Web UI visual hierarchy: compact horizontal pill navigation for narrow IDE panels, gradient KPI cards, Quick Local Proxy Endpoints strip, and Provider Quick Presets.

## 0.1.0 — Initial Release
- Embedded zero-dependency Go gateway daemon (`shande-core`) with pure-Go SQLite storage.
- Native support for Anthropic `/v1/messages`, OpenAI `/v1/chat/completions`, and OpenAI `/v1/responses` (Codex) plus real-time Anthropic → OpenAI SSE translation.
- Multi-profile workspace isolation, priority & weighted round-robin routing, wildcard model aliases, and automatic 429/5xx failover with cooldown.
- DevTools Token Inspector: Context Anatomy breakdown, Agent Session context growth & cache curves, readable timeline cards, and raw JSON audit.
