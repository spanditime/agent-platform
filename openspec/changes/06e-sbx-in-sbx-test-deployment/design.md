# Design

## Context

Docker Sandboxes do not nest. The supported deployment shape is a development sandbox (`sbx`) that forwards `SBX_DAEMON` (for example `tcp://host.docker.internal:2375`) to the host `sandboxd` daemon, so an in-sandbox worker/runner launches sibling microVMs at the host level. The existing fixture `tests/fixtures/isolation/sbx-interface.sh` verifies the raw interface and `tests/compose/` verifies the platform boundary with mock inference, but neither proves the full deployment shape with an agent executing the test.

## Harness shape

- Reuse the `tests/compose/` or disposable-script approach where possible, but run the test stack in/through a development sandbox with host-daemon forwarding instead of relying on Docker Compose on the host. The harness must print a clear skipped prerequisite when `sbx`/`sandboxd`/host forwarding is unavailable and must never claim a pass without running.
- Start PostgreSQL, control plane, Forgejo 17.x, Forgejo Actions runner, mock/local-compatible inference endpoint and an agent worker. Seed a tiny dedicated repository with the platform manifest, one approved bounded change, branch protection and a real CI workflow.
- The worker must register while pending, wait for activation, claim only after activation, launch a confined sibling microVM through the forwarded daemon, run the pinned agent runtime, publish the attempt branch, and drive publish -> CI -> human approval -> merge/reconcile on the small test repository.
- Also cover negative paths: stale token/fencing rejection, missing CI or failed CI refusal, blocked path/capability mismatch, cleanup after failure/cancel, and the queue's continuation or stop reason.

## Agent-driven validation

After `06d` confirms side-by-side sandbox creation, let an agent inside the sandbox run the documented deployment/test commands, inspect failures and retry bounded operator steps. The agent must record evidence and defects rather than editing accepted requirements or weakening policy checks. The agent's session/runtime remains confined according to the project sandbox profile.

## Cleanup and portability

- Use unique names/projects, loopback-only listeners and temporary state directories; remove containers, sandboxes and volumes on exit.
- Keep the small test repository and credentials synthetic/disposable; never commit live tokens or print secret values.
- Record host dependencies (Docker/Compose, Forgejo image, sbx version, Nix/Go, model provider compatibility) and all version pins in the evidence note.

## Open research

- Whether the full Forgejo/runner/control-plane stack should run inside the development sandbox or as sibling host sandboxes; choose the smallest shape that still exercises the real host-daemon forwarding path and document the boundary.
- How the pinned project-flake OpenCode runtime is exposed read-only inside the sibling attempt sandbox image; `06d` records the image interface and this iteration verifies the agent can use it.
- Whether a live provider or a local compatible model endpoint is required for the test; keep a deterministic mock path and document the live-provider opt-in separately.
