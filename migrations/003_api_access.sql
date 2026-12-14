-- Accounts, API keys, daily usage, and portal sessions.
-- Additive only: no existing table changes.

CREATE TABLE accounts (
    id bigserial PRIMARY KEY,
    github_id bigint NOT NULL UNIQUE,
    github_login text NOT NULL,
    -- NULL uses the configured default daily limit.
    daily_limit integer CHECK (daily_limit IS NULL OR daily_limit >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    disabled_at timestamptz
);

CREATE TABLE api_keys (
    id bigserial PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    name text NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    display_prefix text NOT NULL,
    key_hash bytea NOT NULL UNIQUE CHECK (length(key_hash) = 32),
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    revoked_at timestamptz
);

CREATE INDEX api_keys_account_idx ON api_keys (account_id);

-- One row per account and UTC day. Quota is per account, not per key.
CREATE TABLE api_usage (
    account_id bigint NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    day date NOT NULL,
    request_count integer NOT NULL CHECK (request_count >= 0),
    PRIMARY KEY (account_id, day)
);

CREATE TABLE portal_sessions (
    token_hash bytea PRIMARY KEY CHECK (length(token_hash) = 32),
    account_id bigint NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);

CREATE INDEX portal_sessions_account_idx ON portal_sessions (account_id);
CREATE INDEX portal_sessions_expires_idx ON portal_sessions (expires_at);
