# Delivery milestones and acceptance

M0 — integration research and bootstrap: define worker runtime capability and the managed-project flake contract that supplies a pinned OpenCode executable; verify its headless interface, events, cancellation and auth from inside a disposable project devShell. Verify Forgejo draft/review/check APIs and branch protection, runner isolation, OpenSpec layout and n8n event interfaces. Record ADRs and verified examples. Scaffold Go, migrations, schemas, the platform development flake, managed-project flake template and Taskfile. Do not implement speculative APIs based on guesses.

M1 — vertical slice: register one project, submit approved bootstrap task, claim via worker, run fake runtime then OpenCode supplied by the fixture repository flake, capture commit, publish PR, observe independent CI and human merge. Demonstrate restart recovery, duplicate event safety and unauthorized merge rejection. No Telegram, speculation or distributed environment manager required yet. Use a disposable fixture repository.

M2 — continuous scheduling: dependency DAG, conflict keys, quotas, cancellation, retry, worker leases/fencing, n8n Telegram and Forgejo feedback workflows. Demonstrate two independent tasks, blocked dependent task, review correction and crash recovery.

M3 — repository contract: Git-backed task import, OpenSpec proposals, requirement analysis/planning, approval provenance, roadmap/architecture projections. Demonstrate approved requirement to executable task traceability and rejection of invalid graph/manifest.

M4 — speculation: draft queue, pinned upstream revisions, stale propagation, reconciliation, independent validation and approval invalidation. Test upstream rejection, squash merge, conflict and stable branch movement.

M5 — environments: restricted provisioning, concurrent multi-service tests, cleanup on failure, optional container/VM profiles. Demonstrate no shared port/volume collisions and no privileged agent socket.

M6 — learning: structured lessons, retrospective workflows, improvement scheduling and effectiveness checks.

M7 — governance: independent audits, fitness functions, scoped blocking, remediation and strategic reporting.

M8 — scaling/self-development: multiple projects and workers, isolation, fairness, release packaging and controlled dogfooding.
