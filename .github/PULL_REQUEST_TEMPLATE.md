## Summary
<!-- Briefly describe what changed and why. -->

## Risk Tier (see `REVIEW.md`)
- [ ] **Tier 0** (Payment / Billing / Auth / Schema / CI / Licensing) — requires owner approval + rollback note
- [ ] **Tier 1** (Core Relay / Business Features / Deploy Templates)
- [ ] **Tier 2** (Docs / i18n / Non-behavioral Styles)

## AI Assistance Disclosure
- [ ] Human-authored
- [ ] AI-assisted / AI-generated (checked against `AGENTS.md` and `REVIEW.md`)

## Verification Performed
<!-- Paste exact commands run and observed pass/fail results. -->
- [ ] Go build & tests:
- [ ] Frontend typecheck / lint / tests / build (if `web/` changed):
- [ ] 3-DB compatibility verified (SQLite / MySQL / PostgreSQL, if DB touched):
- [ ] Zero secrets, personal info, or real domains added:

## Financial / Security Impact & Rollback Plan (Required for Tier 0 / Tier 1)
- **Impact**:
- **Rollback**: (e.g., `./deploy/scripts/deploy.sh --image <previous-tag>`)
