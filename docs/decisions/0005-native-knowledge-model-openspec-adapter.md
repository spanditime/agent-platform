# ADR 0005: Platform-native knowledge model with OpenSpec as an adapter

Status: proposed for human Git review (2026-12-15).

## Context

OpenSpec owns a fixed spec/change schema and CLI. The web interface and agent retrieval need task states (planned/stalled/in-progress), lessons, findings, retrospectives, and task logs that OpenSpec does not model. OpenSpec is "too broad and too unmodifiable" for this: it cannot be extended to store the richer structured knowledge the platform must index and serve. `project.yaml` already names OpenSpec via `knowledge.specificationProvider`, implying a provider boundary that does not yet exist.

## Decision

Define a platform-native, configurable knowledge model — specs, tasks, roadmap, roles, lessons, findings, logs — as the authoritative schema the platform indexes and serves. OpenSpec becomes one provider/adapter that maps its `specs/` and `changes/` into that model, so existing tooling keeps working while the platform owns the schema. The web interface and agent retrieval query the native model, not OpenSpec directly.

## Consequences

- One configurable schema powers exploration, retrieval, and the web interface; a gradual migration, not a big-bang rewrite.
- The `specificationProvider` abstraction becomes real; OpenSpec stays as the current authoring tool while the native model is built.
- Adds a retrieval layer that must respect least privilege: agents may query resolved knowledge, never secrets (the "no credentials in logs/Git" rule is unchanged).
- The model schema, query interface, and OpenSpec adapter mapping are defined in a follow-on iteration; this ADR fixes the direction only.

## Review coverage

- **Ownership:** the platform owns the schema and indexing; the repository remains authoritative for content (Git is authoritative for integration review and merge status).
- **Migration:** OpenSpec remains usable during the transition, so no existing spec or change is invalidated.
- **Evidence:** direction captured in `openspec/changes/archive/2026-12-16-10-code-factory-operating-model`.
