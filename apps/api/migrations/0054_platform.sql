CREATE TABLE platform_users (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), email text NOT NULL UNIQUE,
 display_name text NOT NULL DEFAULT '', password_hash bytea NOT NULL,
 email_verified boolean NOT NULL DEFAULT false,
 site_admin boolean NOT NULL DEFAULT false, active boolean NOT NULL DEFAULT true,
 mfa_secret bytea, mfa_pending bytea, mfa_last_counter bigint NOT NULL DEFAULT -1, created_at timestamptz NOT NULL DEFAULT now(),
 CHECK (email=lower(email) AND length(email) BETWEEN 3 AND 254)
);
CREATE TABLE platform_sessions (
 token_hash bytea PRIMARY KEY, user_id uuid NOT NULL REFERENCES platform_users(id) ON DELETE CASCADE,
 mfa_verified boolean NOT NULL DEFAULT false, expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX platform_sessions_user_idx ON platform_sessions(user_id);
CREATE TABLE platform_recovery_codes (
 user_id uuid NOT NULL REFERENCES platform_users(id) ON DELETE CASCADE,
 code_hash bytea NOT NULL, PRIMARY KEY(user_id,code_hash)
);
CREATE TABLE organization_members (
 organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
 user_id uuid NOT NULL REFERENCES platform_users(id) ON DELETE CASCADE,
 role text NOT NULL CHECK(role IN ('owner','admin','developer','viewer','billing')),
 created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(organization_id,user_id)
);
CREATE TABLE platform_tokens (
 token_hash bytea PRIMARY KEY, user_id uuid NOT NULL REFERENCES platform_users(id) ON DELETE CASCADE,
 organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 80), scope text NOT NULL CHECK(scope IN ('read','write')),
 expires_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 id uuid NOT NULL UNIQUE DEFAULT gen_random_uuid()
);
CREATE TABLE organization_invitations (
 token_hash bytea PRIMARY KEY, organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
 invited_by uuid NOT NULL REFERENCES platform_users(id), email text NOT NULL,
 role text NOT NULL CHECK(role IN ('owner','admin','developer','viewer','billing')),
 expires_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE platform_plans (
 id text PRIMARY KEY, project_limit integer NOT NULL CHECK(project_limit>0),
 memory_mb integer NOT NULL CHECK(memory_mb>=2048), cpu_millicores integer NOT NULL CHECK(cpu_millicores>=1000),
 backup_retention integer NOT NULL CHECK(backup_retention BETWEEN 1 AND 365),
 monthly_price_cents bigint NOT NULL DEFAULT 0 CHECK(monthly_price_cents>=0)
);
INSERT INTO platform_plans VALUES ('free',2,8192,2000,3,0),('pro',20,16384,4000,14,2500),('business',100,32768,8000,30,9900);
ALTER TABLE organizations ADD COLUMN plan_id text NOT NULL DEFAULT 'free' REFERENCES platform_plans(id);
ALTER TABLE organizations ADD COLUMN suspended boolean NOT NULL DEFAULT false;
ALTER TABLE organizations ADD COLUMN stripe_customer_id text UNIQUE;
ALTER TABLE organizations ADD COLUMN stripe_subscription_id text;
ALTER TABLE projects ADD COLUMN created_by uuid REFERENCES platform_users(id);
ALTER TABLE projects ADD COLUMN provisioner_node text NOT NULL DEFAULT 'local';
CREATE TABLE platform_project_grants (
 project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 user_id uuid NOT NULL REFERENCES platform_users(id) ON DELETE CASCADE,
 role text NOT NULL CHECK(role IN ('developer','viewer')), PRIMARY KEY(project_id,user_id)
);
CREATE TABLE platform_secrets (
 project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 name text NOT NULL CHECK(name ~ '^[A-Z][A-Z0-9_]{0,63}$'), ciphertext bytea NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(project_id,name)
);
CREATE TABLE platform_audit (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 actor_id uuid REFERENCES platform_users(id) ON DELETE SET NULL,
 organization_id uuid REFERENCES organizations(id) ON DELETE SET NULL,
 project_id uuid REFERENCES projects(id) ON DELETE SET NULL,
 action text NOT NULL, status integer NOT NULL, actor_kind text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX platform_audit_org_idx ON platform_audit(organization_id,id DESC);
CREATE TABLE project_usage (
 project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 sampled_at timestamptz NOT NULL, cpu_percent double precision NOT NULL DEFAULT 0,
 memory_bytes bigint NOT NULL DEFAULT 0, storage_bytes bigint NOT NULL DEFAULT 0,
 PRIMARY KEY(project_id,sampled_at)
);
CREATE TABLE billing_events (id text PRIMARY KEY, kind text NOT NULL, received_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE platform_jobs (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 kind text NOT NULL, status text NOT NULL, result jsonb NOT NULL DEFAULT '{}',
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE platform_email_tokens (
 token_hash bytea PRIMARY KEY,user_id uuid NOT NULL REFERENCES platform_users(id) ON DELETE CASCADE,
 kind text NOT NULL CHECK(kind IN ('verify','reset')),expires_at timestamptz NOT NULL
);
CREATE TABLE platform_mail_outbox (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,payload bytea NOT NULL,
 attempts integer NOT NULL DEFAULT 0,created_at timestamptz NOT NULL DEFAULT now(),
 next_attempt timestamptz NOT NULL DEFAULT now(),sent_at timestamptz
);
ALTER TABLE platform_secrets ADD COLUMN revision bigint NOT NULL DEFAULT 1;
ALTER TABLE projects ADD COLUMN configuration_ciphertext bytea;
ALTER TABLE projects ADD COLUMN configuration_revision bigint NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN applied_configuration_revision bigint NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN backup_schedule_hours integer NOT NULL DEFAULT 0 CHECK(backup_schedule_hours IN (0,6,12,24));
ALTER TABLE projects ADD COLUMN last_backup_at timestamptz;
CREATE TABLE platform_domains (
 hostname text PRIMARY KEY, project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 kind text NOT NULL CHECK(kind IN ('api','studio')), created_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE projects ADD COLUMN backup_lease_until timestamptz;
CREATE INDEX platform_sessions_expiry_idx ON platform_sessions(expires_at);
CREATE INDEX platform_tokens_expiry_idx ON platform_tokens(expires_at);
CREATE INDEX platform_audit_created_idx ON platform_audit(created_at);
ALTER TABLE platform_domains ADD COLUMN verified boolean NOT NULL DEFAULT false;
ALTER TABLE platform_domains ADD COLUMN challenge_hash bytea;
CREATE TABLE studio_tickets (
 token_hash bytea PRIMARY KEY,user_id uuid NOT NULL REFERENCES platform_users(id) ON DELETE CASCADE,
 project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 parent_session bytea NOT NULL REFERENCES platform_sessions(token_hash) ON DELETE CASCADE,
 hostname text NOT NULL,expires_at timestamptz NOT NULL
);
CREATE TABLE studio_sessions (
 token_hash bytea PRIMARY KEY,user_id uuid NOT NULL REFERENCES platform_users(id) ON DELETE CASCADE,
 project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 parent_session bytea NOT NULL REFERENCES platform_sessions(token_hash) ON DELETE CASCADE,
 hostname text NOT NULL,expires_at timestamptz NOT NULL
);
ALTER TABLE organizations ADD COLUMN stripe_event_created bigint NOT NULL DEFAULT 0;
CREATE TABLE billing_subscriptions (
 id text PRIMARY KEY,organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
 terminal boolean NOT NULL DEFAULT false,event_created bigint NOT NULL DEFAULT 0
);
