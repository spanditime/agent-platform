# Tasks

## 1. Backend research and decision

- [ ] 1.1 Verify the candidate confinement backends under the pinned Nix shell and the intended systemd service: namespace creation, read-only `/nix/store`, `nix develop` behavior, loopback networking and process-group cleanup. Record versions, commands and observed limits in `docs/knowledge/` and write an ADR selecting the first profile.
- [ ] 1.2 Add a fail-closed isolation capability to the worker that refuses the attempt when the selected backend or policy is unavailable. Unit-test missing backend, invalid policy and unsupported profile.

## 2. Filesystem and runtime confinement

- [ ] 2.1 Implement the selected profile with writable workspace, agent home and private temp only; read-only Nix store and required runtime paths; inaccessible operator home, control-plane state, runtime secrets and other workspaces. Add tests for direct escape, symlink escape and cross-workspace access.
- [ ] 2.2 Ensure the confined launch resolves the same pinned OpenCode executable and version as the capability probe. Add a test that modifying the flake lock or Nix store is denied.
- [ ] 2.3 Record the isolation profile, backend version, policy revision and negative-check results in the attempt result. Redact paths that identify secrets and verify no secret value appears in results or logs.

## 3. Network and process confinement

- [ ] 3.1 Implement default-deny egress with allowlisted loopback inference and Git broker endpoints plus approved provider endpoints. Add tests for approved inference, unapproved host access and direct provider access.
- [ ] 3.2 Extend cancellation and timeout handling to terminate the whole confined process tree with bounded escalation and cleanup verification. Add tests for a child process that ignores graceful termination.

## 4. Verification and handoff

- [ ] 4.1 Add negative fixtures for path escape, symlink escape, cross-workspace read, outside write, unapproved network and leftover process. Run them in the disposable environment and record actual results.
- [ ] 4.2 Run `task validate:fast`, `task validate:postgres` and the relevant isolation fixture; update `changelog.md` with actual results, skipped checks and the production-isolation limitation.

## Workflow follow-up

- Obtain human Git review of the ADR, backend choice and policy allowlist before enabling a non-fixture worker.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
