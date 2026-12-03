# Traceability conventions

Git on the stable branch is the authoritative store for approved project knowledge. The following identifiers remain stable when titles or file locations change. References to proposed behavior do not imply delivery.

| Record | Identifier | Relationship |
| --- | --- | --- |
| Goal | `G1`, `G2`, … | Defined in `goals.yaml`; milestones cite relevant goals |
| Milestone | `M0` … `M8` | Defined in `roadmap.yaml`; depends on other milestone IDs |
| Requirement | `REQ-<CAP>-NNN` | OpenSpec capability requirement; source documentation and change proposal retain provenance |
| OpenSpec change | `NN-kebab-case` | Numbered iteration in planned execution order; the number is stable and never reused |
| Change implementation log | `openspec/changes/<NN-kebab-case>/changelog.md` | Records completed work and verification for that change; retained on archive |
| Implementation task | `TASK-MN-NN` initially | Task in change `tasks.md`, tied to milestone and acceptance criteria |
| Architectural decision | `ADR NNNN` | Decision file cites context and affected change |
| Lesson | `LES-NNN` | Approved lesson cites retrospective and corrective task |
| Audit finding | `FIND-NNN` | Finding cites revision, evidence, scope and resolution criteria |
| Verification evidence | `EVD-<change>-NNN` | Report cites exact revision, command, environment and result |

Accepted requirement IDs live in [`openspec/specs/`](../../openspec/specs/), grouped by capability. M0/M1 allocated `REQ-PRJ-*`, `REQ-WRK-*`, `REQ-INT-*`, `REQ-GOV-001`, plus the model-catalog, worker-registration and application-packaging requirements. Future changes allocate new IDs without renumbering earlier ones. `docs/product/roadmap.yaml` may cite source documents when a future requirement ID has not yet been proposed. Archived changes retain their changelog and spec deltas under `openspec/changes/archive/`.

## Numbered iterations

The M3 change-delivery queue projects each active change, task and blocker with a stable key tied to the source revision. A projection is an index, not a new requirement: `ProjectChange` references the numbered change directory, `ProjectTask` references the task line, and `Blocker` references the artifact or capability that prevents readiness. Delivered status still comes from an observed merge, not from a checked box.

An active OpenSpec change is an iteration and uses the directory `openspec/changes/NN-kebab-case/`. `NN` is allocated in planned execution order, starting at `01`, and the full name is used in OpenSpec commands, roadmap `changeRefs`, documentation links and branch names. To insert an iteration between two existing numbers without renumbering them, append a lowercase letter, for example `06a-kebab-case`; a suffixed iteration is distinct from its base and sits immediately after it. Numbers are stable and never reused; do not renumber other changes when one is archived or abandoned. A dropped iteration keeps its number and records its outcome. Archive as `openspec/changes/archive/YYYY-MM-DD-NN-kebab-case/`; archives created before this convention keep their existing names. The repository validator rejects unnumbered active changes and duplicate numbers, including suffixed numbers.
