-- Continuous scheduling primitives: dependency-graph blockers, quotas, retry
-- and cancellation state, deterministic cross-project dispatch fairness and an
-- optional credential-free n8n feedback outbox (reusing event_outbox).

-- Extend blocker kinds for dependency graph rejection and permanent-failure escalation.
ALTER TABLE project_blockers DROP CONSTRAINT project_blockers_kind_check;
ALTER TABLE project_blockers ADD CONSTRAINT project_blockers_kind_check CHECK (kind IN (
    'missing-artifact','plan-unapproved','unresolved-question',
    'dependency-not-delivered','dependency-cycle','dependency-missing',
    'conflict-key','capability-unavailable','secret-unavailable',
    'validation-failed','permanent-failure','review-changes',
    'policy-denied','parse-error'
));

-- Scheduling/retry/quota policy. scope='global' uses scope_id=''.
CREATE TABLE scheduling_policies (
    scope text NOT NULL CHECK (scope IN ('project','global')),
    scope_id text NOT NULL DEFAULT '',
    max_active_attempts integer CHECK (max_active_attempts IS NULL OR (max_active_attempts >= 1 AND max_active_attempts <= 1024)),
    max_attempts_per_window integer CHECK (max_attempts_per_window IS NULL OR (max_attempts_per_window >= 1 AND max_attempts_per_window <= 100000)),
    window_seconds integer NOT NULL DEFAULT 3600 CHECK (window_seconds >= 1 AND window_seconds <= 2678400),
    max_retries integer NOT NULL DEFAULT 2 CHECK (max_retries >= 0 AND max_retries <= 20),
    retry_backoff_seconds integer NOT NULL DEFAULT 30 CHECK (retry_backoff_seconds >= 0 AND retry_backoff_seconds <= 86400),
    reserved_capacity integer NOT NULL DEFAULT 0 CHECK (reserved_capacity >= 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (scope, scope_id),
    CHECK (scope = 'global' OR scope_id <> '')
);

ALTER TABLE jobs ADD COLUMN attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0);
ALTER TABLE jobs ADD COLUMN retry_not_before timestamptz;
ALTER TABLE jobs ADD COLUMN cancelled_at timestamptz;
ALTER TABLE jobs ADD COLUMN cancel_reason text NOT NULL DEFAULT '';

-- Deterministic least-recently-dispatched ordering across projects.
CREATE TABLE project_dispatch_state (
    project_id text PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    last_dispatched_at timestamptz NOT NULL DEFAULT 'epoch'
);
