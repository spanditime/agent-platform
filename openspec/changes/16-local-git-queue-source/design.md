# Design

## Context

`queueSource` is currently satisfied only by the Forgejo contents adapter
(`forgejoQueueSource`) selected globally in `api.queueSrc()`. Projects already
carry `repository_url`, `credential_ref`, `stable_branch` and exact
`source_revision`. `docs/knowledge/test-coverage.md` lists local bare-Git/other
forge scan adapters as follow-ups. The test suite injects a fake source through
`newAPIWithQueueSource`, which must keep taking precedence for existing tests.

## Data and schema

- Add a forward migration `000015_local_git_queue_source` with
  `ALTER TABLE projects ADD COLUMN queue_source text NOT NULL DEFAULT 'forgejo'
  CHECK (queue_source IN ('forgejo','local-git'))`. Existing rows and API
  callers default to `forgejo`; no new tables are introduced.
- Extend `projectInput`/project API responses with `queueSource`. Accept
  `forgejo` or `local-git`; reject unknown values. For `local-git`,
  `repositoryUrl` must be a `file://` URL or an absolute local path; remote
  HTTP(S) URLs are rejected for that source.
- Store and return `queue_source` in project create/list/get queries and update
  `contracts/openapi.yaml` and project documentation.

## Queue source adapter

Add a domain-independent read-only adapter (e.g.
`internal/adapters/localgit`) with no transport or storage dependencies:

- **Repository resolution:** accept `file://` URIs (empty/localhost host only)
  and absolute local paths; clean and validate; reject relative paths,
  traversal, control characters and remote hosts.
- **Git invocation:** use `exec.CommandContext` with argument slices and no
  shell; invoke `git` against the local/bare repository (`git -C <path>`).
  Supported plumbing: branch resolution (`rev-parse --verify <branch>^{commit}`
  after validating branch name), `ls-tree` for directory listing with
  `IsDir`/`Name`/repository-relative `Path`, and `cat-file`/`show` for exact
  blob content. Bound output size and return `found=false` only for genuinely
  missing paths, not for other git failures.
- **Paths and refs:** reject empty/invalid revisions, branch names beginning
  with `-`/containing whitespace or control characters, absolute repository
  paths, and path segments `..`; resolve only exact commits/revisions.
- **Determinism:** sort directory entries and keep bare and non-bare repository
  behaviour identical.

## Source selection

Replace global source selection with per-project selection:

- `api.queueSrcForProject(ctx, projectID)` loads `repository_url`,
  `stable_branch` and `queue_source`; if a test-injected `queueSource` is set it
  still wins, otherwise use the Forgejo or local-Git adapter.
- Use selected source in `scanChanges`, `continueAfterMerge` and manual
  `project.yaml` profile resolution (`resolveManualProfile`). The queue source
  interface already receives `repositoryURL`, so the local adapter remains
  stateless and testable.
- Keep Forgejo adapter and all publication/merge/CI gates untouched; a
  `local-git` project does not gain local merge or PR authority.

## Trust boundaries and security

- Repository knowledge stays authoritative in Git; projections remain
  rebuildable and exact-revision based.
- The adapter is read-only and never executes repository hooks or shell
  interpolation; it invokes only fixed git plumbing commands with argument
  arrays and validates all paths before invocation.
- Project `queue_source` is validated at registration; DB constraint enforces
  allowed values. Credentials remain outside this feature.

## Recovery and external interfaces

- No local state or cache is introduced; every scan/list/read resolves from the
  named exact revision, so control-plane restart recovery rebuilds the same
  projections.
- Reliance on the local `git` executable is an operator dependency installed by
  the repository devShell/NixOS packaging; missing `git` fails closed with a
  clear error. Evidence will record the tested Git version and bare-repo
  fixture commands in `docs/knowledge/`.

## Open assumptions

- The registered project `source_revision` and stable branch point to commits
  that exist in the local repository; a missing stable branch is a scan error.
- Read-only discovery is sufficient for local/CI use in this iteration; a
  later change would define local publication/merge if needed.
- A roadmap `changeRefs` update (if the human sponsor wants it) is a protected
  path edit performed by a human, not by the attempt.
