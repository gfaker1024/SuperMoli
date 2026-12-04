# ADR-0001: Dual-Repository Boundary and Clean Upstream Fork Lineage

- **Status**: Accepted (2026-12-04)
- **Context**: Early iterations mixed product code with personal contact details, production domains, server backups, and 50 GB of local caches/logs in a single workspace.
- **Decision**:
  1. Separate **public open-source product code** (`Project_supermoli_rc`) from **private operational configs/runbooks** (`supermoli-ops-private`).
  2. Start `main` directly on official `QuantumNous/new-api` tag `v1.0.0-rc.47` with clean, sanitized topic commits so `git fetch upstream` / `cherry-pick` / `merge` stay natively supported with zero historical PII/secret leakage.
  3. Parameterize all branding, domains, contact channels (`BUSINESS_CONTACT_EMAIL`, `BUSINESS_CONTACT_WECHAT`), Sentry DSNs, and backup targets via environment variables or host read-only secret files.
- **Guardrail (Must Never Be Undone)**:
  - NEVER commit `.env`, real domains, personal emails/WeChat IDs, upstream provider URLs, or server IPs to this public repository.
  - NEVER squash away `QuantumNous/new-api` Git ancestry or remove AGPLv3 `LICENSE`/`NOTICE` attributions.
