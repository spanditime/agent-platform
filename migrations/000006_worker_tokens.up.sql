-- Pre-issued worker UUID/token registration.
-- Preserve existing active/paused workers by carrying their token hash forward.
-- Legacy pending enrollment records have no pre-issued token and are revoked
-- rather than silently left usable through the removed enrollment exchange.
ALTER TABLE workers ADD COLUMN token_hash bytea;
ALTER TABLE workers ADD COLUMN created_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE workers ADD COLUMN activated_at timestamptz;

UPDATE workers SET token_hash = auth_hash, auth_hash = NULL WHERE auth_hash IS NOT NULL;
UPDATE workers SET activated_at = last_seen_at
WHERE state IN ('active','paused') AND last_seen_at IS NOT NULL;
UPDATE workers SET state = 'revoked', enrollment_hash = NULL
WHERE state = 'pending' AND token_hash IS NULL AND enrollment_hash IS NOT NULL;
UPDATE workers SET enrollment_hash = NULL WHERE enrollment_hash IS NOT NULL;

CREATE UNIQUE INDEX workers_token_hash_idx ON workers(token_hash)
WHERE token_hash IS NOT NULL;
