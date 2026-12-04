# Architecture Decision Records (ADRs)

ADRs capture **why** key architectural and security boundaries exist so that neither future human contributors nor new AI sessions accidentally undo hard-won guardrails.

- **Rule for AI agents**: Before changing any core boundary (repository layout, payment gates, licensing, authentication, upstream sync strategy), read the relevant ADR below.
- **When to add a new ADR**: Any decision that is hard to reverse or defines a security/compliance invariant gets a 1-page file `NNNN-short-title.md` here.

## Index
- [0001-dual-repo-and-clean-fork.md](./0001-dual-repo-and-clean-fork.md) — Dual-repo public/private boundary & clean AGPLv3 fork lineage
- [0002-payment-fail-closed-and-license-gate.md](./0002-payment-fail-closed-and-license-gate.md) — Fail-closed payment hardening & Three-Tier Reference License Gate
