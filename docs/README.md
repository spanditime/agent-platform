# Documentation map

The [implementation specification index](../agent-platform-spec.md) links the full proposed baseline, decomposed by subject below. OpenSpec changes track implementation and decisions.

- [Product scope and milestones](product/README.md)
- [Requirements map](product/requirements.md)
- [Architecture and component boundaries](architecture/README.md)
- [Decisions](decisions/README.md)
- [Integration research](knowledge/external-integration-research.md)
- [M1 disposable operator walkthrough](knowledge/m1-operator-walkthrough.md)
- [Change delivery queue evidence](knowledge/change-delivery-queue.md)
- [Docker Compose test harness evidence](knowledge/compose-test-harness.md)
- [Real OpenCode + DeepSeek validation evidence](knowledge/real-open-code-deepseek-validation.md)
- [Sandbox-in-sandbox deployment harness evidence](knowledge/sbx-in-sbx-deployment.md)
- [NixOS deployment and external infrastructure runbook](knowledge/nixos-deployment-runbook.md)
- [Real Forgejo and dedicated test repository setup](knowledge/forgejo-real-repo-setup.md)
- [First in-use operator runbook](knowledge/first-in-use-operator-runbook.md)
- [Governance policy views](governance/README.md)
- [Active numbered OpenSpec iterations](../openspec/changes/)
- [Archived changes and implementation logs](../openspec/changes/archive/)
- [Accepted capability specs](../openspec/specs/)
- [Numbered iteration convention](product/traceability.md#numbered-iterations)

Documentation reflects proposed design until an OpenSpec change has been implemented and archived into `openspec/specs/`. M0 and M1 are archived; M2 planning covers the operator setup console, worker self-registration, confined execution, role/model enforcement and the first dogfooded change.

## Record status and authority

| Record | Meaning |
| --- | --- |
| Product and architecture source pages linked from `agent-platform-spec.md` | Approved target direction; not a claim of implementation |
| `openspec/specs/` | Implemented, reviewed behavioral requirements accepted from archived changes |
| `openspec/changes/` | Proposed behavioral changes and implementation plans; completed changes move to `archive/` with their changelogs |
| `docs/product/roadmap.yaml` | Planned sequence and current milestone; `planned` is not delivered |
| `docs/knowledge/` | Verified technical observations with versions and reproducible evidence |
| `docs/decisions/open-decisions.md` | Assumptions and unresolved choices |
| `docs/decisions/` ADRs | Approved direction or a decision with an explicit status |
| `project.yaml` and structured governance YAML | Provisional managed-project views, not runtime-enforced contracts |

Git on the stable branch is the authoritative approved record. Read [traceability conventions](product/traceability.md) before adding identifiers or moving requirements.
