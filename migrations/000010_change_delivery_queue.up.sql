-- Rebuildable stable-branch change/task/blocker projections and delivery queue.
-- Git remains authoritative; these rows may be deleted and rebuilt from an
-- exact stable revision without changing repository contents.
CREATE TABLE project_scans (
    project_id text NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    source_revision text NOT NULL,
    status text NOT NULL CHECK (status IN ('complete','failed')),
    error text NOT NULL DEFAULT '',
    max_parallel_agents integer NOT NULL DEFAULT 1 CHECK (max_parallel_agents >= 1),
    changes_count integer NOT NULL DEFAULT 0 CHECK (changes_count >= 0),
    tasks_count integer NOT NULL DEFAULT 0 CHECK (tasks_count >= 0),
    blockers_count integer NOT NULL DEFAULT 0 CHECK (blockers_count >= 0),
    scanned_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, source_revision)
);

CREATE TABLE project_changes (
    project_id text NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    source_revision text NOT NULL,
    change_id text NOT NULL,
    change_prefix text NOT NULL,
    title text NOT NULL DEFAULT '',
    plan_status text NOT NULL CHECK (plan_status IN ('approved','unapproved')),
    artifacts jsonb NOT NULL DEFAULT '{}'::jsonb,
    dependencies jsonb NOT NULL DEFAULT '[]'::jsonb,
    conflict_keys jsonb NOT NULL DEFAULT '[]'::jsonb,
    delivered boolean NOT NULL DEFAULT false,
    stale boolean NOT NULL DEFAULT false,
    blocker_count integer NOT NULL DEFAULT 0 CHECK (blocker_count >= 0),
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, source_revision, change_id)
);

CREATE INDEX project_changes_project_revision ON project_changes(project_id, source_revision, change_prefix);

CREATE TABLE project_tasks (
    project_id text NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    source_revision text NOT NULL,
    change_id text NOT NULL,
    task_id text NOT NULL,
    title text NOT NULL,
    checked boolean NOT NULL DEFAULT false,
    ordering integer NOT NULL CHECK (ordering >= 0),
    dependencies jsonb NOT NULL DEFAULT '[]'::jsonb,
    conflict_keys jsonb NOT NULL DEFAULT '[]'::jsonb,
    acceptance_criteria jsonb NOT NULL DEFAULT '[]'::jsonb,
    workload_kind text NOT NULL DEFAULT 'development',
    role_id text NOT NULL DEFAULT '',
    required_secrets jsonb NOT NULL DEFAULT '[]'::jsonb,
    parse_error text NOT NULL DEFAULT '',
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, source_revision, change_id, task_id)
);

CREATE TABLE project_blockers (
    id text PRIMARY KEY,
    project_id text NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    blocker_key text NOT NULL,
    source_revision text NOT NULL,
    change_id text NOT NULL DEFAULT '',
    task_id text NOT NULL DEFAULT '',
    kind text NOT NULL CHECK (kind IN (
        'missing-artifact','plan-unapproved','unresolved-question',
        'dependency-not-delivered','conflict-key','capability-unavailable',
        'secret-unavailable','validation-failed','review-changes',
        'policy-denied','parse-error'
    )),
    reason text NOT NULL,
    status text NOT NULL CHECK (status IN ('open','resolved')),
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    resolved_at timestamptz,
    resolved_by text,
    resolution text,
    resolved_source_revision text,
    UNIQUE (project_id, blocker_key)
);

CREATE INDEX project_blockers_project_status ON project_blockers(project_id, status, change_id);

CREATE TABLE delivery_queue (
    id text PRIMARY KEY,
    project_id text NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    source_revision text NOT NULL,
    change_id text NOT NULL,
    task_id text NOT NULL,
    priority integer NOT NULL CHECK (priority >= 0),
    state text NOT NULL CHECK (state IN (
        'waiting','blocked','queued','running','awaiting_review',
        'awaiting_approval','approved','delivered','failed','stopped'
    )),
    reason text NOT NULL DEFAULT '',
    job_id text REFERENCES jobs(id),
    pull_request_number bigint,
    conflict_keys jsonb NOT NULL DEFAULT '[]'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    delivered_at timestamptz,
    UNIQUE (project_id, source_revision, change_id, task_id)
);

CREATE INDEX delivery_queue_project_state ON delivery_queue(project_id, state, priority);
CREATE UNIQUE INDEX delivery_queue_job_once ON delivery_queue(job_id) WHERE job_id IS NOT NULL;
