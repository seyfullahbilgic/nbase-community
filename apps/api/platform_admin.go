package main

import (
	"context"
	"net/http"
	"time"
)

func (s *server) platformUsers(w http.ResponseWriter, r *http.Request) {
	if !actor(r).Admin {
		fail(w, 403, "platform administrator required")
		return
	}
	if r.Method == "POST" {
		s.createPlatformUser(w, r, false, false)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if r.Method == "GET" {
		rows, e := s.db.QueryContext(ctx, "SELECT id::text,email,display_name,site_admin,active,email_verified,mfa_secret IS NOT NULL,created_at FROM platform_users ORDER BY created_at DESC LIMIT 200")
		if e != nil {
			fail(w, 503, "users unavailable")
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, email, name string
			var admin, active, verified, mfa bool
			var created time.Time
			if rows.Scan(&id, &email, &name, &admin, &active, &verified, &mfa, &created) != nil {
				fail(w, 503, "users unavailable")
				return
			}
			items = append(items, map[string]any{"id": id, "email": email, "name": name, "site_admin": admin, "active": active, "email_verified": verified, "mfa_enabled": mfa, "created_at": created})
		}
		if rows.Err() != nil {
			fail(w, 503, "users unavailable")
			return
		}
		respond(w, 200, items)
		return
	}
	uid := r.PathValue("user_id")
	if !uuidPattern.MatchString(uid) {
		fail(w, 400, "invalid user UUID")
		return
	}
	var in struct {
		Active   *bool  `json:"active"`
		Admin    *bool  `json:"site_admin"`
		ResetMFA bool   `json:"reset_mfa"`
		Confirm  string `json:"confirm_user_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.ResetMFA && in.Confirm != uid {
		fail(w, 400, "exact user UUID required for MFA reset")
		return
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "user update unavailable")
		return
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(736242821)"); e != nil {
		fail(w, 503, "permission lock unavailable")
		return
	}
	var active, admin bool
	if tx.QueryRowContext(ctx, "SELECT active,site_admin FROM platform_users WHERE id=$1::uuid FOR UPDATE", uid).Scan(&active, &admin) != nil {
		fail(w, 404, "user not found")
		return
	}
	nextActive, nextAdmin := active, admin
	if in.Active != nil {
		nextActive = *in.Active
	}
	if in.Admin != nil {
		nextAdmin = *in.Admin
	}
	if active && admin && (!nextActive || !nextAdmin) {
		var count int
		if tx.QueryRowContext(ctx, "SELECT count(*) FROM platform_users WHERE active AND site_admin").Scan(&count) != nil || count <= 1 {
			fail(w, 409, "platform must retain an active administrator")
			return
		}
	}
	if active && !nextActive {
		var soleOwner bool
		if tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM organization_members m WHERE m.user_id=$1::uuid AND m.role='owner' AND NOT EXISTS(SELECT 1 FROM organization_members other JOIN platform_users u ON u.id=other.user_id WHERE other.organization_id=m.organization_id AND other.role='owner' AND other.user_id<>m.user_id AND u.active))`, uid).Scan(&soleOwner) != nil || soleOwner {
			fail(w, 409, "transfer all sole-owned organizations before disabling this user")
			return
		}
	}
	if _, e = tx.ExecContext(ctx, "UPDATE platform_users SET active=$2,site_admin=$3 WHERE id=$1::uuid", uid, nextActive, nextAdmin); e != nil {
		fail(w, 503, "user persistence failed")
		return
	}
	if !nextActive || in.ResetMFA || admin != nextAdmin {
		for _, table := range []string{"platform_sessions", "platform_tokens"} {
			if _, e = tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE user_id=$1::uuid", uid); e != nil {
				fail(w, 503, "session revocation failed")
				return
			}
		}
	}
	if in.ResetMFA {
		if _, e = tx.ExecContext(ctx, "UPDATE platform_users SET mfa_secret=NULL,mfa_pending=NULL,mfa_last_counter=-1 WHERE id=$1::uuid", uid); e != nil {
			fail(w, 503, "MFA reset failed")
			return
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM platform_recovery_codes WHERE user_id=$1::uuid", uid); e != nil {
			fail(w, 503, "MFA recovery revocation failed")
			return
		}
	}
	if tx.Commit() != nil {
		fail(w, 503, "user persistence failed")
		return
	}
	respond(w, 200, map[string]any{"status": "updated", "id": uid, "active": nextActive, "site_admin": nextAdmin})
}
