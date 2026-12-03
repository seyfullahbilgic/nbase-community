package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
)

func roleRank(role string) int {
	switch role {
	case "owner":
		return 4
	case "admin":
		return 3
	case "developer":
		return 2
	case "viewer":
		return 1
	}
	return 0
}

// Missing restrictions retain the organization role; failed lookups must never
// grant the broader organization permissions by accident.
func applyProjectGrant(role, grant string, lookupErr error) (string, error) {
	if roleRank(role) >= 3 {
		return role, nil
	}
	if lookupErr != nil && !errors.Is(lookupErr, sql.ErrNoRows) {
		return "", lookupErr
	}
	if errors.Is(lookupErr, sql.ErrNoRows) || grant == "" {
		return role, nil
	}
	if grant != "viewer" && grant != "developer" {
		return "", errors.New("invalid project grant")
	}
	if roleRank(grant) < roleRank(role) {
		return grant, nil
	}
	return role, nil
}

func (s *server) projectRole(ctx context.Context, a platformActor, id, role string) (string, error) {
	if roleRank(role) >= 3 {
		return role, nil
	}
	var grant string
	err := s.db.QueryRowContext(ctx, "SELECT role FROM platform_project_grants WHERE project_id=$1::uuid AND user_id=$2::uuid", id, a.ID).Scan(&grant)
	return applyProjectGrant(role, grant, err)
}
func (s *server) organizationRole(ctx context.Context, a platformActor, id string) (string, error) {
	if !uuidPattern.MatchString(id) {
		return "", sql.ErrNoRows
	}
	if a.Admin {
		return "owner", nil
	}
	if a.TokenOrg != "" && a.TokenOrg != id {
		return "", sql.ErrNoRows
	}
	var role string
	var suspended bool
	e := s.db.QueryRowContext(ctx, `SELECT m.role,o.suspended FROM organization_members m JOIN organizations o ON o.id=m.organization_id WHERE m.organization_id=$1::uuid AND m.user_id=$2::uuid`, id, a.ID).Scan(&role, &suspended)
	if e != nil {
		return "", e
	}
	if suspended {
		return "suspended:" + role, nil
	}
	return role, nil
}
func (s *server) requireOrganization(w http.ResponseWriter, r *http.Request, id string, min int, billing bool) bool {
	a := actor(r)
	if a.Admin {
		return true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	role, e := s.organizationRole(ctx, a, id)
	if billing {
		role = strings.TrimPrefix(role, "suspended:")
	}
	if e != nil || strings.HasPrefix(role, "suspended:") || !(roleRank(role) >= min || billing && role == "billing") {
		fail(w, 403, "organization permission denied")
		return false
	}
	return true
}
func projectPermission(role, method, path string) bool {
	if roleRank(role) == 0 {
		return false
	}
	sensitive := []string{"/sso/providers", "/migrations", "/alert-rules", "/credentials", "/settings", "/secrets", "/rotate-password", "/backups", "/restore", "/upgrade", "/rollback", "/domains", "/members", "/node", "/delete", "/fetch-backup", "/recover", "/configure"}
	for _, part := range sensitive {
		if strings.Contains(path, part) {
			return roleRank(role) >= 3
		}
	}
	if method == "GET" || method == "HEAD" {
		if strings.Contains(path, "/logs") || strings.Contains(path, "/rows") || strings.Contains(path, "/records") {
			return roleRank(role) >= 2
		}
		return true
	}
	return roleRank(role) >= 2
}
func (s *server) authorizePlatform(w http.ResponseWriter, r *http.Request, a platformActor) bool {
	if !platformCSRF(r, a) {
		fail(w, 403, "invalid CSRF token or origin")
		return false
	}
	if a.Personal && a.Scope == "read" && r.Method != "GET" && r.Method != "HEAD" {
		fail(w, 403, "read-only personal token")
		return false
	}
	if a.Admin {
		return true
	}
	if strings.HasPrefix(r.URL.Path, "/v1/admin/") {
		fail(w, 403, "platform administrator required")
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if org := r.PathValue("organization_id"); org != "" {
		role, e := s.organizationRole(ctx, a, org)
		if strings.Contains(r.URL.Path, "/billing/") || strings.HasSuffix(r.URL.Path, "/plan") || strings.HasSuffix(r.URL.Path, "/usage") {
			role = strings.TrimPrefix(role, "suspended:")
		}
		if e != nil || strings.HasPrefix(role, "suspended:") {
			fail(w, 403, "organization permission denied")
			return false
		}
		return true
	}
	if id := r.PathValue("id"); id != "" {
		if !uuidPattern.MatchString(id) {
			fail(w, 400, "invalid project UUID")
			return false
		}
		var org string
		if s.db.QueryRowContext(ctx, "SELECT organization_id::text FROM projects WHERE id=$1::uuid", id).Scan(&org) != nil {
			fail(w, 404, "project not found")
			return false
		}
		role, e := s.organizationRole(ctx, a, org)
		if e != nil || strings.HasPrefix(role, "suspended:") {
			fail(w, 404, "project not found")
			return false
		}
		role, e = s.projectRole(ctx, a, id, role)
		if e != nil {
			fail(w, 503, "project permissions unavailable")
			return false
		}
		if !projectPermission(role, r.Method, r.URL.Path) {
			fail(w, 403, "project permission denied")
			return false
		}
		return true
	}
	if strings.HasPrefix(r.URL.Path, "/v1/admin/") {
		fail(w, 403, "platform administrator required")
		return false
	}
	return true
}

type auditWriter struct {
	http.ResponseWriter
	status int
}

func (w *auditWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
		w.ResponseWriter.WriteHeader(code)
	}
}
func (w *auditWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	return w.ResponseWriter.Write(b)
}
func (w *auditWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (s *server) audited(next http.HandlerFunc, w http.ResponseWriter, r *http.Request) {
	if !platformEnabled() {
		next(w, r)
		return
	}
	wrapped := &auditWriter{ResponseWriter: w}
	next(wrapped, r)
	status := wrapped.status
	if status == 0 {
		status = 200
	}
	a := actor(r)
	kind := "platform_user"
	if a.ID == "" {
		kind = "administrator_key"
	}
	if a.Personal {
		kind = "personal_token"
	}
	var projectID, orgID any
	if id := r.PathValue("id"); uuidPattern.MatchString(id) {
		projectID = id
	}
	if id := r.PathValue("organization_id"); uuidPattern.MatchString(id) {
		orgID = id
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var userID any
	if a.ID != "" {
		userID = a.ID
	}
	action := r.Method + " " + r.Pattern
	if len(action) > 250 {
		action = action[:250]
	}
	// No request bodies, query strings, tokens, passwords or raw URLs are recorded.
	_, e := s.db.ExecContext(ctx, `INSERT INTO platform_audit(actor_id,organization_id,project_id,action,status,actor_kind) VALUES($1::uuid,coalesce($2::uuid,(SELECT organization_id FROM projects WHERE id=$3::uuid)),$3::uuid,$4,$5,$6)`, userID, orgID, projectID, action, status, kind)
	if e != nil {
		log.Print("platform audit persistence failed")
	}
}
