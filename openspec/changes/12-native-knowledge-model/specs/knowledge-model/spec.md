# Spec Delta

## Purpose

Provide a platform-native, configurable knowledge model that the platform indexes from stable Git revisions, with OpenSpec as one provider/adapter, while the repository remains authoritative and is never silently edited.

## ADDED Requirements

### Requirement: REQ-KNW-001 Native knowledge schema
The platform SHALL define a configurable schema for specs, tasks, roadmap, roles, lessons, findings and logs. Each record SHALL carry a stable ID and provenance identifying its source file and the revision it was indexed from. [Source: `docs/product/scope.md`; `docs/product/project-contract.md`; newly proposed.]

#### Scenario: Stable ID and provenance
- **WHEN** a knowledge record is indexed
- **THEN** it has a stable ID and records its source path and revision

#### Scenario: Unknown record type
- **WHEN** a file introduces an entity type outside the schema
- **THEN** the platform reports it rather than silently inferring a type

### Requirement: REQ-KNW-002 OpenSpec provider adapter
The platform SHALL treat OpenSpec as one provider/adapter that maps `openspec/specs/` and `openspec/changes/` into the native model. The provider SHALL be selectable through `specificationProvider`, and a provider failure SHALL NOT corrupt native records. [Source: `docs/decisions/0005-native-knowledge-model-openspec-adapter.md`; newly proposed.]

#### Scenario: OpenSpec mapping
- **WHEN** an OpenSpec spec or change is indexed
- **THEN** it is represented as native records with the same requirement and scenario content

#### Scenario: Provider failure
- **WHEN** the OpenSpec adapter fails to parse a change
- **THEN** the platform records the failure and leaves existing native records intact

### Requirement: REQ-KNW-003 Rebuildable projection
The platform SHALL index approved records from a stable Git revision into a rebuildable projection. Deleting and rebuilding the projection SHALL NOT change repository knowledge; the repository remains authoritative. [Source: `docs/architecture/domain-and-persistence.md`; `docs/product/project-contract.md`; newly proposed.]

#### Scenario: Rebuild idempotence
- **WHEN** the projection is deleted and rebuilt from the same revision
- **THEN** the resulting native records are identical and repository knowledge is unchanged

#### Scenario: New revision
- **WHEN** the stable branch advances
- **THEN** the platform re-indexes from the new revision without editing the repository

### Requirement: REQ-KNW-004 No silent edit of repository knowledge
The platform SHALL NOT silently edit or override repository knowledge. Proposed changes SHALL enter reviewed pull requests. [Source: `docs/product/project-contract.md`; `docs/governance/policy.yaml` GOV-002; newly proposed.]

#### Scenario: Agent edits protected knowledge
- **WHEN** an agent attempts to modify accepted specs, roadmap or policy
- **THEN** the platform stops the attempt and reports an issue instead of rewriting the repository

### Requirement: REQ-KNW-005 Schema validation before indexing
Native records SHALL be validated against the schema before indexing. Invalid records SHALL be reported as blockers with source and reason, never dropped silently. [Source: `docs/product/project-contract.md`; newly proposed.]

#### Scenario: Invalid record
- **WHEN** a knowledge record fails schema validation
- **THEN** the platform reports a blocker naming the source and reason and does not index the record
