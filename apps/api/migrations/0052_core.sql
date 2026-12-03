-- Legacy opaque sessions cannot be upgraded to JWT; revoke once on upgrade.
DELETE FROM app_auth_refresh_tokens;
DELETE FROM app_auth_sessions;
ALTER TABLE app_auth_refresh_tokens ADD COLUMN session_hash bytea NOT NULL REFERENCES app_auth_sessions(token_hash) ON DELETE CASCADE;
CREATE TABLE project_data_credentials (
 project_id uuid PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
 encrypted_password bytea NOT NULL,
 encrypted_migration_password bytea NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE project_relays (
 project_id uuid PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
 encrypted_token bytea NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT now()
);
