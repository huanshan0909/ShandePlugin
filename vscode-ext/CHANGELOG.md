# Changelog

## 0.1.0 — Initial Release
- Embedded zero-dependency Go gateway daemon (`shande-core`) with pure-Go SQLite storage.
- Native support for Anthropic `/v1/messages`, OpenAI `/v1/chat/completions`, and OpenAI `/v1/responses` (Codex) plus real-time Anthropic → OpenAI SSE translation.
- Multi-profile workspace isolation, priority & weighted round-robin routing, wildcard model aliases, and automatic 429/5xx failover with cooldown.
- DevTools Token Inspector: Context Anatomy breakdown, Agent Session context growth & cache curves, readable timeline cards, and raw JSON audit.
- Bilingual (ZH/EN) UI, IDE theme sync, Privacy Mask, and CLI auto-import/sync with rollback snapshots.
