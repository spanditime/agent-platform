# Traceability conventions

Git on the stable branch is the authoritative store for approved project knowledge. The following identifiers remain stable when titles or file locations change. References to proposed behavior do not imply delivery.

| Record | Identifier | Relationship |
| --- | --- | --- |
| Goal | `G1`, `G2`, … | Defined in `goals.yaml`; milestones cite relevant goals |
| Milestone | `M0` … `M8` | Defined in `roadmap.yaml`; depends on other milestone IDs |
| Requirement | `REQ-<CAP>-NNN` | OpenSpec capability requirement; source documentation and change proposal retain provenance |
| OpenSpec change | Stable kebab-case directory name | Proposal cites source requirements and milestones |
| Change implementation log | `openspec/changes/<change>/changelog.md` | Records completed work and verification for that change; retained on archive |
| Implementation task | `TASK-MN-NN` initially | Task in change `tasks.md`, tied to milestone and acceptance criteria |
| Architectural decision | `ADR NNNN` | Decision file cites context and affected change |
| Lesson | `LES-NNN` | Approved lesson cites retrospective and corrective task |
| Audit finding | `FIND-NNN` | Finding cites revision, evidence, scope and resolution criteria |
| Verification evidence | `EVD-<change>-NNN` | Report cites exact revision, command, environment and result |

`REQ-PRJ-*`, `REQ-WRK-*` and `REQ-INT-*` currently exist only in the [proposed M0/M1 change](../../openspec/changes/bootstrap-control-plane/proposal.md). Future changes allocate new IDs without renumbering earlier ones. `docs/product/roadmap.yaml` may cite source documents when a future requirement ID has not yet been proposed.
