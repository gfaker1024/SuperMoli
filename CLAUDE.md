# CLAUDE.md — Claude Code Entrypoint

## MANDATORY: Read AGENTS.md and REVIEW.md First

Do not treat `@AGENTS.md` as loaded. Before planning, coding, reviewing, or answering repository questions, you MUST use the Read tool on:
1. `AGENTS.md` (single source of truth for engineering, billing, database, frontend, and open-source rules)
2. `REVIEW.md` (risk-tiered pre-PR review checklist)

Additional mandatory read gates when applicable:
- Touching `web/` -> Read `web/AGENTS.md` and `.agents/skills/shadcn-ui/SKILL.md`.
- Touching frontend i18n -> Read `.agents/skills/i18n-translate/SKILL.md`.
- Touching billing/payment/quota -> Read `.agents/rules/billing.md` and `docs/dev/payment-security.md`.
- Syncing upstream `new-api` or reference repos -> Read `docs/dev/upstream-sync.md` and `docs/dev/upstream-registry.json`.
