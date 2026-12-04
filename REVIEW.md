# REVIEW.md — Risk-Tiered AI Code Review Flywheel

Inspired by Anthropic's engineering approach (*"How the Claude Code team does code review"*):
instead of asking *"Did a human read every line?"*, we ask:
> **"What could go wrong with this change, and which check — automated or human — is the right one to catch it?"**

Every AI agent and contributor MUST follow this layered review protocol before opening or merging a PR.

---

## 1. Risk Tiers

| Tier | Paths Covered | Required Automated Gates | Required Human Approval |
|---|---|---|---|
| **Tier 0 (Critical: Money, Auth, Schema, CI)** | `controller/*topup*`, `controller/*stripe*`, `controller/*subscription*`, `controller/payment*`, `model/topup.go`, `model/subscription.go`, `model/stripe*`, `model/referral*`, `model/enterprise*`, `model/corporate*`, `model/option.go`, `middleware/auth*`, `service/*quota*`, `service/*billing*`, `common/quota_math.go`, `common/url_validator.go`, `.github/workflows/*`, `LICENSE`, `NOTICE`, `AGENTS.md`, `REVIEW.md` | Full Go tests + Frontend tests + `gitleaks` + `govulncheck` + SQLite/MySQL/PG verification (for DB changes) | **Mandatory repository owner approval (`CODEOWNERS`)** + plain-language financial impact & rollback note |
| **Tier 1 (Core Logic & Deploy)** | `relay/`, `router/`, `controller/`, `model/`, `service/`, `middleware/`, `pkg/`, `web/src/features/`, `deploy/` | Build + affected unit tests + lint/typecheck + `gitleaks` | Owner review of AI pre-review summary & test evidence |
| **Tier 2 (Low Risk)** | `docs/`, `README*.md`, `web/src/i18n/locales/`, comments, non-behavioral styles | CI lint/build + `gitleaks` | Fast-track approval |

---

## 2. Mandatory Local Multi-Lens Pre-PR Review (Layer 2)

Before presenting a change as ready for PR, the AI agent MUST run a focused self-review across these **4 lenses** (using subagents or sequential checklists for Tier 0/1 changes):

### Lens A: Payment, Billing & Security
- [ ] All payment webhooks verify cryptographic signature, deployment environment (`test` vs `live`/`prod`), exact paid amount, currency, and product/plan ID against the persisted local order.
- [ ] No unverified external webhook payload modifies account identity fields (such as `users.email` or role).
- [ ] All quota math uses `common/quota_math.go` (`WalletQuotaFromDecimalStrict`, `QuotaFromFloat`, etc.) — no bare casts, no negative/overflow credits.
- [ ] Disabled or unconfirmed payment compliance fails **closed** across both wallet and subscription paths.
- [ ] Auth flows follow OWASP ASVS (server-side enforcement, no fail-open UI gates, constant-time checks, no secret logging).

### Lens B: Concurrency & 3-Database Compatibility
- [ ] Every DB change works across **SQLite, MySQL >= 5.7.8, and PostgreSQL >= 9.6** (use `lockForUpdate(tx)`, `SavePoint`/`RollbackTo` before recovering from unique constraint errors on Postgres, dialect quoting helpers).
- [ ] Inside a DB transaction (`tx`), never call global `DB` (e.g., use `getDBTimestamp(tx)`, not `GetDBTimestamp()`) to avoid single-connection / pool self-deadlocks.
- [ ] Lock acquisition order across concurrent financial flows is consistent (`users` before `user_subscriptions` / `top_ups`).
- [ ] Shared settings mutated by `SyncOptions` are read via `RLock` snapshots (no Go data race).

### Lens C: Secret, PII & Open-Source Hygiene
- [ ] Zero real API keys, Stripe secrets, passwords, personal emails/WeChat IDs, production domains, or private server IPs in diff or tests.
- [ ] All new logs and Sentry events scrub secrets, bearer tokens, redeem codes, and emails.
- [ ] Any reused third-party code passes the Three-Tier License Gate in `docs/dev/upstream-registry.json`.

### Lens D: Upstream Sync Friendliness
- [ ] New SuperMoli logic is placed in independent files wherever possible.
- [ ] Edits to upstream `new-api` core files are minimal hooks and recorded in `docs/dev/architecture.md`.
- [ ] Go business code uses `common.Marshal` / `common.Unmarshal` (never raw `encoding/json`), formatted with `gofmt`.

---

## 3. Standard Review Output Format (for PR Descriptions & Comments)

Every AI review report MUST filter false positives and output findings strictly ranked by severity:
- **P0 (Blocker — Financial Loss / Auth Bypass / Secret Leak)**: Must fix before merge.
- **P1 (High — Deadlock / Data Corruption / Broken Checkout / Cross-DB Failure)**: Must fix before release.
- **P2 (Medium — Edge Case / UX / Maintainability)**: Fix now or file a tracked follow-up issue.

Always include:
1. Exact commands run and observed pass/fail results.
2. What was **not** tested (e.g., live MySQL/PostgreSQL container if unavailable locally).
3. One-sentence rollback instruction for production releases.

---

## 4. Bug-to-Guardrail Compounding Log

Whenever a P0/P1 defect is fixed in review or production, add a regression test **and** append a 1-line rule below so every future AI session checks for it automatically:

- **2026-12-04 (P0-1)**: `ManualCompleteTopUp` MUST respect provider quota units (`PaymentProviderCreem` stores raw quota units, never multiply by `QuotaPerUnit`).
- **2026-12-04 (P0-2/P0-4)**: Every payment webhook (`Stripe`, `Creem`, `Waffo Pancake`, `Epay`) MUST validate deployment environment (`test` vs `live`/`prod`), exact paid amount, currency, and product/plan ID; external checkout forms MUST NEVER overwrite `users.email`.
- **2026-12-04 (P1-6/P1-16)**: Check DB write errors in `UpdateOption`, batch multi-key compliance updates via `UpdateOptionsBulk`, and always use `SavePoint`/`RollbackTo` before querying unique-key conflicts inside PostgreSQL transactions.

