# Tasks

## 1. Documentation updates

- [x] 1.1 Update `docs/product/vision.md` to the code-factory operating model.
- [x] 1.2 Update `docs/product/scope.md`: Docker Sandboxes execution backend; native knowledge model + OpenSpec adapter; agent knowledge retrieval (reconcile the "no mandatory RAG" line).
- [x] 1.3 Update `docs/product/governance.md` and `docs/governance/policy.yaml`: specs-enter-via-PR and two-tier question escalation.
- [x] 1.4 Update `docs/architecture/isolation-and-environments.md`: Docker Sandboxes as the execution backend.

## 2. Architecture decision records

- [x] 2.1 Write ADR `0004-docker-sandboxes-execution-backend.md`.
- [x] 2.2 Write ADR `0005-native-knowledge-model-openspec-adapter.md`.
- [x] 2.3 Write ADR `0006-two-tier-question-escalation.md`.
- [x] 2.4 Update `docs/decisions/open-decisions.md` and `docs/decisions/README.md`: close the bubblewrap/systemd decision; open the `sbx` interface-verification and knowledge-model-schema questions.

## 3. Project contract and roadmap

- [x] 3.1 Update `project.yaml`: `execution.profile: docker-sandbox`, `supportedProfiles: [docker-sandbox]`.
- [x] 3.2 Update `docs/product/roadmap.yaml`: reference `10-code-factory-operating-model`, drop the `03` changeRef and `REQ-ISO-*`, re-scope `08`/`09`.
- [x] 3.3 Scaffold `11-docker-sandbox-execution` (re-declares `REQ-ISO-001`…`REQ-ISO-006`, in-repo sandbox profile).
- [x] 3.4 Scaffold the native knowledge model iteration (`12-native-knowledge-model`). Question escalation is folded into the re-scoped `08`/`09`, not a separate iteration.

## 4. Superseded iterations

- [x] 4.1 Archive `03-confined-agent-execution` as superseded; record the outcome in its changelog.
- [x] 4.2 Re-scope (or archive) `08-planning-review-agents` and `09-review-comment-triggers` for the two-tier escalation and native knowledge model.

## 5. Verification and handoff

- [x] 5.1 Run `node scripts/validate-project.mjs`, `openspec validate --changes`, and `check-jsonschema` on `project.yaml`; results recorded in `changelog.md`.
- [x] 5.2 Submit the documentation, ADR and roadmap changes for human Git review. The agent and platform do not approve or merge their own integration.

## Workflow follow-up

- Obtain human review before the document and roadmap edits above are treated as accepted; this change alters approved scope and governance.
- After validation and human review, archive this iteration with its changelog.
