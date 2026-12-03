# integration-gates Specification

## Purpose

Integration gates keep the control plane authoritative for delivery: a code task is delivered only after independent CI, human authorization for the reviewed revision and an observed merge. Worker claims cannot substitute for CI or approval evidence.

## Requirements

### Requirement: REQ-INT-001 Independent integration gate
The control plane SHALL mark a code task delivered only after it observes the required PR merged with independent validation and human authorization for the reviewed revision.

#### Scenario: Worker reports success
- **WHEN** a worker claims tests passed or approval was granted
- **THEN** the control plane does not treat the claim as CI or approval evidence

### Requirement: REQ-INT-002 Idempotent event handling
The control plane SHALL deduplicate external events by source and event ID and SHALL reconcile ambiguous external actions.

#### Scenario: Duplicate merge webhook
- **WHEN** the same authenticated merge event is received twice
- **THEN** it produces one effective state transition
