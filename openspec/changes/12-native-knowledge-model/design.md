# Design

## Context

The code-factory direction (`10-code-factory-operating-model`) and ADR 0005 fix the approach: a platform-native, configurable knowledge model with OpenSpec as one adapter, indexed from stable Git revisions and served to the web UI and agents. This iteration defines and implements that model and its retrieval interface.

## Native model and projection

```
   repository (authoritative, stable revision)
        |
        v
  +------------------- providers / adapters -------------------+
  |  openspec        native yaml/json       (future providers)  |
  +---------------------------+---------------------------------+
                              |
                              v
        +---------------------------------------------+
        |       native knowledge projection (indexed)  |
        |  specs · tasks · roadmap · roles · lessons   |
        |  findings · logs                              |
        +----------------------+----------------------+
                               |
                 +-------------+-------------+
                 v                           v
        +----------------+          +-----------------+
        |   web UI       |          |  agent retrieval |
        |  (explore,     |          |  (find resolved  |
        |   task states) |          |   guidance)      |
        +----------------+          +-----------------+
```

The repository remains authoritative. The projection is rebuildable: deleting and re-indexing from the same revision must reproduce identical records.

## Schema

Records carry a stable ID, entity type, state where applicable, and provenance (source path + revision). The schema is validated (JSON Schema) before indexing; invalid records become blockers, never silently dropped. The exact on-disk representation and where native records live in-repo is finalized in this iteration (see open research).

## OpenSpec adapter

The adapter maps `openspec/specs/` and `openspec/changes/` into native records: a spec becomes requirement records with their scenarios; an active change becomes task records with their checklist state and a `changelog.md`-derived progress marker. `specificationProvider: openspec` selects the adapter; the boundary is provider-shaped so the native model does not depend on OpenSpec's schema or CLI.

## Retrieval

- Query by entity type, state and requirement ID; responses carry provenance and source revision.
- Agent guidance lookup reuses the two-tier escalation path: tier one answers from this retrieval before anything reaches a human.
- Least privilege: responses and logs are redacted; secret references return the name only.

## Recovery and consistency

- The projection is a rebuildable cache; a control-plane restart re-indexes from the stable revision.
- A provider failure leaves existing records intact and records the failure.
- A stale projection is surfaced to the web UI rather than presented as current.

## Open research

- On-disk schema format and in-repo location (a typed `knowledge/` tree vs. reusing existing YAML sources directly).
- Task-state derivation rules (planned/stalled/in-progress from roadmap + changes + changelog).
- Query interface shape: REST/JSON API vs. an MCP tool vs. both.
- How OpenSpec's scenario/requirement structure maps exactly, and how archived changes are represented.
