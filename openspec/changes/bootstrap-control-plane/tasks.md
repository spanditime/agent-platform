# M0/M1 tasks

## M0 — research and bootstrap

- [x] TASK-M0-01 Define a worker capability that resolves a project-supplied OpenCode executable from a pinned repository flake; verify its headless invocation, events, cancellation and auth there. Acceptance: a disposable repository devShell supplies the executable and a captured invocation/event example is reproducible; missing or incompatible capability fails clearly.
- [x] TASK-M0-02 Verify Forgejo draft PR, review, checks, branch protection and merge semantics, plus runner isolation; record evidence and an ADR. Acceptance: disposable API examples cover approval and protected merge behavior.
- [x] TASK-M0-03 Initialize OpenSpec for Codex from the pinned flake and verify its local layout/commands. Acceptance: generated skills, CLI version and passing change validation are recorded in `docs/knowledge/external-integration-research.md`.
- [x] TASK-M0-04 Verify n8n event interfaces; record versioned findings. Acceptance: documented payload/auth examples can be validated.
- [x] TASK-M0-05 Scaffold Go executables/packages, pinned dependencies, SQL migrations, contract schemas, platform development flake, managed-project flake template and Taskfile. Acceptance: configuration rejects invalid input and `validate:fast` passes; unimplemented adapters return explicit errors.

## M1 — one authorized delivery

- [x] TASK-M1-01 Implement API-only project registration, explicitly marked bootstrap task submission and approval management. Acceptance: authorized callers can complete this flow with n8n unavailable, and task/source and approval revisions are retained.
- [x] TASK-M1-02 Implement transactional job claim, lease, heartbeat, fencing and completion with fake runtime. Acceptance: duplicate claims and stale completion fail under real PostgreSQL integration tests.
- [x] TASK-M1-03 Implement workspace/run/result capture with a worker runtime capability and verified OpenCode adapter. Acceptance: the fixture repository flake supplies OpenCode; the task records exact baseline, executable version, output, exit status and cancellation.
- [x] TASK-M1-04 Implement restricted PR publication, CI/review observation and merge reconciliation. Acceptance: a task is delivered only after observed merge; worker claims of approval or CI do not change gate state.
- [x] TASK-M1-05 Exercise end-to-end disposable fixture and restart/duplicate-event/unauthorized-merge cases. Acceptance: the fixture runs with n8n absent, independent CI passes and skipped external tests are reported explicitly.
