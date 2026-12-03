CREATE TABLE IF NOT EXISTS proxy_health_metrics (
 project_id uuid PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
 checks_total bigint NOT NULL DEFAULT 0,
 checks_success bigint NOT NULL DEFAULT 0,
 checks_failure bigint NOT NULL DEFAULT 0,
 last_check_at timestamptz,
 last_ready boolean,
 last_latency_ms bigint,
 last_http_status integer
);
