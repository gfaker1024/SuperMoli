# Upstream Synchronization SOP

This guide explains how to safely sync bug fixes, security patches, and new upstream capabilities from `QuantumNous/new-api` (and evaluate additional open-source reference projects) without breaking SuperMoli features or violating open-source licenses.

---

## 1. Three-Tier Reference License Gate

Before copying or merging ANY code from a reference repository, check `docs/dev/upstream-registry.json`:

1. **Green (`ALLOW_DIRECT_REUSE`)** — Explicit AGPLv3-compatible license (`AGPLv3`, `GPLv3`, `MIT`, `Apache-2.0`, `BSD`).
   - Action: Direct `git cherry-pick -x`, `git merge`, or module reuse is permitted. Preserve copyright headers and update `THIRD-PARTY-LICENSES.md` / `NOTICE` if adding a new third-party source.
2. **Yellow (`VERIFY_LICENSE_FIRST`)** — Missing or previously removed `LICENSE` / `NOTICE` (for example, `deeprouter` removed `LICENSE` and `NOTICE` in commit `b8d59b9a`).
   - Action: Do NOT copy code directly into this public repository until the upstream project restores an explicit compatible license or grants written permission. Until then, only study architectural concepts and clean-room implement.
3. **Red (`FORBIDDEN`)** — Proprietary or license-incompatible. Never copy code.

---

## 2. Selective Security Fix / Feature Sync (`git cherry-pick`)

Use this when you only want specific upstream fixes (e.g., a new AI provider or relay bugfix):

```bash
# 1. Fetch latest upstream tags and main branch
git fetch upstream --tags

# 2. Inspect recent upstream commits since our current base
git log --oneline v1.0.0-rc.47..upstream/main | head -n 40

# 3. Create an isolated sync branch (never sync directly on main)
git checkout -b sync/cherry-pick-<short-desc> main

# 4. Cherry-pick with -x to record original upstream commit SHA
git cherry-pick -x <upstream-commit-sha>

# 5. Run local verification + AI pre-PR review (REVIEW.md)
go build ./common/... ./controller/... ./model/... ./relay/... ./router/... ./service/...
go test -count=1 ./controller/... ./middleware/... ./pkg/observability/...
# If web/ changed: cd web && bun run lint && bun check -b && bun test && bun run build
```

Open a PR into `main` so GitHub Actions (`ci.yml`, `security.yml`, `risk-labeler.yml`) validate every check.

---

## 3. Planned Baseline Upgrade (`v1.0.0-rc.47` -> `v1.0.0-rc.52+`)

Execute this **after** v1.0 is stable on AWS:

1. Create branch `sync/upgrade-v1.0.0-rc.52` from `main`.
2. Review upstream release notes & breaking DB/API changes between `v1.0.0-rc.47` and target tag.
3. Merge the target tag:
   ```bash
   git fetch upstream --tags
   git merge --no-ff v1.0.0-rc.52
   ```
4. Resolve conflicts carefully using `docs/dev/architecture.md` (keep all SuperMoli P0/P1 payment hardening intact — NEVER drop signature, environment, amount, currency, or compliance gates during conflict resolution!).
   - If Git reports `modify/delete` conflicts on unused upstream-only release workflows that SuperMoli intentionally removed, keep them deleted in one command:
     ```bash
     git rm -f .github/workflows/docker-build.yml .github/workflows/docker-image-branch.yml .github/workflows/electron-build.yml .github/workflows/release.yml .github/workflows/sync-release-to-gitcode.yml
     ```
5. Update `base_tag` and `base_commit` in `docs/dev/upstream-registry.json`.
6. Run full Go + Frontend + 3-Database migration regression tests (SQLite, MySQL, PostgreSQL) on both fresh and upgraded databases before merging to `main`.
