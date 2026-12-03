# ADR 0001: Project-supplied agent runtime

Status: accepted direction; interface details pending M0 verification.

## Context

Managed projects may need different pinned agent versions and dependencies. A platform-installed OpenCode executable would couple worker hosts to project toolchains and make execution less reproducible.

## Decision

Each managed repository flake supplies the agent executable in its pinned devShell. The worker advertises support for entering that environment, resolves and verifies the executable there, then invokes its supported headless interface. The platform flake provides tools for developing the platform itself and does not provide the managed project's agent.

## Consequences

The worker must report a clear capability failure if the repository flake is missing, unpinned, or lacks a compatible executable. Flake evaluation and execution remain subject to the approved isolation policy. M0 will verify the exact interface using a disposable fixture repository and record the executable version and invocation evidence.
