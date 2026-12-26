# Spec Delta

## Purpose

Prove a real platform-delivered change in a dedicated repository.

## ADDED Requirements

### Requirement: REQ-DFT-001 Dogfood result file
The repository SHALL contain a tracked `dogfood-result.txt` file with the
content `dogfood-real-repo` after the approved change is delivered.

#### Scenario: Result file created
- **WHEN** the approved dogfood task is implemented and merged
- **THEN** `dogfood-result.txt` exists at the repository root with content `dogfood-real-repo`
