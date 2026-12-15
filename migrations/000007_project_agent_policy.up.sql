-- Project-owned agent policy, role scopes, model capabilities and issue tracking.
-- Model capabilities are a fixed platform vocabulary; empty means capability-unknown.
ALTER TABLE model_catalog
    ADD COLUMN capability_revision bigint NOT NULL DEFAULT 1 CHECK (capability_revision > 0);

CREATE TABLE model_capabilities (
    model_id text NOT NULL REFERENCES model_catalog(id) ON DELETE CASCADE,
    capability text NOT NULL,
    PRIMARY KEY (model_id, capability)
);

CREATE TABLE project_agent_policies (
    project_id text PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    version integer NOT NULL CHECK (version > 0),
    runtime jsonb NOT NULL,
    isolation_profile text NOT NULL,
    workload_roles jsonb NOT NULL DEFAULT '{}'::jsonb,
    protected_paths jsonb NOT NULL,
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE project_roles (
    project_id text NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    role_id text NOT NULL,
    required_capabilities jsonb NOT NULL,
    allowed_paths jsonb NOT NULL,
    protected_paths jsonb NOT NULL,
    read_only boolean NOT NULL DEFAULT false,
    tools jsonb NOT NULL,
    secret_refs jsonb NOT NULL,
    work_policy text NOT NULL,
    sandbox_policy text NOT NULL,
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, role_id)
);

-- Attempts pin the role, model capability and project policy revisions and snapshots.
ALTER TABLE attempts ADD COLUMN role_id text;
ALTER TABLE attempts ADD COLUMN role_revision bigint;
ALTER TABLE attempts ADD COLUMN capability_revision bigint;
ALTER TABLE attempts ADD COLUMN project_policy_revision bigint;
ALTER TABLE attempts ADD COLUMN role_snapshot jsonb;
ALTER TABLE attempts ADD COLUMN protected_path_authorizations jsonb NOT NULL DEFAULT '[]'::jsonb;

CREATE TABLE issues (
    id text PRIMARY KEY,
    issue_key text NOT NULL UNIQUE,
    kind text NOT NULL CHECK (kind IN ('task','spec')),
    severity text NOT NULL CHECK (severity IN ('info','warning','error','critical')),
    project_id text REFERENCES projects(id),
    task_id text,
    task_revision bigint,
    job_id text REFERENCES jobs(id),
    attempt_id text REFERENCES attempts(id),
    capability text,
    evidence jsonb NOT NULL DEFAULT '{}'::jsonb,
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('open','resolved')),
    resolution text,
    resolved_by text,
    resolved_at timestamptz,
    resulting_revision text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX issues_status_idx ON issues(status, created_at);
CREATE INDEX issues_task_idx ON issues(task_id, task_revision);
CREATE INDEX issues_attempt_idx ON issues(attempt_id);
