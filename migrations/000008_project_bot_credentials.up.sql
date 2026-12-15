-- Project-scoped bot identities, one-time API keys, encrypted Forgejo
-- bot-user credentials, short-lived branch grants and audit records.
CREATE TABLE project_bots (
    id text PRIMARY KEY,
    project_id text NOT NULL REFERENCES projects(id),
    forgejo_user text NOT NULL,
    state text NOT NULL CHECK (state IN ('active','revoked')),
    branch_pattern text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);

CREATE INDEX project_bots_project_id ON project_bots(project_id);

CREATE TABLE bot_forgejo_credentials (
    bot_id text PRIMARY KEY REFERENCES project_bots(id) ON DELETE CASCADE,
    token_ciphertext bytea NOT NULL,
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE bot_api_keys (
    id text PRIMARY KEY,
    bot_id text NOT NULL REFERENCES project_bots(id) ON DELETE CASCADE,
    key_hash bytea NOT NULL UNIQUE,
    scopes text[] NOT NULL CHECK (cardinality(scopes) > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz,
    revoked_at timestamptz,
    rotated_from text REFERENCES bot_api_keys(id)
);

CREATE INDEX bot_api_keys_bot_id ON bot_api_keys(bot_id);

CREATE TABLE bot_git_grants (
    id text PRIMARY KEY,
    bot_id text NOT NULL REFERENCES project_bots(id) ON DELETE CASCADE,
    key_id text NOT NULL REFERENCES bot_api_keys(id) ON DELETE CASCADE,
    project_id text NOT NULL REFERENCES projects(id),
    repository text NOT NULL,
    branch text NOT NULL,
    branch_pattern text NOT NULL,
    token_hash bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX bot_git_grants_bot_id ON bot_git_grants(bot_id);

CREATE TABLE bot_audit (
    id bigserial PRIMARY KEY,
    bot_id text REFERENCES project_bots(id) ON DELETE SET NULL,
    project_id text REFERENCES projects(id) ON DELETE SET NULL,
    action text NOT NULL,
    target text NOT NULL,
    revision text,
    outcome text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX bot_audit_bot_id_created_at ON bot_audit(bot_id, created_at DESC);
