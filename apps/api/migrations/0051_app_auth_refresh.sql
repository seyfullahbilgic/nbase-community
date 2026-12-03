CREATE TABLE IF NOT EXISTS app_auth_refresh_tokens (
 token_hash bytea PRIMARY KEY,
 user_id uuid NOT NULL REFERENCES app_auth_users(id) ON DELETE CASCADE,
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS app_auth_refresh_tokens_user_idx ON app_auth_refresh_tokens(user_id);
CREATE INDEX IF NOT EXISTS app_auth_refresh_tokens_expires_idx ON app_auth_refresh_tokens(expires_at);
