# project-workflow Specification

## Purpose

Keep an auditable, concise record of completed implementation work for each OpenSpec change in the managed project repository.

## Requirements

### Requirement: REQ-GOV-001 Actual-work changelog
Each OpenSpec change SHALL keep `changelog.md` in its change directory once implementation work begins. Entries SHALL briefly record work actually completed, validation actually run and material limitations. Planned tasks SHALL remain in `tasks.md` and SHALL NOT be described as completed work.

#### Scenario: Completing a change task
- **WHEN** an implementation task is completed
- **THEN** the change changelog is updated with a concise account of the completed work and verification

#### Scenario: Archiving a change
- **WHEN** a completed change is archived
- **THEN** its changelog remains with the archived change as an implementation record
