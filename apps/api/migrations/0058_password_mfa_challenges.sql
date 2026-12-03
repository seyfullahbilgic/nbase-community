CREATE TABLE platform_login_challenges (
 token_hash bytea PRIMARY KEY,
 user_id uuid NOT NULL REFERENCES platform_users(id) ON DELETE CASCADE,
 credential_binding bytea NOT NULL,
 attempts integer NOT NULL DEFAULT 0 CHECK(attempts BETWEEN 0 AND 5),
 expires_at timestamptz NOT NULL
);
CREATE INDEX platform_login_challenges_expiry_idx ON platform_login_challenges(expires_at);
