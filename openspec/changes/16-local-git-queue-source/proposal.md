# Proposal

## Why

The change-delivery queue can currently read project knowledge only through the
Forgejo contents API. `docs/knowledge/test-coverage.md` records local bare-Git
and other-forge scan adapters as an explicit follow-up, and local/self-hosted
workflows (including local dogfooding and CI fixtures) need stable-branch
discovery without provisioning Forgejo first. `06a-change-delivery-queue` is
implemented and archived; this change adds one bounded read-only source behind
explicit project selection instead of changing the existing Forgejo source.

This is a newly proposed product capability within M2 queue operability. It
does not change accepted queue readiness, blocker, approval or merge behavior.
Exact-revision reads are required so Git remains authoritative and projections
stay rebuildable.

## What Changes

- Add an explicit project `queueSource` field (`forgejo` default, or
  `local-git`) to project registration, persistence, lookup and API output,
  validated consistently at registration.
- Add a read-only local/bare-Git queue source implementing exact-revision
  stable-branch resolution, directory listing and file reading for a local
  repository (`file://` URL or absolute local path), failing closed on invalid
  refs, paths and traversal attempts.
- Select the queue source per project for scans, post-merge rescans and exact
  revision profile resolution; keep the test-injected source path intact.
- Keep publication, pull requests, independent CI, review and merge gates
  unchanged: `local-git` is read-only discovery only and Forgejo remains
  required where those gates run.
- Update the project API contract, documented project field and operator/
  verification evidence.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `change-delivery-queue`: add `REQ-QUE-009` for explicit source selection and
  read-only exact-revision discovery from a local/bare Git repository. Existing
  requirements and behavior remain authoritative.

## Impact

Affected areas are project registration/API/DB schema, the change-delivery
queue source selection, manual profile resolution, adapter tests and docs. A
new migration adds `projects.queue_source` with a `forgejo` default so existing
projects are unchanged. No local publication, merge or approval authority is
added. Human approval is required for this proposal and its plan marker before
execution, and for later review/merge of its delivered head. Source targets:
`docs/knowledge/test-coverage.md`, `openspec/changes/archive/2026-12-18-06a-change-delivery-queue/`,
`docs/architecture/scheduling-and-workers.md`,
`docs/architecture/execution-and-integration.md`, `docs/product/roadmap.yaml`
M2 and GOV-002/GOV-004/GOV-005/GOV-012.
