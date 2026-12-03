# M0/M1 design

## Proposed architecture

Use a Go control plane and agent worker. Keep domain transitions in pure Go packages. The control plane owns PostgreSQL and exposes authenticated JSON HTTP. The worker claims a task, runs a fake runtime first, then enters the pinned fixture repository devShell and invokes its OpenCode executable through a verified adapter. Forgejo publication and status observation go through a restricted adapter. Independent Actions checks and human review gate delivery.

n8n lives under `integrations/n8n/` as an optional API client. All control decisions and approval records remain in the control plane. The M1 disposable fixture runs with n8n absent.

## Data and recovery

Store project, bootstrap task revision, job, attempt, lease/fencing token, PR link, CI evidence, approval evidence, inbox and outbox. Claims and completion use transactions. Expired attempts enter reconciliation before retry. Inbound events use source event IDs for deduplication. Reconcile Forgejo state after ambiguous publication or merge observations.

## Trust boundaries

The worker receives immutable task and baseline data but cannot approve, merge, or attest independent CI. Agent runtime receives no stable-branch credential. Verify webhook signatures and separate worker, integration and administrator credentials. Treat project commands as untrusted and refuse execution until a supported isolation profile is verified.

## Research gates

Record versions resolved from a disposable repository flake, official interface references, reproducible examples and compatibility evidence in `docs/knowledge/`; record consequential choices in `docs/decisions/`. Do not guess OpenCode flags, Forgejo review semantics or runner isolation. Publish OpenAPI only for endpoints actually implemented.

## Delivery order

M0 interface research and ADRs precede implementation of real adapters. Configuration, schema and migration scaffolding may be reviewed independently. M1 starts with the API and fake runtime, then adds a project-supplied OpenCode runtime and restricted Forgejo publication. Independent CI and observed human merge complete the slice. Each task records its verification evidence and affected revisions.

## Open decisions

- Worker runtime capability contract, project flake output that supplies OpenCode, and the supported headless command and event schema.
- Forgejo protection capabilities and whether a restricted merge gate is required.
- Native sandbox requirements for a disposable project.
- Migration and schema version conventions after checking installed tooling.
