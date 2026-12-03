package main

import (
	"context"
	"database/sql"
	"net/http"
	"time"
)

func validOrgRole(role string) bool {
	return role == "owner" || role == "admin" || role == "developer" || role == "viewer" || role == "billing"
}
func (s *server) organizationMembers(w http.ResponseWriter, r *http.Request) {
	org := r.PathValue("organization_id")
	if !uuidPattern.MatchString(org) {
		fail(w, 400, "invalid organization UUID")
		return
	}
	if !s.requireOrganization(w, r, org, 1, true) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if r.Method == "GET" {
		rows, e := s.db.QueryContext(ctx, "SELECT u.id::text,u.email,u.display_name,m.role,u.active FROM organization_members m JOIN platform_users u ON u.id=m.user_id WHERE m.organization_id=$1::uuid ORDER BY u.email LIMIT 200", org)
		if e != nil {
			fail(w, 503, "members unavailable")
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, email, name, role string
			var active bool
			if rows.Scan(&id, &email, &name, &role, &active) != nil {
				fail(w, 503, "members unavailable")
				return
			}
			items = append(items, map[string]any{"id": id, "email": email, "name": name, "role": role, "active": active})
		}
		if rows.Err() != nil {
			fail(w, 503, "members unavailable")
			return
		}
		respond(w, 200, items)
		return
	}
	if !s.requireOrganization(w, r, org, 3, false) {
		return
	}
	var in struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if r.Method != "DELETE" {
		if !decode(w, r, &in) {
			return
		}
		if !validOrgRole(in.Role) {
			fail(w, 400, "invalid organization role")
			return
		}
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "membership unavailable")
		return
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(736242821)"); e != nil {
		fail(w, 503, "permission lock unavailable")
		return
	}
	var locked string
	if tx.QueryRowContext(ctx, "SELECT id::text FROM organizations WHERE id=$1::uuid FOR UPDATE", org).Scan(&locked) != nil {
		fail(w, 404, "organization not found")
		return
	}
	a := actor(r)
	actingRole := "owner"
	if !a.Admin {
		if tx.QueryRowContext(ctx, "SELECT role FROM organization_members WHERE organization_id=$1::uuid AND user_id=$2::uuid", org, a.ID).Scan(&actingRole) != nil || roleRank(actingRole) < 3 {
			fail(w, 403, "membership permission denied")
			return
		}
	}
	uid := r.PathValue("user_id")
	if r.Method == "POST" {
		email, ok := platformEmail(in.Email)
		if !ok {
			fail(w, 400, "invalid email")
			return
		}
		e = tx.QueryRowContext(ctx, "SELECT id::text FROM platform_users WHERE email=$1 AND active AND email_verified", email).Scan(&uid)
		if e == sql.ErrNoRows {
			fail(w, 409, "Kullanıcı hesabı bulunamadı. Önce platform yöneticisi tarafından oluşturulmalıdır.")
			return
		}
		if e != nil {
			fail(w, 503, "user lookup failed")
			return
		}
	}
	if !uuidPattern.MatchString(uid) {
		fail(w, 400, "invalid member UUID")
		return
	}
	var previous string
	e = tx.QueryRowContext(ctx, "SELECT role FROM organization_members WHERE organization_id=$1::uuid AND user_id=$2::uuid", org, uid).Scan(&previous)
	if e != nil && e != sql.ErrNoRows {
		fail(w, 503, "membership unavailable")
		return
	}
	if r.Method != "POST" && e == sql.ErrNoRows {
		fail(w, 404, "member not found")
		return
	}
	if (previous == "owner" || in.Role == "owner") && actingRole != "owner" {
		fail(w, 403, "only owners can change owner membership")
		return
	}
	if previous == "owner" && (r.Method == "DELETE" || in.Role != "owner") {
		var count int
		if tx.QueryRowContext(ctx, "SELECT count(*) FROM organization_members m JOIN platform_users u ON u.id=m.user_id WHERE m.organization_id=$1::uuid AND m.role='owner' AND u.active", org).Scan(&count) != nil || count <= 1 {
			fail(w, 409, "organization must retain an active owner")
			return
		}
	}
	if r.Method == "DELETE" {
		_, e = tx.ExecContext(ctx, "DELETE FROM organization_members WHERE organization_id=$1::uuid AND user_id=$2::uuid", org, uid)
		if e == nil {
			_, e = tx.ExecContext(ctx, "DELETE FROM platform_tokens WHERE organization_id=$1::uuid AND user_id=$2::uuid", org, uid)
		}
	} else if r.Method == "POST" {
		_, e = tx.ExecContext(ctx, "INSERT INTO organization_members(organization_id,user_id,role) VALUES($1::uuid,$2::uuid,$3)", org, uid, in.Role)
	} else {
		_, e = tx.ExecContext(ctx, "UPDATE organization_members SET role=$3 WHERE organization_id=$1::uuid AND user_id=$2::uuid", org, uid, in.Role)
	}
	if e != nil {
		fail(w, 409, "membership update rejected")
		return
	}
	if tx.Commit() != nil {
		fail(w, 503, "membership persistence failed")
		return
	}
	respond(w, 200, map[string]string{"status": "updated", "user_id": uid})
}
