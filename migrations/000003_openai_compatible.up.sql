-- API-key Responses providers are control-plane owned; existing catalog rows remain ChatGPT-backed.
CREATE TABLE api_providers (
    id text PRIMARY KEY,
    base_url text NOT NULL,
    key_ciphertext bytea NOT NULL,
    enabled boolean NOT NULL DEFAULT true,
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    updated_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE model_catalog ADD COLUMN provider_id text NOT NULL DEFAULT 'chatgpt';
ALTER TABLE attempts ADD COLUMN provider_id text NOT NULL DEFAULT 'chatgpt';
