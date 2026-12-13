# Shande Switch — Multi-API Router & Token DevTools

> All-in-one Multi-API Gateway, Workspace-Isolated Router, Auto-Failover Manager, and DevTools-grade Token & Agent Session Inspector for **Claude Code**, **Codex CLI**, and custom **Anthropic / OpenAI SDK** projects.

## Highlights

- **Multi-API Provider Pool**: Aggregate official & third-party relay endpoints (`Anthropic /v1/messages`, `OpenAI /v1/chat/completions`, `OpenAI /v1/responses`) with smart Base URL normalization, custom auth headers, latency testing, and relay billing multipliers.
- **Workspace Isolation & Smart Routing**: Assign separate API profiles per workspace (`/p/<profile>/anthropic`, `/p/<profile>/openai/v1`), auto-inject terminal environment variables, map models with wildcards, translate **Anthropic ↔ OpenAI** in real time, and failover automatically on `429/5xx/401/402`.
- **Token & Agent Session DevTools**:
  - Exact streaming extraction of `input`, `output`, `cache_write`, `cache_read`, and `thinking/reasoning` tokens, plus TTFT, TPS, cache hit rate, and estimated cost savings.
  - **Context Anatomy Bar** showing `System Prompt`, `Tool Definitions`, `History`, and `Current Turn` proportions.
  - **Agent Session Tracking** with context growth & cache hit curves across multi-turn agent loops.
  - Readable conversation timeline + raw request/response JSON viewer + one-click Privacy Mask for screenshots.
- **100% Local-First & Secure**: Zero telemetry, AES-256-GCM local key encryption, and one-click snapshot backup & rollback for `~/.claude/settings.json` and `~/.codex/config.toml`.

## Source & Feedback

- GitHub: https://github.com/huanshan0909/-ShandePlugin
- Issues: https://github.com/huanshan0909/-ShandePlugin/issues
