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
   - Corporate purchase ledger and auditable referral reward settlement.
2. **Hardened Multi-Provider Payment Security**
   - Stripe CNY/USD wallet top-up with fixed quota quotes, read-only secret file mounts (`STRIPE_API_SECRET_FILE` / `STRIPE_WEBHOOK_SECRET_FILE`), canonical API verification, and payment audit/risk records.
   - Strict environment isolation (`test` vs `live`/`prod`), exact amount/currency/product verification, compliance fail-closed gates, and email overwrite protection across Stripe, Creem, Waffo, Waffo Pancake, and Epay.
3. **Dual-Theme Landing Page, Configurable Branding & Opt-In Observability**
   - Responsive light/dark commercial homepage with an interactive multi-step Product Tour (`cURL` / `Python` / `Node.js` examples), 7-locale i18n, and configurable business contacts (`BUSINESS_CONTACT_EMAIL`, `BUSINESS_CONTACT_WECHAT`) with zero hardcoded private info.
   - Standard `X-Request-Id` response correlation and opt-in scrubbed Sentry error reporting (`SENTRY_DSN` / `VITE_SENTRY_DSN`, disabled by default).

---

## Quick Start

Build and run via Docker using the included `Dockerfile` and `docker-compose.yml` (configure secrets and domain via environment variables — never commit `.env` files):

```bash
docker compose up -d
```

Optional commercial & observability environment variables:
- `ONBOARDING_INVITE_ONLY=true`
- `BUSINESS_CONTACT_EMAIL=sales@example.com`
- `BUSINESS_CONTACT_WECHAT=`
- `STRIPE_API_SECRET_FILE=/run/secrets/stripe_api_key`
- `STRIPE_WEBHOOK_SECRET_FILE=/run/secrets/stripe_webhook_secret`
- `SENTRY_DSN=` (optional; leave empty to disable)

## License

Licensed under **GNU Affero General Public License v3.0 (AGPLv3)**. See [LICENSE](./LICENSE) and [NOTICE](./NOTICE).
