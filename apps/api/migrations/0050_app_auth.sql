-- End-user auth identities are separate from nBase administrator API keys.
CREATE TABLE IF NOT EXISTS app_auth_users (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 email text NOT NULL,
 password_hash text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 CONSTRAINT app_auth_email_length CHECK (length(email) BETWEEN 3 AND 254),
 UNIQUE (project_id,email)
);
CREATE TABLE IF NOT EXISTS app_auth_sessions (
 token_hash bytea PRIMARY KEY,
 user_id uuid NOT NULL REFERENCES app_auth_users(id) ON DELETE CASCADE,
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS app_auth_sessions_user_idx ON app_auth_sessions(user_id);
CREATE INDEX IF NOT EXISTS app_auth_sessions_expires_idx ON app_auth_sessions(expires_at);
