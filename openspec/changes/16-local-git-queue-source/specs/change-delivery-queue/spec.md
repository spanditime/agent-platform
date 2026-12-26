# Spec Delta

## Purpose

Add explicit project selection of a read-only local/bare-Git queue source so
stable-branch discovery and blocker indexing work for local/self-hosted
repositories without changing Forgejo-backed behaviour or adding any local
publication, approval or merge authority.

## ADDED Requirements

### Requirement: REQ-QUE-009 Explicit queue source selection
The control plane SHALL allow a project to explicitly select `queueSource` as
`forgejo` (the default) or `local-git`, validating the value and local
repository URL at registration. Omitted selection SHALL default to `forgejo`
and preserve existing Forgejo-backed behavior. [Source:
`docs/knowledge/test-coverage.md`; newly proposed.]

#### Scenario: Explicit selection defaults to Forgejo
- **WHEN** a project is registered without `queueSource`
- **THEN** its queue source is `forgejo` and existing Forgejo-backed scans behave unchanged

#### Scenario: Invalid source or repository rejected
- **WHEN** a project names an unknown `queueSource` or a `local-git` project names a non-local/unsupported repository URL
- **THEN** registration is rejected without creating the project

### Requirement: REQ-QUE-010 Read-only local Git discovery
A `local-git` project SHALL resolve its stable revision, list directories and
read files at that exact revision from a local or bare repository, failing
closed on invalid refs, missing paths or path traversal. It SHALL remain
read-only and SHALL NOT add local publication, CI, approval or merge authority.
[Source: `docs/architecture/scheduling-and-workers.md`; newly proposed.]

#### Scenario: Active change discovered from local Git
- **WHEN** a `local-git` project points at a local/bare repository whose stable branch contains an approved active change
- **THEN** scanning resolves the exact stable revision and records the same change, task and blocker projections as the Forgejo source for those files

#### Scenario: Invalid revision or path fails closed
- **WHEN** a `local-git` scan encounters a missing stable branch, missing file or path containing traversal
- **THEN** it fails with a clear error and records no false change or task projections

#### Scenario: Read-only boundary
- **WHEN** a `local-git` project scans or dispatches confirmation work
- **THEN** no local publication, pull request, CI observation, approval or merge authority is added; those gates still require the existing Forgejo path

#### Scenario: Profile resolution honors source
- **WHEN** an operator or manual session resolves `project.yaml` at an exact revision for a `local-git` project
- **THEN** resolution reads that exact revision through the same selected source
