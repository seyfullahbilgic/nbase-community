package main

import (
	"context"
	"database/sql"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var secretName = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

func validFunctionSecret(name string) bool {
	if !secretName.MatchString(name) {
		return false
	}
	for _, prefix := range []string{"SUPABASE_", "NBASE_", "JWT_", "POSTGRES_", "DATABASE_", "DENO_", "NODE_", "LD_", "DYLD_", "GIT_", "SSL_", "HTTP_", "HTTPS_", "AWS_"} {
		if strings.HasPrefix(name, prefix) {
			return false
		}
	}
	switch name {
	case "PATH", "HOME", "USER", "SHELL", "PORT", "NO_PROXY", "VERIFY_JWT", "BASH_ENV":
		return false
	}
	return true
}
func (s *server) platformSecrets(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if r.Method == "GET" {
		rows, e := s.db.QueryContext(ctx, "SELECT name,updated_at,revision FROM platform_secrets WHERE project_id=$1::uuid ORDER BY name", id)
		if e != nil {
			fail(w, 503, "secrets unavailable")
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var name string
			var updated time.Time
			var revision int64
			if rows.Scan(&name, &updated, &revision) != nil {
				fail(w, 503, "secrets unavailable")
				return
			}
			items = append(items, map[string]any{"name": name, "updated_at": updated, "revision": revision})
		}
		if rows.Err() != nil {
			fail(w, 503, "secrets unavailable")
			return
		}
		respond(w, 200, items)
		return
	}
	name := r.PathValue("name")
	if !validFunctionSecret(name) {
		fail(w, 400, "invalid or reserved function secret name")
		return
	}
	var encrypted []byte
	var e error
	if r.Method == "PUT" {
		var in struct {
			Value string `json:"value"`
		}
		if !decode(w, r, &in) {
			return
		}
		if len(in.Value) > 16384 {
			fail(w, 413, "secret exceeds 16 KiB")
			return
		}
		encrypted, e = sealCredential("project-secret:"+id+":"+name, in.Value)
		if e != nil {
			fail(w, 503, "secret encryption unavailable")
			return
		}
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "secret persistence unavailable")
		return
	}
	defer tx.Rollback()
	var revision int64
	if tx.QueryRowContext(ctx, "UPDATE projects SET configuration_revision=configuration_revision+1 WHERE id=$1::uuid RETURNING configuration_revision", id).Scan(&revision) != nil {
		fail(w, 404, "project not found")
		return
	}
	if r.Method == "DELETE" {
		_, e = tx.ExecContext(ctx, "DELETE FROM platform_secrets WHERE project_id=$1::uuid AND name=$2", id, name)
	} else {
		_, e = tx.ExecContext(ctx, "INSERT INTO platform_secrets(project_id,name,ciphertext,revision) VALUES($1::uuid,$2,$3,$4) ON CONFLICT(project_id,name) DO UPDATE SET ciphertext=excluded.ciphertext,revision=excluded.revision,updated_at=now()", id, name, encrypted, revision)
	}
	if e != nil || tx.Commit() != nil {
		fail(w, 503, "secret persistence failed")
		return
	}
	respond(w, 200, map[string]any{"name": name, "revision": revision, "status": "saved_apply_configuration_required"})
}
func (s *server) platformAudit(w http.ResponseWriter, r *http.Request) {
	org := r.PathValue("organization_id")
	if !s.requireOrganization(w, r, org, 3, false) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	rows, e := s.db.QueryContext(ctx, `SELECT id,coalesce(actor_id::text,''),coalesce(project_id::text,''),action,status,actor_kind,created_at FROM platform_audit WHERE organization_id=$1::uuid ORDER BY id DESC LIMIT 200`, org)
	if e != nil {
		fail(w, 503, "audit unavailable")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id int64
		var user, project, action, kind string
		var status int
		var created time.Time
		if rows.Scan(&id, &user, &project, &action, &status, &kind, &created) != nil {
			fail(w, 503, "audit unavailable")
			return
		}
		items = append(items, map[string]any{"id": id, "actor_id": user, "project_id": project, "action": action, "status": status, "actor_kind": kind, "created_at": created})
	}
	if rows.Err() != nil {
		fail(w, 503, "audit unavailable")
		return
	}
	respond(w, 200, items)
}
func (s *server) organizationPlan(w http.ResponseWriter, r *http.Request) {
	org := r.PathValue("organization_id")
	if !s.requireOrganization(w, r, org, 1, true) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var plan string
	var max, memory, cpu, retention, count int
	var price int64
	var suspended bool
	e := s.db.QueryRowContext(ctx, `SELECT p.id,p.project_limit,p.memory_mb,p.cpu_millicores,p.backup_retention,p.monthly_price_cents,o.suspended,(SELECT count(*) FROM projects WHERE organization_id=o.id) FROM organizations o JOIN platform_plans p ON p.id=o.plan_id WHERE o.id=$1::uuid`, org).Scan(&plan, &max, &memory, &cpu, &retention, &price, &suspended, &count)
	if e != nil {
		fail(w, 404, "organization not found")
		return
	}
	respond(w, 200, map[string]any{"plan": plan, "project_limit": max, "projects": count, "memory_mb_per_project": memory, "cpu_millicores_per_project": cpu, "backup_retention": retention, "monthly_price_cents": price, "currency": "USD", "suspended": suspended})
}
func (s *server) adminOrganizationPlan(w http.ResponseWriter, r *http.Request) {
	if !actor(r).Admin {
		fail(w, 403, "platform administrator required")
		return
	}
	var in struct {
		Plan      string `json:"plan"`
		Suspended *bool  `json:"suspended"`
	}
	if !decode(w, r, &in) {
		return
	}
	org := r.PathValue("organization_id")
	if !uuidPattern.MatchString(org) {
		fail(w, 400, "invalid organization UUID")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "plan unavailable")
		return
	}
	defer tx.Rollback()
	var current string
	if tx.QueryRowContext(ctx, "SELECT plan_id FROM organizations WHERE id=$1::uuid FOR UPDATE", org).Scan(&current) != nil {
		fail(w, 404, "organization not found")
		return
	}
	if in.Plan == "" {
		in.Plan = current
	}
	var limit, count int
	if tx.QueryRowContext(ctx, "SELECT project_limit FROM platform_plans WHERE id=$1", in.Plan).Scan(&limit) != nil {
		fail(w, 400, "unknown plan")
		return
	}
	if tx.QueryRowContext(ctx, "SELECT count(*) FROM projects WHERE organization_id=$1::uuid", org).Scan(&count) != nil {
		fail(w, 503, "quota unavailable")
		return
	}
	if count > limit {
		fail(w, 409, "remove projects before downgrading this plan")
		return
	}
	if in.Suspended == nil {
		_, e = tx.ExecContext(ctx, "UPDATE organizations SET plan_id=$2 WHERE id=$1::uuid", org, in.Plan)
	} else {
		_, e = tx.ExecContext(ctx, "UPDATE organizations SET plan_id=$2,suspended=$3 WHERE id=$1::uuid", org, in.Plan, *in.Suspended)
	}
	if e != nil || tx.Commit() != nil {
		fail(w, 503, "plan persistence failed")
		return
	}
	respond(w, 200, map[string]string{"status": "updated", "plan": in.Plan, "note": "resource changes apply on the next project configuration or deployment"})
}
func (s *server) organizationUsage(w http.ResponseWriter, r *http.Request) {
	org := r.PathValue("organization_id")
	if !s.requireOrganization(w, r, org, 1, true) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	rows, e := s.db.QueryContext(ctx, `SELECT p.id::text,p.name,coalesce(u.cpu_percent,0),coalesce(u.memory_bytes,0),coalesce(u.storage_bytes,0),u.sampled_at FROM projects p LEFT JOIN LATERAL(SELECT * FROM project_usage WHERE project_id=p.id ORDER BY sampled_at DESC LIMIT 1) u ON true WHERE p.organization_id=$1::uuid ORDER BY p.created_at LIMIT 200`, org)
	if e != nil {
		fail(w, 503, "usage unavailable")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, name string
		var cpu float64
		var memory, storage int64
		var sampled sql.NullTime
		if rows.Scan(&id, &name, &cpu, &memory, &storage, &sampled) != nil {
			fail(w, 503, "usage unavailable")
			return
		}
		var stamp any
		if sampled.Valid {
			stamp = sampled.Time
		}
		items = append(items, map[string]any{"project_id": id, "name": name, "cpu_percent": cpu, "memory_bytes": memory, "storage_bytes": storage, "sampled_at": stamp})
	}
	if rows.Err() != nil {
		fail(w, 503, "usage unavailable")
		return
	}
	respond(w, 200, map[string]any{"projects": items, "metering": "point-in-time observations; invoices are managed by the configured billing provider"})
}
func (s *server) projectGrants(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	uid := r.PathValue("user_id")
	if !uuidPattern.MatchString(uid) {
		fail(w, 400, "invalid user UUID")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if r.Method == "DELETE" {
		if _, e := s.db.ExecContext(ctx, "DELETE FROM platform_project_grants WHERE project_id=$1::uuid AND user_id=$2::uuid", id, uid); e != nil {
			fail(w, 503, "grant removal failed")
			return
		}
		respond(w, 200, map[string]string{"status": "inherited_organization_role"})
		return
	}
	var in struct {
		Role string `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Role != "viewer" && in.Role != "developer" {
		fail(w, 400, "project restriction must be viewer or developer")
		return
	}
	var member bool
	if s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM organization_members m JOIN projects p ON p.organization_id=m.organization_id WHERE p.id=$1::uuid AND m.user_id=$2::uuid)", id, uid).Scan(&member) != nil || !member {
		fail(w, 404, "organization member not found")
		return
	}
	if _, e := s.db.ExecContext(ctx, "INSERT INTO platform_project_grants(project_id,user_id,role) VALUES($1::uuid,$2::uuid,$3) ON CONFLICT(project_id,user_id) DO UPDATE SET role=excluded.role", id, uid, in.Role); e != nil {
		fail(w, 503, "grant update failed")
		return
	}
	respond(w, 200, map[string]string{"status": "restricted", "role": in.Role})
}
