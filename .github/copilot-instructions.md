# GitHub Copilot Instructions

Follow `AGENTS.md` and `REVIEW.md` at the repository root as the single source of truth for all code, review, and testing work.

Key non-negotiable guardrails:
1. Use `common.Marshal` / `common.Unmarshal` in Go business code (never raw `encoding/json`).
2. Keep database code compatible with SQLite, MySQL, and PostgreSQL simultaneously.
3. Never commit secrets, PII, real domains, or private operational configs.
4. Keep SuperMoli extensions modular to minimize merge conflicts with `upstream` (`QuantumNous/new-api`).
5. For frontend changes, follow `web/AGENTS.md`, reuse existing components in `web/src/components/`, and keep all 7 locale files synchronized.
