package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

var observedServices = map[string]bool{"db": true, "studio": true, "api-gw": true, "auth": true, "rest": true, "realtime": true, "storage": true, "imgproxy": true, "meta": true, "functions": true, "supavisor": true}

type logEntry struct {
	Service   string    `json:"service"`
	Timestamp time.Time `json:"timestamp"`
	Severity  string    `json:"severity"`
	Message   string    `json:"message"`
}

func queryLimit(r *http.Request, def, max int) (int, bool) {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return def, true
	}
	n, e := strconv.Atoi(raw)
	return n, e == nil && n >= 1 && n <= max
}
func (s *server) projectOverview(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	id := r.PathValue("id")
	var name, backend, status, org string
	var observed, last sql.NullTime
	var state []byte
	var revision, applied int64
	var hours int
	e := s.db.QueryRowContext(ctx, `SELECT name,backend,status,organization_id::text,observed_at,observed_state,configuration_revision,applied_configuration_revision,last_backup_at,backup_schedule_hours FROM projects WHERE id=$1::uuid`, id).Scan(&name, &backend, &status, &org, &observed, &state, &revision, &applied, &last, &hours)
	if e != nil {
		fail(w, 404, "project not found")
		return
	}
	var snapshot map[string]any
	json.Unmarshal(state, &snapshot)
	if snapshot == nil {
		snapshot = map[string]any{}
	}
	if v, ok := snapshot["status"].(string); ok {
		status = v
	}
	var cpu float64
	var memory, storage int64
	var sampled sql.NullTime
	e = s.db.QueryRowContext(ctx, "SELECT cpu_percent,memory_bytes,storage_bytes,sampled_at FROM project_usage WHERE project_id=$1::uuid ORDER BY sampled_at DESC LIMIT 1", id).Scan(&cpu, &memory, &storage, &sampled)
	if e != nil && e != sql.ErrNoRows {
		fail(w, 503, "metrics unavailable")
		return
	}
	var alerts int
	if e = s.db.QueryRowContext(ctx, "SELECT count(*) FROM project_alerts WHERE project_id=$1::uuid AND resolved_at IS NULL", id).Scan(&alerts); e != nil {
		fail(w, 503, "alerts unavailable")
		return
	}
	var stamp, backup, sampleTime any
	if observed.Valid {
		stamp = observed.Time
	}
	if last.Valid {
		backup = last.Time
	}
	if sampled.Valid {
		sampleTime = sampled.Time
	}
	// Operational output excludes worker messages/results, credentials and user data.
	respond(w, 200, map[string]any{"id": id, "name": name, "backend": backend, "organization_id": org, "status": status, "observed_at": stamp, "stale": !observed.Valid || time.Since(observed.Time) > 3*time.Minute, "services": snapshot["services"], "configuration_revision": revision, "applied_revision": applied, "last_backup_at": backup, "backup_schedule_hours": hours, "active_alerts": alerts, "metrics_stale": !sampled.Valid || time.Since(sampled.Time) > 3*time.Minute, "metrics": map[string]any{"cpu_percent": cpu, "memory_bytes": memory, "storage_bytes": storage, "sampled_at": sampleTime}})
}
func (s *server) projectMetricHistory(w http.ResponseWriter, r *http.Request) {
	hours := 24
	if raw := r.URL.Query().Get("hours"); raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil || n < 1 || n > 720 {
			fail(w, 400, "hours must be 1-720")
			return
		}
		hours = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	// Time buckets keep a 30-day response bounded to at most 1441 points.
	bucket := int(math.Ceil(float64(hours*60) / 1440))
	if bucket < 1 {
		bucket = 1
	}
	rows, e := s.db.QueryContext(ctx, `SELECT to_timestamp(floor(extract(epoch FROM sampled_at)/($3*60))*($3*60)),avg(cpu_percent),max(memory_bytes),max(storage_bytes) FROM project_usage WHERE project_id=$1::uuid AND sampled_at>=now()-make_interval(hours=>$2) GROUP BY 1 ORDER BY 1`, r.PathValue("id"), hours, bucket)
	if e != nil {
		fail(w, 503, "metric history unavailable")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var at time.Time
		var cpu float64
		var memory, storage int64
		if rows.Scan(&at, &cpu, &memory, &storage) != nil {
			fail(w, 503, "metric history unavailable")
			return
		}
		items = append(items, map[string]any{"timestamp": at, "cpu_percent": cpu, "memory_bytes": memory, "storage_bytes": storage})
	}
	if rows.Err() != nil {
		fail(w, 503, "metric history unavailable")
		return
	}
	respond(w, 200, map[string]any{"points": items, "bucket_minutes": bucket, "hours": hours})
}
func (s *server) projectLogSearch(w http.ResponseWriter, r *http.Request) {
	limit, ok := queryLimit(r, 100, 500)
	if !ok {
		fail(w, 400, "limit must be 1-500")
		return
	}
	q := r.URL.Query()
	service, severity, search := q.Get("service"), q.Get("severity"), q.Get("q")
	if service != "" && !observedServices[service] || severity != "" && severity != "debug" && severity != "info" && severity != "warning" && severity != "error" || len(search) > 256 {
		fail(w, 400, "invalid log filter")
		return
	}
	before := int64(0)
	if raw := q.Get("before"); raw != "" {
		n, e := strconv.ParseInt(raw, 10, 64)
		if e != nil || n < 1 {
			fail(w, 400, "invalid log cursor")
			return
		}
		before = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	rows, e := s.db.QueryContext(ctx, `SELECT id,service,occurred_at,severity,message FROM project_logs WHERE project_id=$1::uuid AND ($2='' OR service=$2) AND ($3='' OR severity=$3) AND ($4='' OR strpos(lower(message),lower($4))>0) AND ($5::bigint=0 OR id<$5) ORDER BY id DESC LIMIT $6`, r.PathValue("id"), service, severity, search, before, limit)
	if e != nil {
		fail(w, 503, "log search unavailable")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	var cursor int64
	for rows.Next() {
		var id int64
		var service, severity, message string
		var at time.Time
		if rows.Scan(&id, &service, &at, &severity, &message) != nil {
			fail(w, 503, "log search unavailable")
			return
		}
		cursor = id
		items = append(items, map[string]any{"id": id, "service": service, "timestamp": at, "severity": severity, "message": message})
	}
	if rows.Err() != nil {
		fail(w, 503, "log search unavailable")
		return
	}
	respond(w, 200, map[string]any{"entries": items, "next_cursor": cursor, "retention_days": 7, "collection_enabled": os.Getenv("NBASE_LOG_COLLECTION") == "enabled"})
}
func (s *server) storeProjectLogs(ctx context.Context, id string, entries []logEntry) error {
	if len(entries) > 2000 {
		entries = entries[:2000]
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	for _, entry := range entries {
		if !observedServices[entry.Service] || entry.Timestamp.IsZero() || entry.Timestamp.After(time.Now().Add(time.Minute)) || entry.Timestamp.Before(time.Now().Add(-7*24*time.Hour)) || len(entry.Message) > 16384 {
			continue
		}
		switch entry.Severity {
		case "debug", "info", "warning", "error":
		default:
			entry.Severity = "info"
		}
		fingerprint := sha256.Sum256([]byte(entry.Service + "\x00" + entry.Timestamp.UTC().Format(time.RFC3339Nano) + "\x00" + entry.Message))
		if _, e = tx.ExecContext(ctx, "INSERT INTO project_logs(project_id,service,occurred_at,severity,message,fingerprint) VALUES($1::uuid,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING", id, entry.Service, entry.Timestamp, entry.Severity, entry.Message, fingerprint[:]); e != nil {
			return e
		}
	}
	return tx.Commit()
}
func (s *server) projectAlertRules(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	id := r.PathValue("id")
	if r.Method == "GET" {
		rows, e := s.db.QueryContext(ctx, "SELECT id::text,name,metric,threshold,enabled FROM project_alert_rules WHERE project_id=$1::uuid ORDER BY created_at", id)
		if e != nil {
			fail(w, 503, "alert rules unavailable")
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var uid, name, metric string
			var threshold float64
			var enabled bool
			if rows.Scan(&uid, &name, &metric, &threshold, &enabled) != nil {
				fail(w, 503, "alert rules unavailable")
				return
			}
			items = append(items, map[string]any{"id": uid, "name": name, "metric": metric, "threshold": threshold, "enabled": enabled})
		}
		if rows.Err() != nil {
			fail(w, 503, "alert rules unavailable")
			return
		}
		respond(w, 200, items)
		return
	}
	if r.Method == "DELETE" {
		uid := r.PathValue("rule_id")
		if !uuidPattern.MatchString(uid) {
			fail(w, 400, "invalid rule UUID")
			return
		}
		result, e := s.db.ExecContext(ctx, "DELETE FROM project_alert_rules WHERE id=$1::uuid AND project_id=$2::uuid", uid, id)
		if e != nil {
			fail(w, 503, "rule deletion unavailable")
			return
		}
		n, _ := result.RowsAffected()
		if n == 0 {
			fail(w, 404, "rule not found")
			return
		}
		respond(w, 200, map[string]string{"status": "deleted"})
		return
	}
	var in struct {
		Name      string  `json:"name"`
		Metric    string  `json:"metric"`
		Threshold float64 `json:"threshold"`
		Enabled   *bool   `json:"enabled"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Name) < 1 || len(in.Name) > 100 || math.IsNaN(in.Threshold) || math.IsInf(in.Threshold, 0) || in.Threshold < 0 || in.Threshold >= 1e15 {
		fail(w, 400, "invalid rule name or threshold")
		return
	}
	switch in.Metric {
	case "cpu_percent", "memory_percent", "storage_bytes", "unhealthy_services":
	default:
		fail(w, 400, "unsupported alert metric")
		return
	}
	if in.Metric == "memory_percent" && in.Threshold > 100 {
		fail(w, 400, "memory threshold cannot exceed 100 percent")
		return
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	var uid string
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "rule persistence unavailable")
		return
	}
	defer tx.Rollback()
	var locked string
	if tx.QueryRowContext(ctx, "SELECT id::text FROM projects WHERE id=$1::uuid FOR UPDATE", id).Scan(&locked) != nil {
		fail(w, 404, "project not found")
		return
	}
	var count int
	var exists bool
	if tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM project_alert_rules WHERE project_id=$1::uuid AND name=$2)", id, in.Name).Scan(&exists) != nil {
		fail(w, 503, "alert rule lookup unavailable")
		return
	}
	if tx.QueryRowContext(ctx, "SELECT count(*) FROM project_alert_rules WHERE project_id=$1::uuid", id).Scan(&count) != nil || count >= 50 && !exists {
		fail(w, 409, "at most 50 alert rules per project")
		return
	}
	e = tx.QueryRowContext(ctx, `INSERT INTO project_alert_rules(project_id,name,metric,threshold,enabled) VALUES($1::uuid,$2,$3,$4,$5) ON CONFLICT(project_id,name) DO UPDATE SET metric=excluded.metric,threshold=excluded.threshold,enabled=excluded.enabled RETURNING id::text`, id, in.Name, in.Metric, in.Threshold, enabled).Scan(&uid)
	if e != nil || tx.Commit() != nil {
		fail(w, 503, "rule persistence unavailable")
		return
	}
	respond(w, 200, map[string]any{"id": uid, "enabled": enabled})
}
func (s *server) projectAlerts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	id := r.PathValue("id")
	if r.Method == "POST" {
		alert, e := strconv.ParseInt(r.PathValue("alert_id"), 10, 64)
		if e != nil || alert < 1 {
			fail(w, 400, "invalid alert ID")
			return
		}
		var uid any
		if actor(r).ID != "" {
			uid = actor(r).ID
		}
		result, e := s.db.ExecContext(ctx, "UPDATE project_alerts SET acknowledged_at=now(),acknowledged_by=$3::uuid WHERE project_id=$1::uuid AND id=$2", id, alert, uid)
		if e != nil {
			fail(w, 503, "acknowledgement unavailable")
			return
		}
		n, _ := result.RowsAffected()
		if n == 0 {
			fail(w, 404, "alert not found")
			return
		}
		respond(w, 200, map[string]string{"status": "acknowledged"})
		return
	}
	rows, e := s.db.QueryContext(ctx, "SELECT id,name,metric,value,threshold,opened_at,resolved_at,acknowledged_at FROM project_alerts WHERE project_id=$1::uuid ORDER BY id DESC LIMIT 200", id)
	if e != nil {
		fail(w, 503, "alerts unavailable")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var uid int64
		var name, metric string
		var value, threshold float64
		var opened time.Time
		var resolved, ack *time.Time
		if rows.Scan(&uid, &name, &metric, &value, &threshold, &opened, &resolved, &ack) != nil {
			fail(w, 503, "alerts unavailable")
			return
		}
		items = append(items, map[string]any{"id": uid, "name": name, "metric": metric, "value": value, "threshold": threshold, "opened_at": opened, "resolved_at": resolved, "acknowledged_at": ack})
	}
	if rows.Err() != nil {
		fail(w, 503, "alerts unavailable")
		return
	}
	respond(w, 200, items)
}
func (s *server) evaluateProjectAlerts(ctx context.Context, id string, cpu float64, memory, storage int64, services []map[string]any) error {
	if math.IsNaN(cpu) || math.IsInf(cpu, 0) || cpu < 0 || memory < 0 || storage < 0 {
		return nil
	}
	policy, e := s.projectResourcePolicy(ctx, id)
	if e != nil {
		return e
	}
	values := map[string]float64{"cpu_percent": cpu, "memory_percent": 100 * float64(memory) / (float64(policy.MemoryMB) * 1048576), "storage_bytes": float64(storage), "unhealthy_services": unhealthyServiceCount(services)}
	return s.evaluateAlertValues(ctx, id, values)
}
func unhealthyServiceCount(services []map[string]any) float64 {
	healthy := map[string]bool{}
	for _, service := range services {
		name, _ := service["service"].(string)
		if observedServices[name] && service["state"] == "running" && (service["health"] == "healthy" || name == "meta" && service["health"] != "unhealthy") {
			healthy[name] = true
		}
	}
	return float64(len(observedServices) - len(healthy))
}
func (s *server) evaluateAlertValues(ctx context.Context, id string, values map[string]float64) error {

	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	rows, e := tx.QueryContext(ctx, "SELECT id::text,name,metric,threshold,enabled FROM project_alert_rules WHERE project_id=$1::uuid FOR UPDATE", id)
	if e != nil {
		return e
	}
	type rule struct {
		id, name, metric string
		threshold        float64
		enabled          bool
	}
	var rules []rule
	for rows.Next() {
		var rule rule
		if e = rows.Scan(&rule.id, &rule.name, &rule.metric, &rule.threshold, &rule.enabled); e != nil {
			rows.Close()
			return e
		}
		rules = append(rules, rule)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	for _, rule := range rules {
		value, available := values[rule.metric]
		if !available && rule.enabled {
			continue
		}
		if !rule.enabled || value <= rule.threshold {
			if _, e = tx.ExecContext(ctx, "UPDATE project_alerts SET resolved_at=now() WHERE rule_id=$1::uuid AND resolved_at IS NULL", rule.id); e != nil {
				return e
			}
			continue
		}
		var alert int64
		e = tx.QueryRowContext(ctx, `INSERT INTO project_alerts(project_id,rule_id,name,metric,value,threshold) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6) ON CONFLICT(rule_id) WHERE resolved_at IS NULL DO UPDATE SET value=excluded.value RETURNING id`, id, rule.id, rule.name, rule.metric, value, rule.threshold).Scan(&alert)
		if e != nil {
			return e
		}
		// Notifications use the existing encrypted mail outbox, once per alert incident.
		if mailConfigured() {
			var notified *time.Time
			if tx.QueryRowContext(ctx, "SELECT notified_at FROM project_alerts WHERE id=$1 FOR UPDATE", alert).Scan(&notified) != nil {
				continue
			}
			if notified == nil {
				recipients, e := tx.QueryContext(ctx, `SELECT u.email FROM platform_users u JOIN organization_members m ON m.user_id=u.id JOIN projects p ON p.organization_id=m.organization_id WHERE p.id=$1::uuid AND m.role IN ('owner','admin') AND u.active AND u.email_verified`, id)
				if e != nil {
					return e
				}
				var emails []string
				for recipients.Next() {
					var email string
					if recipients.Scan(&email) == nil {
						emails = append(emails, email)
					}
				}
				e = recipients.Err()
				recipients.Close()
				if e != nil {
					return e
				}
				for _, email := range emails {
					if e = queueMailTx(ctx, tx, email, "nBase project alert: "+rule.name, "Project "+id+" exceeded the configured "+rule.metric+" threshold. Review the project monitoring page."); e != nil {
						return e
					}
				}
				if len(emails) > 0 {
					if _, e = tx.ExecContext(ctx, "UPDATE project_alerts SET notified_at=now() WHERE id=$1", alert); e != nil {
						return e
					}
				}
			}
		}
	}
	return tx.Commit()
}
