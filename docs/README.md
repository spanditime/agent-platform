# Documentation map

The [implementation specification index](../agent-platform-spec.md) links the full proposed baseline, decomposed by subject below. OpenSpec changes track implementation and decisions.

- [Product scope and milestones](product/README.md)
- [Requirements map](product/requirements.md)
- [Architecture and component boundaries](architecture/README.md)
- [Decisions](decisions/README.md)
- [Integration research](knowledge/external-integration-research.md)
- [M1 disposable operator walkthrough](knowledge/m1-operator-walkthrough.md)
- [Governance policy views](governance/README.md)
- [Current OpenSpec changes](../openspec/changes/bootstrap-control-plane/proposal.md)

Documentation reflects proposed design until an OpenSpec change has been implemented and archived into `openspec/specs/`.

## Record status and authority

| Record | Meaning |
| --- | --- |
| Product and architecture source pages linked from `agent-platform-spec.md` | Approved target direction; not a claim of implementation |
| `openspec/specs/` | Implemented, reviewed behavioral requirements; currently empty |
| `openspec/changes/` | Proposed behavioral changes and implementation plans |
| `docs/product/roadmap.yaml` | Planned sequence and current milestone; `planned` is not delivered |
| `docs/knowledge/` | Verified technical observations with versions and reproducible evidence |
| `docs/decisions/open-decisions.md` | Assumptions and unresolved choices |
| `docs/decisions/` ADRs | Approved direction or a decision with an explicit status |
| `project.yaml` and structured governance YAML | Provisional managed-project views, not runtime-enforced contracts |

Git on the stable branch is the authoritative approved record. Read [traceability conventions](product/traceability.md) before adding identifiers or moving requirements.
