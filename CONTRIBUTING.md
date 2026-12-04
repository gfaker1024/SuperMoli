# Contributing to SuperMoli

Thank you for contributing! SuperMoli is an open-source commercial/enterprise AI API gateway built on [QuantumNous/new-api](https://github.com/QuantumNous/new-api) under **GNU AGPLv3**.

## 1. Read the Single Source of Truth First (Humans & AI Agents)
- [AGENTS.md](./AGENTS.md) — Engineering conventions, Go/React rules, 3-database compatibility, billing invariants, and open-source hygiene.
- [REVIEW.md](./REVIEW.md) — Risk-tiered code review checklist and pre-PR verification workflow.
- [docs/dev/architecture.md](./docs/dev/architecture.md) — Module boundary map to keep upstream sync conflicts minimal.
- [docs/dev/upstream-sync.md](./docs/dev/upstream-sync.md) — How to sync fixes from `QuantumNous/new-api` and apply our Three-Tier License Gate.

## 2. Branch & Pull Request Workflow
1. Enable the local pre-commit guardrail once after cloning:
   ```bash
   git config core.hooksPath .githooks
   ```
2. For Tier 0 or medium/large features, write a 1-page spec in `docs/dev/specs/` first and check `docs/dev/adr/` for existing architectural guardrails.
3. Create a focused branch from `main` (e.g., `feat/my-change`, `fix/payment-guard`, `sync/upstream-patch`).
4. Keep changes modular (prefer independent files over heavy edits to upstream core files).
5. Run local verification before opening a PR:
   ```bash
   # Backend
   go test -count=1 ./pkg/observability/... ./middleware/...
   go test -count=1 ./controller -run "TestStripe|TestReturnPath|TestCreem|TestWaffo|TestEpay|TestManualComplete|TestValidateRedirect"

   # Frontend (when web/ changes)
   cd web && bun run lint && bun check -b && bun run test -- --run && bun run build
   ```
4. Never commit `.env`, API keys, Stripe secrets, personal emails/WeChat IDs, or production domains.
5. Open a PR using the PR template and ensure all GitHub Actions checks (`CI`, `Security & Secret Gates`, `Risk-Tier PR Gate`) pass.
