-- Control-plane-owned ChatGPT connection, model routing, and worker identities.
CREATE TABLE chatgpt_connections (
    id text PRIMARY KEY,
    client_id text NOT NULL,
    host_id text NOT NULL,
    subject text NOT NULL,
    email text NOT NULL,
    scopes text[] NOT NULL,
    token_ciphertext bytea NOT NULL,
    expires_at timestamptz NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    connected boolean NOT NULL DEFAULT true,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE model_catalog (
    id text PRIMARY KEY,
    model_slug text NOT NULL,
    enabled boolean NOT NULL DEFAULT true,
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE project_model_mappings (
    project_id text NOT NULL REFERENCES projects(id),
    workload_kind text NOT NULL CHECK (workload_kind IN ('planning','development','bugfix')),
    model_id text NOT NULL REFERENCES model_catalog(id),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, workload_kind)
);

ALTER TABLE workers ADD COLUMN state text NOT NULL DEFAULT 'revoked'
    CHECK (state IN ('pending','active','paused','revoked'));
ALTER TABLE workers ADD COLUMN enrollment_hash bytea;
ALTER TABLE workers ADD COLUMN auth_hash bytea;
ALTER TABLE workers ALTER COLUMN last_seen_at DROP NOT NULL;

ALTER TABLE attempts ADD COLUMN model_id text;
ALTER TABLE attempts ADD COLUMN model_revision bigint;
ALTER TABLE attempts ADD COLUMN model_slug text;
ALTER TABLE attempts ADD COLUMN mapping_revision bigint;
ALTER TABLE attempts ADD COLUMN connection_revision bigint;
ALTER TABLE attempts ADD COLUMN inference_token_hash bytea;
ALTER TABLE attempts ADD COLUMN inference_count integer NOT NULL DEFAULT 0;
