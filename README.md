# SuperMoli

**Open-source commercial and enterprise-ready AI API gateway**, built as an AGPLv3 derivative of [QuantumNous/new-api](https://github.com/QuantumNous/new-api).

> [!IMPORTANT]
> **Upstream Attribution (AGPLv3 Section 7):**
> This project is a modified version of [QuantumNous/new-api](https://github.com/QuantumNous/new-api), licensed under the **GNU Affero General Public License v3.0 (AGPLv3)**.
> Frontend design and development by New API contributors. See [LICENSE](./LICENSE), [NOTICE](./NOTICE), and [THIRD-PARTY-LICENSES.md](./THIRD-PARTY-LICENSES.md) for full license and attribution terms.

---

## Key Additions Over Upstream `new-api`

1. **Controlled Commercial Onboarding & Enterprise Admission**
   - Invite-only registration with email-bound activation tokens (`/activate`) and configurable referral channels.
   - Enterprise trial isolation (scoped model/endpoint enforcement) with automatic formal conversion upon first verified payment.
   - Corporate purchase workflow and auditable referral reward settlement.
2. **Hardened Multi-Provider Payment Security**
   - Stripe CNY/USD wallet top-up with fixed quota quotes, read-only secret file mounts (`STRIPE_API_SECRET_FILE` / `STRIPE_WEBHOOK_SECRET_FILE`), canonical API verification, and payment audit/risk ledgers.
   - Strict environment isolation (`test` vs `live`/`prod`), exact amount/currency/product verification, compliance fail-closed gates, and email overwrite protection across Stripe, Creem, Waffo, Waffo Pancake, and Epay.
3. **Production Operations & Observability Out of the Box**
   - Parameterized, zero-secret production templates in [`deploy/`](./deploy/) (hardened read-only Docker Compose, Cloudflare + Nginx SSE streaming template, safe auto-rollback deploy script, daily AES-256 encrypted AWS S3 backup, and multi-channel health alerting).
   - Opt-in scrubbed Sentry reporting (`SENTRY_DSN` / `VITE_SENTRY_DSN`) with automatic API key/secret/email redaction and `X-Request-Id` end-to-end log tracing (`./deploy/scripts/trace-request.sh`).
4. **Cross-AI Engineering Flywheel & Upstream Sync Governance**
   - Tool-agnostic AI instructions (`AGENTS.md`, `REVIEW.md`, plus thin pointers for Claude Code, Cursor, and GitHub Copilot).
   - Automated GitHub Actions hard gates (`ci.yml`, `security.yml` with `gitleaks` & `govulncheck`, `risk-labeler.yml` + `CODEOWNERS` for Tier 0 payment/auth/schema paths).
   - Preserved `QuantumNous/new-api` Git ancestry and documented sync SOP ([`docs/dev/upstream-sync.md`](./docs/dev/upstream-sync.md)) for selective cherry-picks and baseline upgrades.

---

## Quick Start (Production Deployment)

1. Copy [`deploy/.env.example`](./deploy/.env.example) to `/etc/supermoli/.env` (`chmod 0600`) and populate strong secrets (`openssl rand -hex 32`).
2. Configure your branding and business contact via environment variables (`PUBLIC_DOMAIN`, `BUSINESS_CONTACT_EMAIL`, `BUSINESS_CONTACT_WECHAT`) — never hardcode them in source code.
3. Start the hardened stack:
   ```bash
   docker compose --env-file /etc/supermoli/.env -f deploy/compose.prod.yaml up -d
   ```
4. Read [`docs/dev/operations-guide.md`](./docs/dev/operations-guide.md) for Cloudflare proxy setup, AWS S3 encrypted backups, Sentry opt-in, and alerting.

---

## Documentation Index

- [`AGENTS.md`](./AGENTS.md) — Engineering conventions & cross-AI rules
- [`REVIEW.md`](./REVIEW.md) — Risk-tiered code review flywheel & bug-to-guardrail log
- [`CONTRIBUTING.md`](./CONTRIBUTING.md) — Collaboration, pre-commit hook & PR workflow
- [`docs/dev/architecture.md`](./docs/dev/architecture.md) — Custom modules & upstream touchpoints
- [`docs/dev/adr/`](./docs/dev/adr/) — Architecture Decision Records (guardrail memory)
- [`docs/dev/specs/`](./docs/dev/specs/) — 1-page Spec-First feature design templates
- [`docs/dev/upstream-sync.md`](./docs/dev/upstream-sync.md) — Selective sync & license gate SOP
- [`docs/dev/payment-security.md`](./docs/dev/payment-security.md) — Payment security invariants
- [`docs/dev/operations-guide.md`](./docs/dev/operations-guide.md) — Deployment, smoke checks, S3 restore drills & tracing

## License

Licensed under **GNU Affero General Public License v3.0 (AGPLv3)**. See [LICENSE](./LICENSE) and [NOTICE](./NOTICE).
