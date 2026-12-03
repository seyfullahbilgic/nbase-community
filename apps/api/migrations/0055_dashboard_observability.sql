ALTER TABLE projects ADD COLUMN observed_at timestamptz;
ALTER TABLE projects ADD COLUMN observed_state jsonb NOT NULL DEFAULT '{}';
ALTER TABLE projects ADD COLUMN observation_attempted_at timestamptz;
CREATE TABLE project_logs (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 service text NOT NULL, occurred_at timestamptz NOT NULL,
 severity text NOT NULL CHECK(severity IN ('debug','info','warning','error')),
 message text NOT NULL CHECK(octet_length(message)<=16384),
 fingerprint bytea NOT NULL, collected_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(project_id,fingerprint)
);
CREATE INDEX project_logs_search_idx ON project_logs(project_id,occurred_at DESC,id DESC);
CREATE INDEX project_logs_cursor_idx ON project_logs(project_id,id DESC);
CREATE INDEX project_logs_service_idx ON project_logs(project_id,service,occurred_at DESC);
CREATE TABLE project_alert_rules (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 name text NOT NULL CHECK(length(name) BETWEEN 1 AND 100),
 metric text NOT NULL CHECK(metric IN ('cpu_percent','memory_percent','storage_bytes','unhealthy_services')),
 threshold double precision NOT NULL CHECK(threshold>=0 AND threshold<1e15),
 enabled boolean NOT NULL DEFAULT true, created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(project_id,name)
);
CREATE TABLE project_alerts (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 rule_id uuid NOT NULL REFERENCES project_alert_rules(id) ON DELETE CASCADE,
 name text NOT NULL, metric text NOT NULL, value double precision NOT NULL, threshold double precision NOT NULL,
 opened_at timestamptz NOT NULL DEFAULT now(), resolved_at timestamptz, acknowledged_at timestamptz,
 acknowledged_by uuid REFERENCES platform_users(id) ON DELETE SET NULL,
 notified_at timestamptz
);
CREATE UNIQUE INDEX project_alerts_active_idx ON project_alerts(rule_id) WHERE resolved_at IS NULL;
CREATE INDEX project_alerts_project_idx ON project_alerts(project_id,opened_at DESC);
