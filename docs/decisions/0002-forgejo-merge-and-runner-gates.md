# ADR 0002: Forgejo merge gate and independent runner boundary

Status: accepted M0 direction; exact production protection settings remain installation policy.

## Context

The control plane must not treat a worker's report as CI or human approval. Forgejo is authoritative for reviews and merge status. The platform needs a fail-closed integration gate, and Actions Runner may execute untrusted repository code.

## Decision

Observe Forgejo PR head, draft state, review and status evidence at the exact revision before considering integration. Require protected-branch settings that apply to the merge identity and enforce named checks and independent approvals. If an installation cannot verify those semantics, refuse integration until a restricted merge gate is designed and approved. Do not rely on the PR `mergeable` field alone.

Use an isolated, scoped Actions Runner for independent validation. Host executor labels are not acceptable for untrusted jobs. Keep `container.privileged` false and do not mount a Docker socket into agent or validation jobs. Runner configuration belongs to deployment infrastructure, not application business logic.

## Evidence and limits

The [M0 research record](../knowledge/external-integration-research.md) and [API fixture](../../tests/fixtures/forgejo/m0-api.sh) verify Forgejo 17.0.2 rejects draft PR merges, missing required status checks and missing approvals. The [M1 delivery fixture](../../tests/fixtures/forgejo/m1-runner.sh) observed a Runner 13.2.2 job, exact-head review, protected merge and control-plane reconciliation. It used a trusted host-label fixture workflow because the local Docker daemon was unavailable. Forgejo's [runner security guidance](https://forgejo.org/docs/v17.0/admin/actions/security/) says host execution has no isolation. Production runner isolation and stale-review behavior across a changed PR head remain installation acceptance work.
