# Feature Specs (Spec-First Workflow)

For any **Tier 0** change or **medium/large Tier 1** feature (more than ~100 lines or touching DB/payments/auth), write a 1-page spec here **before** writing implementation code:

1. Copy `_template.md` to `YYYY-MM-DD-<short-slug>.md`.
2. Fill in Goal, Non-Goals, Risk Tier, Affected Modules, Acceptance Criteria, and Rollback Plan.
3. Get human owner sign-off on the spec.
4. Implement with AI, run tests & `REVIEW.md` pre-PR checks, and link the spec in the PR description.

Small typo fixes, isolated bugfixes, and single-commit upstream cherry-picks do not require a spec file.
