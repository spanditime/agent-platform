-- Project/environment secret definitions, versioned encrypted or external
-- values, short-lived job/attempt grants and value-free audit records.
CREATE TABLE secret_scopes (
    id text PRIMARY KEY,
    project_id text NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    environment text NOT NULL DEFAULT 'default',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, environment)
);

CREATE TABLE secrets (
    id text PRIMARY KEY,
    scope_id text NOT NULL REFERENCES secret_scopes(id) ON DELETE CASCADE,
    project_id text NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    environment text NOT NULL DEFAULT 'default',
    name text NOT NULL,
    state text NOT NULL CHECK (state IN ('active','disabled')),
    latest_version integer NOT NULL DEFAULT 0 CHECK (latest_version >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, environment, name)
);

CREATE INDEX secrets_project_id ON secrets(project_id);

CREATE TABLE secret_versions (
    id text PRIMARY KEY,
    secret_id text NOT NULL REFERENCES secrets(id) ON DELETE CASCADE,
    version integer NOT NULL CHECK (version > 0),
    backend text NOT NULL CHECK (backend IN ('local','vault')),
    ciphertext bytea,
    external_ref text,
    created_at timestamptz NOT NULL DEFAULT now(),
    revoked_at timestamptz,
    last_used_at timestamptz,
    CHECK (
        (backend = 'local' AND ciphertext IS NOT NULL AND external_ref IS NULL)
        OR (backend = 'vault' AND ciphertext IS NULL AND external_ref IS NOT NULL)
    ),
    UNIQUE (secret_id, version)
);

CREATE TABLE secret_grants (
    id text PRIMARY KEY,
    secret_id text NOT NULL REFERENCES secrets(id) ON DELETE CASCADE,
    secret_version_id text NOT NULL REFERENCES secret_versions(id) ON DELETE CASCADE,
    project_id text NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    environment text NOT NULL,
    job_id text NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    attempt_id text NOT NULL REFERENCES attempts(id) ON DELETE CASCADE,
    purpose text NOT NULL,
    token_hash bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    used_at timestamptz,
    revoked_at timestamptz
);

CREATE INDEX secret_grants_project_id ON secret_grants(project_id, created_at DESC);
CREATE INDEX secret_grants_attempt_id ON secret_grants(attempt_id);

CREATE TABLE secret_audit (
    id bigserial PRIMARY KEY,
    event_key text UNIQUE,
    secret_id text REFERENCES secrets(id) ON DELETE SET NULL,
    project_id text REFERENCES projects(id) ON DELETE SET NULL,
    environment text NOT NULL DEFAULT '',
    secret_name text NOT NULL DEFAULT '',
    version integer,
    job_id text,
    attempt_id text,
    grant_id text,
    actor text,
    action text NOT NULL,
    target text NOT NULL,
    outcome text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX secret_audit_project_created ON secret_audit(project_id, created_at DESC);
CREATE INDEX secret_audit_secret_created ON secret_audit(secret_id, created_at DESC);
