-- Worker sandbox-login health and interactive sbx login device-flow sessions.
ALTER TABLE workers ADD COLUMN sandbox_login_required boolean NOT NULL DEFAULT false;
ALTER TABLE workers ADD COLUMN sandbox_login_message text NOT NULL DEFAULT '';
ALTER TABLE workers ADD COLUMN sandbox_login_updated_at timestamptz;

CREATE TABLE worker_sandbox_logins (
    id text PRIMARY KEY,
    worker_id text NOT NULL REFERENCES workers(id) ON DELETE CASCADE,
    status text NOT NULL CHECK (status IN ('requested','starting','awaiting','authenticated','failed','cancelled')) DEFAULT 'requested',
    login_url text NOT NULL DEFAULT '',
    user_code text NOT NULL DEFAULT '',
    message text NOT NULL DEFAULT '',
    requested_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz
);

CREATE INDEX worker_sandbox_logins_worker ON worker_sandbox_logins(worker_id, created_at DESC);
