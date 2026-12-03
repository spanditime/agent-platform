-- M0 schema for the M1 vertical slice. Apply with a migration runner after M0.
-- External Forgejo review and merge state is observed, not authored here.
CREATE TABLE projects (
    id text PRIMARY KEY,
    repository_url text NOT NULL,
    credential_ref text NOT NULL,
    stable_branch text NOT NULL,
    source_revision text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE task_definitions (
    id text NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    project_id text NOT NULL REFERENCES projects(id),
    source_commit text NOT NULL,
    definition jsonb NOT NULL,
    approved_at timestamptz NOT NULL,
    PRIMARY KEY (id, revision)
);

CREATE TABLE jobs (
    id text PRIMARY KEY,
    task_id text NOT NULL,
    task_revision bigint NOT NULL,
    execution_state text NOT NULL CHECK (execution_state IN ('pending','ready','running','implemented','stale','failed','cancelled')),
    integration_state text NOT NULL CHECK (integration_state IN ('blocked','waiting_dependencies','draft','reconciling','awaiting_approval','approved','merged','rejected')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (task_id, task_revision) REFERENCES task_definitions(id, revision)
);

CREATE TABLE workers (
    id text PRIMARY KEY,
    capabilities jsonb NOT NULL,
    last_seen_at timestamptz NOT NULL
);

CREATE TABLE attempts (
    id text PRIMARY KEY,
    job_id text NOT NULL REFERENCES jobs(id),
    worker_id text NOT NULL REFERENCES workers(id),
    fencing_token bigint NOT NULL CHECK (fencing_token > 0),
    state text NOT NULL CHECK (state IN ('running','reconciling','completed','failed','cancelled')),
    baseline_commit text NOT NULL,
    policy_revision text NOT NULL,
    config_revision text NOT NULL,
    started_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    result jsonb,
    UNIQUE (job_id, fencing_token)
);

CREATE UNIQUE INDEX one_active_attempt_per_job ON attempts(job_id)
    WHERE state IN ('running','reconciling');

CREATE TABLE leases (
    job_id text PRIMARY KEY REFERENCES jobs(id),
    attempt_id text NOT NULL UNIQUE REFERENCES attempts(id),
    fencing_token bigint NOT NULL,
    expires_at timestamptz NOT NULL
);

CREATE TABLE pull_request_links (
    job_id text PRIMARY KEY REFERENCES jobs(id),
    forgejo_repository text NOT NULL,
    pull_request_number bigint NOT NULL,
    head_commit text NOT NULL,
    merged_commit text,
    UNIQUE (forgejo_repository, pull_request_number)
);

CREATE TABLE validation_runs (
    id text PRIMARY KEY,
    job_id text NOT NULL REFERENCES jobs(id),
    source_commit text NOT NULL,
    policy_revision text NOT NULL,
    status text NOT NULL,
    observed_at timestamptz NOT NULL,
    evidence jsonb NOT NULL
);

CREATE TABLE approvals (
    id text PRIMARY KEY,
    job_id text NOT NULL REFERENCES jobs(id),
    reviewed_commit text NOT NULL,
    actor_ref text NOT NULL,
    source text NOT NULL,
    observed_at timestamptz NOT NULL,
    evidence jsonb NOT NULL
);

CREATE TABLE event_inbox (
    source text NOT NULL,
    event_id text NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    payload jsonb NOT NULL,
    processed_at timestamptz,
    PRIMARY KEY (source, event_id)
);

CREATE TABLE event_outbox (
    id text PRIMARY KEY,
    kind text NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    delivered_at timestamptz,
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0)
);
