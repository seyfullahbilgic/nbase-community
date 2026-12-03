package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"time"
)

func (s *server) recordCloudState(ctx context.Context, id string, raw []byte) {
	var state struct {
		Status          string           `json:"status"`
		Services        []map[string]any `json:"services"`
		Revision        int64            `json:"configuration_revision"`
		LastBackup      time.Time        `json:"last_backup_at"`
		OperationID     string           `json:"operation_id"`
		Kind            string           `json:"operation_kind"`
		OperationStatus string           `json:"operation_status"`
		Result          json.RawMessage  `json:"operation_result"`
		Message         string           `json:"message"`
	}
	if json.Unmarshal(raw, &state) != nil {
		return
	}
	// Cache only typed service health, never worker diagnostics or secrets.
	services := []map[string]string{}
	for _, value := range state.Services {
		service, _ := value["service"].(string)
		if !observedServices[service] {
			continue
		}
		item := map[string]string{"service": service}
		for _, field := range []string{"state", "health"} {
			if value, ok := value[field].(string); ok && len(value) <= 32 {
				item[field] = value
			}
		}
		services = append(services, item)
	}
	switch state.Status {
	case "ready", "stopped", "failed", "degraded", "provisioning", "unknown", "recovery_required":
	default:
		return
	}
	observed, _ := json.Marshal(map[string]any{"status": state.Status, "services": services})
	s.db.ExecContext(ctx, "UPDATE projects SET observed_at=now(),observed_state=$2::jsonb WHERE id=$1::uuid", id, string(observed))
	if state.Status == "ready" {
		s.db.ExecContext(ctx, "UPDATE projects SET status='ready',applied_configuration_revision=greatest(applied_configuration_revision,least(configuration_revision,$2)) WHERE id=$1::uuid AND backend='supabase'", id, state.Revision)
	}
	if !state.LastBackup.IsZero() {
		s.db.ExecContext(ctx, "UPDATE projects SET last_backup_at=greatest(coalesce(last_backup_at,'epoch'),$2) WHERE id=$1::uuid", id, state.LastBackup)
	}
	if uuidPattern.MatchString(state.OperationID) {
		result := state.Result
		if len(result) == 0 || string(result) == "null" {
			result = json.RawMessage(`{}`)
		}
		changed, err := s.db.ExecContext(ctx, "INSERT INTO platform_jobs(id,project_id,kind,status,result) VALUES($1::uuid,$2::uuid,$3,$4,$5::jsonb) ON CONFLICT(id) DO UPDATE SET status=excluded.status,result=excluded.result,updated_at=now() WHERE platform_jobs.status IS DISTINCT FROM excluded.status OR platform_jobs.result IS DISTINCT FROM excluded.result", state.OperationID, id, state.Kind, state.OperationStatus, string(result))
		n := int64(0)
		if err == nil {
			n, _ = changed.RowsAffected()
		}
		if n > 0 && state.Kind == "backup" && state.OperationStatus == "succeeded" {
			s.db.ExecContext(ctx, "UPDATE projects SET backup_lease_until=NULL WHERE id=$1::uuid", id)
		} else if n > 0 && state.Kind == "backup" && state.OperationStatus == "failed" {
			s.db.ExecContext(ctx, "UPDATE projects SET backup_lease_until=now()+interval '15 minutes' WHERE id=$1::uuid", id)
		}
	}
}
func (s *server) backupSchedule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if r.Method == "GET" {
		var hours int
		var last *time.Time
		if s.db.QueryRowContext(ctx, "SELECT backup_schedule_hours,last_backup_at FROM projects WHERE id=$1::uuid", id).Scan(&hours, &last) != nil {
			fail(w, 404, "project not found")
			return
		}
		respond(w, 200, map[string]any{"hours": hours, "last_backup_at": last})
		return
	}
	var in struct {
		Hours int `json:"hours"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Hours != 0 && in.Hours != 6 && in.Hours != 12 && in.Hours != 24 {
		fail(w, 400, "hours must be 0, 6, 12 or 24")
		return
	}
	if in.Hours != 0 {
		resp, e := s.cloudRequest(ctx, id, "GET", "capabilities", nil)
		if e != nil {
			fail(w, 503, "provisioner unavailable")
			return
		}
		var cap struct {
			Backups bool `json:"backups"`
		}
		e = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&cap)
		resp.Body.Close()
		if e != nil || !cap.Backups {
			fail(w, 503, "backup encryption must be configured on the provisioner")
			return
		}
	}
	if _, e := s.db.ExecContext(ctx, "UPDATE projects SET backup_schedule_hours=$2,backup_lease_until=NULL WHERE id=$1::uuid AND backend='supabase'", id, in.Hours); e != nil {
		fail(w, 503, "schedule persistence failed")
		return
	}
	respond(w, 200, map[string]any{"hours": in.Hours})
}
func (s *server) projectBackupDownload(w http.ResponseWriter, r *http.Request) {
	id, backupID := r.PathValue("id"), r.PathValue("backup_id")
	if !uuidPattern.MatchString(backupID) {
		fail(w, 400, "invalid backup UUID")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer cancel()
	resp, e := s.cloudStreamRequest(ctx, id, "backups/"+backupID+"/download")
	if e != nil {
		fail(w, 503, "backup service unavailable")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		fail(w, resp.StatusCode, "encrypted backup unavailable")
		return
	}
	http.NewResponseController(w).SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "application/x-tar")
	w.Header().Set("Content-Disposition", `attachment; filename="nbase-`+id+`-`+backupID+`.tar"`)
	w.Header().Set("Cache-Control", "no-store")
	io.Copy(w, resp.Body)
}
func (s *server) cloudStreamRequest(ctx context.Context, id, path string) (*http.Response, error) {
	return s.cloudStreaming(ctx, id, "GET", path, nil)
}
func (s *server) cloudStreaming(ctx context.Context, id, method, path string, body io.Reader) (*http.Response, error) {
	req, e := http.NewRequestWithContext(ctx, method, "http://supabase-provisioner:8092/v1/stacks/"+id+"/"+path, body)
	if e != nil {
		return nil, e
	}
	req.Header.Set("X-Provisioner-Token", os.Getenv("NBASE_PROVISIONER_TOKEN"))
	transport := s.supabaseTransport
	if transport == nil {
		transport = internalServiceTransport
	}
	return (&http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
}
func (s *server) scheduleOneBackup() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return
	}
	defer tx.Rollback()
	var id string
	e = tx.QueryRowContext(ctx, `SELECT p.id::text FROM projects p JOIN organizations o ON o.id=p.organization_id WHERE p.backend='supabase' AND p.status='ready' AND NOT o.suspended AND p.backup_schedule_hours>0 AND (p.backup_lease_until IS NULL OR p.backup_lease_until<now()) AND (p.last_backup_at IS NULL OR p.last_backup_at+make_interval(hours=>p.backup_schedule_hours)<=now()) ORDER BY coalesce(p.last_backup_at,'epoch') FOR UPDATE OF p SKIP LOCKED LIMIT 1`).Scan(&id)
	if e != nil {
		return
	}
	if _, e = tx.ExecContext(ctx, "UPDATE projects SET backup_lease_until=now()+interval '40 minutes' WHERE id=$1::uuid", id); e != nil || tx.Commit() != nil {
		return
	}
	resp, e := s.cloudRequest(ctx, id, "POST", "backups", bytes.NewBufferString(`{}`))
	if e != nil {
		return
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		s.db.ExecContext(ctx, "UPDATE projects SET backup_lease_until=now()+interval '15 minutes' WHERE id=$1::uuid", id)
	}
}
func (s *server) platformMaintenance() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		s.reconcilePublicRouting()
		s.scheduleOneBackup()
		s.cleanupPlatform()
	}
}
func (s *server) cleanupPlatform() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, q := range []string{"DELETE FROM project_logs WHERE collected_at<now()-interval '7 days'", "DELETE FROM project_alerts WHERE resolved_at<now()-interval '90 days'", "DELETE FROM project_usage WHERE sampled_at<now()-interval '30 days'", "DELETE FROM platform_oidc_states WHERE expires_at<now()", "DELETE FROM platform_oidc_pending WHERE expires_at<now()", "DELETE FROM platform_login_challenges WHERE expires_at<now()", "DELETE FROM studio_tickets WHERE expires_at<now()", "DELETE FROM studio_sessions WHERE expires_at<now()", "DELETE FROM platform_sessions WHERE token_hash IN (SELECT token_hash FROM platform_sessions WHERE expires_at<now() LIMIT 1000)", "DELETE FROM platform_tokens WHERE token_hash IN (SELECT token_hash FROM platform_tokens WHERE expires_at<now() LIMIT 1000)", "DELETE FROM organization_invitations WHERE expires_at<now()", "DELETE FROM platform_email_tokens WHERE expires_at<now()", "DELETE FROM platform_mail_outbox WHERE sent_at<now()-interval '7 days'", "DELETE FROM app_auth_refresh_tokens WHERE expires_at<now()", "DELETE FROM app_auth_sessions ss WHERE ss.expires_at<now() AND NOT EXISTS(SELECT 1 FROM app_auth_refresh_tokens t WHERE t.session_hash=ss.token_hash AND t.expires_at>now())"} {
		s.db.ExecContext(ctx, q)
	}
}
func (s *server) observeProjects() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		rows, e := s.db.QueryContext(ctx, `SELECT p.id::text FROM projects p JOIN organizations o ON o.id=p.organization_id WHERE p.backend='supabase' AND NOT o.suspended ORDER BY coalesce(p.observation_attempted_at,'epoch') LIMIT 20`)
		if e != nil {
			cancel()
			continue
		}
		var ids []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			if ctx.Err() != nil {
				break
			}
			s.db.ExecContext(ctx, "UPDATE projects SET observation_attempted_at=now() WHERE id=$1::uuid", id)
			s.observeOneProject(ctx, id)
		}
		cancel()
	}
}
func (s *server) observeOneProject(ctx context.Context, id string) {
	resp, e := s.cloudRequest(ctx, id, "GET", "status", nil)
	if e != nil {
		return
	}
	var services []map[string]any
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, 32769))
	resp.Body.Close()
	if readErr != nil || len(data) > 32768 || resp.StatusCode != 200 || !json.Valid(data) {
		return
	}
	s.recordCloudState(ctx, id, data)
	var state struct {
		Services []map[string]any `json:"services"`
	}
	json.Unmarshal(data, &state)
	services = state.Services
	s.evaluateAlertValues(ctx, id, map[string]float64{"unhealthy_services": unhealthyServiceCount(services)})
	resp, e = s.cloudRequest(ctx, id, "GET", "metrics", nil)
	if e == nil {
		var sample struct {
			CPU     float64 `json:"cpu_percent"`
			Memory  int64   `json:"memory_bytes"`
			Storage int64   `json:"storage_bytes"`
		}
		e = json.NewDecoder(io.LimitReader(resp.Body, 32768)).Decode(&sample)
		resp.Body.Close()
		if e == nil && resp.StatusCode == 200 && !math.IsNaN(sample.CPU) && !math.IsInf(sample.CPU, 0) && sample.CPU >= 0 && sample.Memory >= 0 && sample.Storage >= 0 {
			s.db.ExecContext(ctx, "INSERT INTO project_usage(project_id,sampled_at,cpu_percent,memory_bytes,storage_bytes) VALUES($1::uuid,date_trunc('minute',now()),$2,$3,$4) ON CONFLICT DO NOTHING", id, sample.CPU, sample.Memory, sample.Storage)
			s.evaluateProjectAlerts(ctx, id, sample.CPU, sample.Memory, sample.Storage, services)
		}
	}
	if os.Getenv("NBASE_LOG_COLLECTION") == "enabled" {
		resp, e = s.cloudRequest(ctx, id, "GET", "log-batch?since="+url.QueryEscape(time.Now().Add(-2*time.Minute).UTC().Format(time.RFC3339Nano)), nil)
		if e == nil {
			var logs struct {
				Entries []logEntry `json:"entries"`
			}
			e = json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&logs)
			resp.Body.Close()
			if e == nil && resp.StatusCode == 200 {
				s.storeProjectLogs(ctx, id, logs.Entries)
			}
		}
	}
}

func (s *server) projectBackupImport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	http.NewResponseController(w).SetReadDeadline(time.Time{})
	http.NewResponseController(w).SetWriteDeadline(time.Time{})
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer cancel()
	r.Body = http.MaxBytesReader(w, r.Body, 501*1024*1024*1024)
	resp, e := s.cloudStreaming(ctx, id, "POST", "backups/import", r.Body)
	if e != nil {
		fail(w, 503, "backup upload unavailable")
		return
	}
	defer resp.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(resp.Body, 65536))
	if e != nil || !json.Valid(raw) {
		fail(w, 502, "invalid import response")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	w.Write(raw)
}

// Public routes are reconciled even when an organization is suspended. Billing must
// block public traffic as well as management sessions. The localhost operator port remains private.
func (s *server) reconcilePublicRouting() {
	if os.Getenv("NBASE_EDGE_ENABLED") != "enabled" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	rows, e := s.db.QueryContext(ctx, "SELECT DISTINCT project_id::text FROM platform_domains WHERE verified ORDER BY project_id::text")
	if e != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		s.syncProjectDomains(ctx, id)
	}
}
