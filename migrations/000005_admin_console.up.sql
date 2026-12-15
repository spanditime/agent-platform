-- First-boot administrator accounts, sessions and operator audit trail.
CREATE TABLE admin_users (
    id text PRIMARY KEY,
    username text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    disabled boolean NOT NULL DEFAULT false,
    must_change_password boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_login_at timestamptz,
    password_changed_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE admin_sessions (
    id text PRIMARY KEY,
    user_id text NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
    session_hash bytea NOT NULL UNIQUE,
    csrf_secret_hash bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    last_reauth_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX admin_sessions_user_id ON admin_sessions(user_id);

CREATE TABLE bootstrap_state (
    id integer PRIMARY KEY CHECK (id = 1),
    administrator_created boolean NOT NULL,
    provisioning_method text NOT NULL CHECK (provisioning_method IN ('interactive','environment')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE admin_audit (
    id bigserial PRIMARY KEY,
    actor text NOT NULL,
    action text NOT NULL,
    target text NOT NULL,
    revision bigint,
    created_at timestamptz NOT NULL DEFAULT now()
);
