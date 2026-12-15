# Changelog

## 2026-12-15 — direction captured; docs, ADRs, roadmap and iteration re-plan applied

Captured the code-factory operating model as a direction iteration (`skip_specs: true`) and applied the resulting document, decision and iteration changes. No product code implemented; the native knowledge model, Docker Sandboxes execution and question escalation remain follow-on iterations.

Work done:
- Updated `docs/product/vision.md`, `docs/product/scope.md`, `docs/product/governance.md`, and `docs/architecture/isolation-and-environments.md` to the code-factory model, Docker Sandboxes backend, native knowledge model + OpenSpec adapter, and two-tier question escalation.
- Added governance rule `GOV-016` (question escalation) to `docs/governance/policy.yaml`.
- Filed ADRs `0004` (Docker Sandboxes backend), `0005` (native knowledge model + OpenSpec adapter) and `0006` (two-tier question escalation); updated `docs/decisions/open-decisions.md` and `docs/decisions/README.md`.
- Set `project.yaml` `execution.profile: docker-sandbox` (`supportedProfiles: [docker-sandbox]`); updated the example in `docs/product/project-contract.md`.
- Re-scoped `08-planning-review-agents` (tier-one question answering, native-model context) and `09-review-comment-triggers` (tier-two escalation trigger).
- Archived `03-confined-agent-execution` as `openspec/changes/archive/2026-12-15-03-confined-agent-execution/` with a supersession changelog.
- Updated `docs/product/roadmap.yaml` M2: dropped the `03` changeRef and `REQ-ISO-001`…`REQ-ISO-005`, added the `10` changeRef, and renamed `confined-execution` to `docker-sandbox-execution`.

Validation run:
- `nix develop -c node scripts/validate-project.mjs` → "Project contract valid: 9 milestones, 11 roles, 25 planned skills".
- `nix develop -c openspec validate --changes` → 10 passed, 0 failed.
- `nix develop -c check-jsonschema --schemafile contracts/project/schema.json project.yaml` → ok.

Material limitations / follow-on:
- The full Docker Sandboxes per-attempt profile schema, the native knowledge model schema + OpenSpec adapter mapping, and the question-escalation grammar are not yet specified; each needs its own follow-on iteration before implementation.
- The `sbx` runtime interface is unverified; it must be evidenced before any implementation relies on it.
- `REQ-ISO-001`…`REQ-ISO-005` are removed from the M2 requirement list until the Docker Sandboxes execution follow-on re-declares them.
- Human Git review is still required before this direction is accepted.

## 2026-12-15 — follow-on scaffolding

Scaffolded `11-docker-sandbox-execution` (proposal, `execution-isolation` spec with `REQ-ISO-001`…`REQ-ISO-006`, design, tasks) and re-added `REQ-ISO-*` plus the `11` changeRef to `docs/product/roadmap.yaml` M2.

Scaffolded `12-native-knowledge-model` (proposal, `knowledge-model` and `knowledge-retrieval` specs with `REQ-KNW-001`…`REQ-KNW-005` and `REQ-RET-001`…`REQ-RET-004`, design, tasks) and added the `12` changeRef, `REQ-KNW-*`/`REQ-RET-*` requirements and the `native-knowledge-model`/`knowledge-retrieval` capabilities to `docs/product/roadmap.yaml` M3. Validation re-run: `validate-project.mjs` and `openspec validate --changes` pass.

## 2026-12-16 — Archived after human Git merge

- Direction and roadmap documentation merged into `main` (PR #3); task 5.2 review submission completed and captured here. No behavioral specs were declared (`skip_specs: true`). Archived as `openspec/changes/archive/2026-12-16-10-code-factory-operating-model/`.
