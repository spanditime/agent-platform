# Proposal

## Why

The current `disposable-fixture` worker launches OpenCode from the project flake with a separate `HOME`, but it does not prove that the agent process is confined to its attempt workspace. The agent runs as the operator's user with ordinary filesystem and network access. Dogfooding means running a coding model on this repository, so "the adapter sets `HOME`" is not an acceptable isolation boundary.

## What Changes

- Add a confined execution profile for OpenCode that gives each attempt an explicit writable allowlist: its workspace, its private agent home and a temporary directory. Everything else on the host, including other workspaces, operator home and the control-plane state directory, SHALL be inaccessible.
- Mount the Nix store and required runtime paths read-only. Do not expose the control-plane database, runtime secret files, Git credentials or another attempt's workspace.
- Restrict network access to the control-plane inference and Git broker endpoints plus explicitly approved provider endpoints. Deny arbitrary egress by default.
- Keep the process tree bounded: cancellation terminates the whole tree, escalation is bounded, and leftover processes are cleaned up before the attempt is reported.
- Fail closed when the confinement backend or policy is unavailable. Do not silently fall back to the unconfined profile.
- Record the backend, policy revision and observed confinement checks in the attempt result and verification evidence.
- Add negative tests for path escape, symlink escape, reading another workspace, writing outside the workspace, connecting to an unapproved destination and leaving child processes behind.

This proposal is planning only. The existing `disposable-fixture` profile is implemented and remains unconfined beyond its separate home and workspace. Confined execution is newly proposed.

## Capabilities

### New Capabilities

- `execution-isolation`: per-attempt filesystem, process and network confinement for the agent runtime, with fail-closed policy and verification.

### Modified Capabilities

None. Claim, lease and integration behavior remain unchanged.

## Impact

Affected areas are the worker execution profile, the OpenCode adapter launch path, Nix packaging, fixtures and the isolation documentation. It requires an ADR and human review because it changes the security boundary around untrusted project commands. Source targets: `docs/architecture/isolation-and-environments.md`, `docs/architecture/execution-and-integration.md`, `docs/product/roadmap.yaml` M2, and `docs/governance/policy.yaml` GOV-013.
