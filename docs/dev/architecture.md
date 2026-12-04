# SuperMoli Architecture & Upstream Boundary Map

SuperMoli is a commercial and enterprise-ready distribution built on top of `QuantumNous/new-api` (AGPLv3). To make upstream syncing predictable and low-conflict, custom code is organized into **independent modules** with minimal hook points into upstream core files.

## 1. Independent SuperMoli Modules (Low Upstream Conflict)

| Domain | Backend Files | Frontend Files |
|---|---|---|
| **Invite-Only Onboarding & Activation** | `common/onboarding.go`, `common/account_email.go`, `controller/onboarding_invite.go`, `controller/onboarding_signup.go`, `model/onboarding_invite.go`, `model/onboarding_signup.go`, `router/onboarding_router.go`, `service/onboarding_email.go` | `web/src/features/auth/onboarding/`, `web/src/features/onboarding-invites/`, `web/src/features/auth/components/account-email-unavailable.tsx`, `web/src/routes/(auth)/activate.tsx`, `web/src/routes/_authenticated/invitations/` |
| **Enterprise Trials & Formal Admission** | `controller/enterprise_trial.go`, `middleware/enterprise_trial.go`, `model/enterprise_trial.go`, `model/enterprise_formal.go` | `web/src/features/enterprise-trials/` |
| **Corporate Purchase / Finance Ledger** | `controller/corporate_purchase.go`, `model/corporate_purchase.go` | `web/src/features/corporate-purchases/` |
| **Referral Channels & Rewards** | `controller/referral.go`, `model/referral.go`, `model/referral_settlement.go` | `web/src/features/referrals/`, `web/src/routes/_authenticated/referrals/` |
| **Stripe CNY Wallet, Secret Files & Audit** | `controller/stripe_maintenance.go`, `controller/stripe_receipt.go`, `controller/stripe_risk.go`, `controller/stripe_subscription.go`, `controller/stripe_topup_quote.go`, `model/stripe_audit.go`, `model/stripe_payment.go`, `model/stripe_subscription.go`, `setting/payment_stripe.go` | `web/src/features/wallet/` (CNY quotes & confirmation) |
| **Configurable Landing & Brand Styling** | Exposed via `/api/status` (`BUSINESS_CONTACT_EMAIL`, `BUSINESS_CONTACT_WECHAT`) | `web/src/features/home/components/`, `web/src/styles/supermoli-*.css`, `web/public/supermoli-mark.svg` |
| **Observability & Production Ops** | `pkg/observability/sentry.go` | `web/src/lib/sentry.ts` |
| **Deployment Templates & Automation** | `deploy/compose.prod.yaml`, `deploy/nginx.prod.conf.example`, `deploy/.env.example`, `deploy/scripts/*` | — |

## 2. Minimal Hooks in Upstream Core Files (Watchlist During Sync)

When merging or cherry-picking from `upstream` (`QuantumNous/new-api`), inspect conflicts carefully in these shared touchpoints:
- `main.go`: `InitStripeSecretFiles()` and `observability.InitFromEnv()` startup hooks.
- `middleware/request-id.go` & `middleware/recover.go`: standard `X-Request-Id` header + scrubbed Sentry panic capture.
- `controller/misc.go`: `/api/status` flags (`onboarding_*`, `referral_registration_enabled`, `business_contact_*`).
- `controller/payment_webhook_availability.go`, `controller/topup*.go`, `controller/subscription_payment_*.go`: fail-closed webhook gates, environment/amount/currency verification.
- `model/topup.go`, `model/subscription.go`, `model/option.go`: payment integrity, PostgreSQL savepoint idempotency, atomic option persistence.
- `router/api-router.go` & `router/relay-router.go`: onboarding/enterprise/referral route registration and trial enforcement middleware.
- `web/src/main.tsx` & `web/src/lib/handle-server-error.ts`: opt-in Sentry bootstrap and 5xx `Request ID` display.

## 3. Dual-Repository Separation

- **Public Open-Source Repo (`Project_supermoli_rc`)**: Product code, tests, cross-AI rules, CI workflows, and fully parameterized `deploy/` templates. Zero secrets, domains, or personal contacts.
- **Private Ops Repo (`supermoli-ops-private`)**: Production domain/Nginx overrides, AWS Lightsail/Cloudflare inventory, backup runbooks, and incident logs (never plaintext secrets).
