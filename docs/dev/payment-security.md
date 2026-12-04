# Payment Security Contract & Hardening Checklist

This document records the non-negotiable financial safety invariants enforced across all payment channels in SuperMoli. **Never relax these checks during upstream merges or feature iterations.**

## 1. Mandatory Invariants Across All Payment Providers

1. **Compliance Gate (Fail-Closed)**: Every payment creation endpoint and webhook/callback handler MUST check `operation_setting.IsPaymentComplianceConfirmed()` (except Stripe webhooks for already-issued pending orders, which still require valid cryptographic signature and receipt binding).
2. **Environment Isolation (`test` vs `live`/`prod`)**:
   - Stripe binds `PaymentEnvironment` (`test`/`live`) and verifies `checkout.Livemode` against key prefix (`sk_live_`/`rk_live_`).
   - Waffo Pancake defaults to `prod` (`WAFFO_PANCAKE_TEST_MODE=false`) and hard-rejects `/webhook/test` and test-mode payloads on production deployments.
   - Creem binds `PaymentEnvironment` (`test`/`live`) to `setting.CreemTestMode` and NEVER bypasses HMAC signature verification when `CreemWebhookSecret` is empty.
3. **Exact Amount, Currency, and Product Verification**:
   - Every webhook MUST verify exact paid amount (`> 0`), currency, and product/plan ID against the persisted local `TopUp` or `SubscriptionOrder`.
   - Manual admin completion (`model.ManualCompleteTopUp`) MUST respect provider units: `PaymentProviderCreem` stores raw quota units (`topUp.Amount`), NOT currency units (never multiply Creem `Amount` by `QuotaPerUnit`). Stripe manual completion requires canonical Stripe receipts.
4. **Identity & Email Isolation**:
   - External payment checkout forms (e.g., Creem `customer.email`) MUST NEVER overwrite `users.email`.
5. **Transaction & Concurrency Safety**:
   - Inside DB transactions (`tx`), always use `getDBTimestamp(tx)` and `lockForUpdate(tx)` — never call global `DB` queries inside a transaction.
   - Keep consistent lock order: `users` -> `user_subscriptions` / `top_ups`.
   - Use `SavePoint` + `RollbackTo` before querying duplicate unique keys inside PostgreSQL transactions (prevents `SQLSTATE 25P02`).
   - Use `model.UpdateOptionsBulk` for multi-key compliance/security option updates.
6. **Secret & Log Protection**:
   - Production Stripe credentials MUST be mounted via read-only secret files (`STRIPE_API_SECRET_FILE`, `STRIPE_WEBHOOK_SECRET_FILE`).
   - Never accept payment private keys via HTTP GET query strings.
   - Redeem codes, webhook secrets, and API keys MUST be redacted from application logs and Sentry events.

## 2. Production v1.0 Recommended Payment Posture

- **Enabled in production v1.0**: Stripe Wallet (CNY/USD) + Redemption Codes.
- **Disabled in production v1.0 (hardened in code against accidental enablement)**: Creem, Waffo, Waffo Pancake, Epay, Paid Subscriptions, Corporate Transfers.
- **Regression Test Suite**: Run before every payment PR:
  ```bash
  go test -count=1 ./controller -run "TestStripe|TestReturnPath|TestCreem|TestWaffo|TestEpay|TestManualComplete|TestValidateRedirect"
  go test -count=1 ./router -run "TestEnterprise|TestOnboarding|TestReferral|TestCorporate"
  ```
