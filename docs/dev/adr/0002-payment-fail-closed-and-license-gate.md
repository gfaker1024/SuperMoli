# ADR-0002: Fail-Closed Payment Security & Three-Tier Reference License Gate

- **Status**: Accepted (2026-12-04)
- **Context**: Commercial deployment serves SMB and enterprise customers on Stripe while keeping the repository open-source and selectively adopting upstream features from reference projects.
- **Decision**:
  1. **Payment Fail-Closed**: Even payment channels disabled in our own v1.0 production (Creem, Waffo, Waffo Pancake, Epay) MUST be hardened in code against test-mode spoofing, missing amount/currency/product checks, manual completion unit mismatch, and unverified email overwrite — because open-source adopters may enable them.
  2. **Three-Tier License Gate (`docs/dev/upstream-registry.json`)**:
     - Green (explicit AGPLv3-compatible license, e.g., `QuantumNous/new-api`): direct `cherry-pick`/`merge`/reuse with attribution.
     - Yellow (removed/missing license, e.g., `deeprouter` after `b8d59b9a`): verify license restoration or obtain written grant before copying code; otherwise study design only.
     - Red (proprietary/incompatible): never copy code.
- **Guardrail (Must Never Be Undone)**:
  - NEVER bypass payment webhook signature, environment (`test` vs `live`/`prod`), exact amount, currency, or compliance checks during upstream merges.
  - NEVER copy code from a Yellow/Red reference project without updating `docs/dev/upstream-registry.json` with verified license evidence.
