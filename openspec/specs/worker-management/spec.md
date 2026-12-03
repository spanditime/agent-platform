# worker-management Specification

## Purpose

Worker management gives each agent worker a fenced, auditable attempt identity and resolves the agent runtime from the managed project's pinned environment rather than the platform.

## Requirements

### Requirement: REQ-WRK-001 Fenced worker execution
The control plane SHALL issue a unique attempt and fencing token for each claim and SHALL reject completion from a stale token.

#### Scenario: Lease expires before completion
- **WHEN** a worker reports completion after its token has been superseded
- **THEN** the result is rejected and the job enters reconciliation before any retry

### Requirement: REQ-WRK-002 Project-supplied agent runtime
The agent worker SHALL advertise its ability to enter a pinned project flake devShell and SHALL resolve the agent executable from that environment. The managed repository flake SHALL supply OpenCode for OpenCode jobs. The platform SHALL NOT package or install OpenCode for the project.

#### Scenario: Missing agent executable
- **WHEN** a project devShell lacks a compatible OpenCode executable
- **THEN** the worker reports an explicit runtime capability failure without invoking an unpinned host executable
