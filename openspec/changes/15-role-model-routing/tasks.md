# Tasks

## 1. Routing model and schema

- [ ] 1.1 Define the per-project, per-role routing schema (provider ID, model ID, settings, revision) and validation in the domain/model catalog; add the `check-jsonschema` fixtures.
- [ ] 1.2 Persist role routing with a routing revision that is pinned at claim; keep the workload-kind mapping as the fallback.

## 2. API and console

- [ ] 2.1 Add admin API endpoints to list/update role routing, reusing session/CSRF/re-auth and `adminSensitive` boundaries, with deterministic fallback in responses.
- [ ] 2.2 Add an admin console panel for role routing that never displays API keys and records audit entries.

## 3. Claim-time resolution

- [ ] 3.1 Resolve the effective model at claim from the pinned role + routing revision (role override → workload kind → project default).
- [ ] 3.2 Verify enabled/capability at claim and pin provider/model/capability/revision; record a task issue on mismatch (no silent substitution).

## 4. Verification and handoff

- [ ] 4.1 Add PostgreSQL/API tests for role override precedence, fallback, invalid assignment rejection, capability mismatch at claim, revision pinning and key non-exposure.
- [ ] 4.2 Run `task validate:fast` and `task validate:postgres`; update `changelog.md` with actual results and material limitations.
- [ ] 4.3 Update `docs/product/roadmap.yaml` (M3 `REQ-RTE-*`) and submit for human Git review.

## Workflow follow-up

- Obtain human Git review of the routing schema and the claim-time resolution boundary before implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
