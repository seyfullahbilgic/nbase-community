CREATE TABLE platform_oidc_identities (
 issuer text NOT NULL,subject text NOT NULL,
 user_id uuid NOT NULL REFERENCES platform_users(id) ON DELETE CASCADE,
 created_at timestamptz NOT NULL DEFAULT now(),PRIMARY KEY(issuer,subject)
);
CREATE INDEX platform_oidc_user_idx ON platform_oidc_identities(user_id);
CREATE TABLE platform_oidc_states (
 token_hash bytea PRIMARY KEY,nonce text NOT NULL,verifier_ciphertext bytea NOT NULL,
 link_user uuid REFERENCES platform_users(id) ON DELETE CASCADE,
 parent_session bytea REFERENCES platform_sessions(token_hash) ON DELETE CASCADE,
 expires_at timestamptz NOT NULL
);
CREATE INDEX platform_oidc_states_expiry_idx ON platform_oidc_states(expires_at);
CREATE TABLE platform_oidc_pending (
 token_hash bytea PRIMARY KEY,user_id uuid NOT NULL REFERENCES platform_users(id) ON DELETE CASCADE,
 expires_at timestamptz NOT NULL
);
CREATE INDEX platform_oidc_pending_expiry_idx ON platform_oidc_pending(expires_at);
