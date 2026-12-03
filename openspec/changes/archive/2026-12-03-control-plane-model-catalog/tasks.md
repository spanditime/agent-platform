# Tasks

## 1. Catalog and secret boundary

- [x] 1.1 Record the provider, catalog, project mapping, and credential trust boundary in a reviewed ADR; verify its decisions cover persistence, transport, rotation, and rollback, and update `changelog.md` with actual work.
- [x] 1.2 Add control-plane ChatGPT browser sign-in with PKCE, loopback callback, ID-token verification, scope validation, encrypted credential persistence, refresh, and sign-out; verify mocked OAuth success and failure paths, update OpenAPI and `changelog.md`.
- [x] 1.2a Add a loopback administrator page to generate or recover the ChatGPT credential key into private control-plane state, without returning it or overwriting an encrypted connection; verify persistence and recovery in PostgreSQL tests, update API and deployment documentation and `changelog.md`.
- [x] 1.3 Add versioned ChatGPT model catalog persistence and administrator API with validation for IDs, runtime model names, and status; verify create/update/disable and unauthorized-write integration tests, update OpenAPI and `changelog.md`.
- [x] 1.4 Verify the pinned project-supplied OpenCode CLI and isolated provider configuration with a disposable mock; record versioned evidence in `docs/knowledge/`, fail explicitly for unverified interfaces, and update `changelog.md`.
- [x] 1.5 Add administrator-managed OpenAI-compatible API connections with encrypted keys, endpoint validation, metadata-only reads, rotation and disable; associate catalog models with providers and pin connection revisions. Verify a `deepseek-flash` bugfix claim and a successful OpenCode mock turn without leaking the real key, update the settings page, OpenAPI and `changelog.md`.

## 2. Worker registration and identity

- [x] 2.1 Add administrator-created pending worker records and one-time enrollment credentials stored only as hashes; verify unauthorized creation, invalid credentials, and credential replay in PostgreSQL integration tests, update OpenAPI and `changelog.md`.
- [x] 2.2 Enroll workers with validated capabilities and issue a distinct per-worker authentication credential; verify capability validation and that credentials are returned only once, document operator secret-file storage and update `changelog.md`.
- [x] 2.3 Bind claim, heartbeat, and completion authorization to the authenticated worker and attempt owner; verify cross-worker and shared-token rejection tests, update API documentation and `changelog.md`.
- [x] 2.4 Add administrator inspect, pause/resume, revoke, and rotate operations; verify claim blocking, immediate token invalidation, and active-lease reconciliation in integration tests, document lifecycle behavior and update `changelog.md`.

## 3. Task selection and claim

- [x] 3.1 Add administrator-managed, versioned per-project mappings from `planning`, `development`, and `bugfix` to catalog model IDs; verify separate project choices, mapping updates, unknown kinds, and unauthorized writes in integration tests, update project settings API documentation and `changelog.md`.
- [x] 3.2 Make task definitions carry only workload kind and reject embedded model/provider settings; verify accepted kinds and rejected overrides in integration tests, update the project contract/OpenAPI and `changelog.md`.
- [x] 3.3 Resolve the current project mapping and enabled ChatGPT model during transactional claim, pin mapping, connection, and model revisions to the attempt, and return a runnable claim with an attempt-scoped inference grant only on success; verify missing mapping, disabled/unconnected behavior, mapping changes, and restart consistency in PostgreSQL tests, update claim documentation and `changelog.md`.

## 4. Worker and fixture

- [x] 4.1 Replace shared worker-token self-registration with enrollment and per-worker credential loading; remove `AP_WORKER_MODEL` and worker-local model credentials, invoke project-pinned OpenCode with only the claim-resolved model and inference grant, and fail closed on incomplete claims. Verify adapter and worker tests, update module guidance and `changelog.md`.
- [x] 4.2 Adapt disposable fixture scripts to create and enroll a worker, configure a provider and model centrally, map the fixture project's `development` workload to that model, and submit a task with that kind; verify `task validate:fast` and the relevant available fixture target, record actual checks and skipped external checks in `changelog.md`.
- [x] 4.3 Verify enrollment, claim, and runtime result paths do not persist or log credential values; run `git diff --check` and the relevant Taskfile validation target, document the fixture-only transport limit and keep deployment worker disabled, then update `changelog.md`.

## Workflow follow-up

- Obtain human Git review of the proposal and ADR before substantial implementation.
- After implementation, independent validation and human review, sync accepted behavior and archive this change with its changelog.
