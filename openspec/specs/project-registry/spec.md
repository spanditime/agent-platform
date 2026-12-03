# project-registry Specification

## Purpose

Project registration and explicitly marked bootstrap task submission let an authorized administrator start work through the control-plane API without n8n, while the control plane retains authority over eligibility, leases, approvals and integration.

## Requirements

### Requirement: REQ-PRJ-001 Core operation without n8n
The control plane SHALL support project registration, task submission, worker execution and approval management through its authenticated API when n8n is unavailable. It SHALL retain authority over task eligibility, scheduling, leases, speculation and integration gates.

#### Scenario: API-only delivery
- **WHEN** n8n is not running and authorized clients use the control-plane API
- **THEN** a task can proceed through execution and approval without an n8n request

### Requirement: REQ-PRJ-002 Authorized bootstrap task
The control plane SHALL accept a manually submitted task only in explicitly marked bootstrap mode from an authorized caller and SHALL retain its revision and baseline.

#### Scenario: Unauthorized task submission
- **WHEN** a caller lacks administrator authorization
- **THEN** the control plane rejects task submission without creating a job
