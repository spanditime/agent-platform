# Proposal

## Why

The code-factory direction (`10-code-factory-operating-model`) established a platform-native, configurable knowledge model with OpenSpec as an adapter, so the web interface can explore task and knowledge state and agents can find already-resolved guidance without a human. OpenSpec's fixed spec/change schema cannot model task states, lessons, findings or logs, and cannot be extended. This iteration defines and implements the native model, the OpenSpec adapter, and the retrieval interface.

## What Changes

- Define a platform-native, configurable knowledge schema covering specs, tasks, roadmap, roles, lessons, findings and logs, with stable IDs and provenance.
- Add an OpenSpec adapter that maps `openspec/specs/` and `openspec/changes/` into the native model; `specificationProvider` becomes a real provider boundary.
- Index approved records from stable Git revisions into a rebuildable projection. The repository stays authoritative; the platform never silently edits it.
- Add a retrieval/query interface for agents (find resolved issues and guidance) and the web UI (explore tasks as planned/stalled/in-progress, browse knowledge).
- Enforce least privilege: retrieval returns resolved knowledge with provenance and never returns secrets.

## Capabilities

### New Capabilities

- `knowledge-model`: the platform-native schema, rebuildable projection from stable Git revisions, and the OpenSpec provider/adapter.
- `knowledge-retrieval`: the query interface for agents and the web UI, with task-state views and secret-redaction guarantees.

### Modified Capabilities

None. Existing registry, workflow and integration behavior remain unchanged.

## Impact

Affected areas: control-plane projections, the web UI, the OpenCode adapter context loading, and the admin console. It requires human review because it introduces a new data model and a new retrieval surface. Source targets: `docs/product/scope.md`, `docs/product/project-contract.md`, `docs/architecture/domain-and-persistence.md`, and `docs/decisions/0005-native-knowledge-model-openspec-adapter.md`.
