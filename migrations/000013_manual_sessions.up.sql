-- Project-scoped manual-development credentials, connection selection,
-- persisted manual agent sessions and audit. Manual sessions are separate from
-- jobs/attempts/leases/approvals and can never satisfy automated task gates.

CREATE TABLE manual_credentials (
    id text PRIMARY KEY,
    project_id text NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name text NOT NULL DEFAULT '',
    token_hash bytea UNIQUE,
    state text NOT NULL CHECK (state IN ('active','revoked')) DEFAULT 'active',
    created_at timestamptz NOT NULL DEFAULT now(),
    rotated_at timestamptz,
    revoked_at timestamptz
);

CREATE INDEX manual_credentials_project ON manual_credentials(project_id, state);

CREATE TABLE project_manual_connections (
    project_id text PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    connection_mode text NOT NULL CHECK (connection_mode IN ('reuse','separate')) DEFAULT 'reuse',
    provider_id text NOT NULL DEFAULT '',
    model_id text NOT NULL DEFAULT '',
    forgejo_authorization_ciphertext bytea,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE manual_sessions (
    id text PRIMARY KEY,
    project_id text NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    credential_id text REFERENCES manual_credentials(id) ON DELETE SET NULL,
    operator text NOT NULL DEFAULT '',
    source_revision text NOT NULL,
    role_id text NOT NULL DEFAULT 'developer',
    workload_kind text NOT NULL DEFAULT 'development',
    provider_id text NOT NULL DEFAULT '',
    model_id text NOT NULL DEFAULT '',
    model_slug text NOT NULL DEFAULT '',
    profile_revision text NOT NULL DEFAULT '',
    sandbox_id text NOT NULL DEFAULT '',
    state text NOT NULL CHECK (state IN ('created','running','paused','resumed','terminated','failed')) DEFAULT 'created',
    title text NOT NULL DEFAULT '',
    inference_token_hash bytea,
    git_token_hash bytea,
    inference_token_expires_at timestamptz,
    grant_revision text NOT NULL DEFAULT 'manual-v1',
    cleanup_status text NOT NULL DEFAULT '',
    result jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    terminated_at timestamptz
);

CREATE INDEX manual_sessions_project ON manual_sessions(project_id, state);

CREATE TABLE manual_session_events (
    id text PRIMARY KEY,
    session_id text NOT NULL REFERENCES manual_sessions(id) ON DELETE CASCADE,
    kind text NOT NULL,
    message text NOT NULL DEFAULT '',
    redacted_payload jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE manual_audit (
    id text PRIMARY KEY,
    credential_id text,
    project_id text NOT NULL DEFAULT '',
    operator text NOT NULL DEFAULT '',
    action text NOT NULL,
    target text NOT NULL DEFAULT '',
    outcome text NOT NULL DEFAULT 'ok',
    created_at timestamptz NOT NULL DEFAULT now()
);
