CREATE TABLE IF NOT EXISTS proxy_audit_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 action text NOT NULL CHECK (action IN ('start','stop','restart','auto-recovery-enable','auto-recovery-disable')),
 outcome text NOT NULL CHECK (outcome IN ('pending','succeeded','rejected','failed','unknown')),
 http_status integer,
 created_at timestamptz NOT NULL DEFAULT now(),
 completed_at timestamptz
);
CREATE INDEX IF NOT EXISTS proxy_audit_events_project_time_idx ON proxy_audit_events(project_id,created_at DESC,id DESC);
