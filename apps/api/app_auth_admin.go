package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"
)

// appAuthUsers is a project-scoped admin inventory. Never returns password hashes.
func (s *server) appAuthUsers(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "invalid project id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var status string
	err := s.db.QueryRowContext(ctx, "SELECT status FROM projects WHERE id=$1::uuid", id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "project not found")
		return
	}
	if err != nil {
		fail(w, 500, "database error")
		return
	}
	if status != "ready" {
		fail(w, 409, "project is not ready")
		return
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id::text,email,created_at
 FROM app_auth_users WHERE project_id=$1::uuid ORDER BY created_at,id LIMIT 200`, id)
	if err != nil {
		fail(w, 500, "database error")
		return
	}
	defer rows.Close()
	type user struct {
		ID        string    `json:"id"`
		Email     string    `json:"email"`
		CreatedAt time.Time `json:"created_at"`
	}
	users := make([]user, 0)
	for rows.Next() {
		var u user
		if err := rows.Scan(&u.ID, &u.Email, &u.CreatedAt); err != nil {
			fail(w, 500, "database error")
			return
		}
		users = append(users, u)
	}
	if rows.Err() != nil {
		fail(w, 500, "database error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, 200, map[string]any{"project_id": id, "users": users, "limit": 200})
}

// appAuthRevokeUserSessions immediately invalidates all sessions for a user.
// It never deletes the account and requires the administrator API key.
func (s *server) appAuthRevokeUserSessions(w http.ResponseWriter, r *http.Request) {
	id, uid := r.PathValue("id"), r.PathValue("user_id")
	if !uuidPattern.MatchString(id) || !uuidPattern.MatchString(uid) {
		fail(w, 400, "invalid project or user id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var exists bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM app_auth_users WHERE id=$1::uuid AND project_id=$2::uuid)", uid, id).Scan(&exists)
	if err != nil {
		fail(w, 500, "database error")
		return
	}
	if !exists {
		fail(w, 404, "user not found")
		return
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		fail(w, 503, "session unavailable")
		return
	}
	defer tx.Rollback()
	var locked string
	if tx.QueryRowContext(ctx, "SELECT id::text FROM app_auth_users WHERE id=$1::uuid AND project_id=$2::uuid FOR UPDATE", uid, id).Scan(&locked) != nil {
		fail(w, 404, "user not found")
		return
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM app_auth_sessions WHERE user_id=$1::uuid`, uid)
	if err != nil {
		fail(w, 500, "database error")
		return
	}
	count, _ := result.RowsAffected()
	if tx.Commit() != nil {
		fail(w, 503, "revocation unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, 200, map[string]any{"project_id": id, "user_id": uid, "revoked_sessions": count})
}
func (s *server) appAuthDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, uid := r.PathValue("id"), r.PathValue("user_id")
	if !uuidPattern.MatchString(id) || !uuidPattern.MatchString(uid) {
		fail(w, 400, "invalid project or user id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	result, e := s.db.ExecContext(ctx, "DELETE FROM app_auth_users WHERE id=$1::uuid AND project_id=$2::uuid", uid, id)
	if e != nil {
		fail(w, 503, "user deletion unavailable")
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		fail(w, 404, "user not found")
		return
	}
	respond(w, 200, map[string]string{"status": "deleted"})
}
func (s *server) appAuthSessions(w http.ResponseWriter, r *http.Request) {
	id, uid := r.PathValue("id"), r.PathValue("user_id")
	if !uuidPattern.MatchString(id) || !uuidPattern.MatchString(uid) {
		fail(w, 400, "invalid project or user id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	rows, e := s.db.QueryContext(ctx, `SELECT ss.created_at,ss.expires_at FROM app_auth_sessions ss JOIN app_auth_users u ON u.id=ss.user_id WHERE u.id=$1::uuid AND u.project_id=$2::uuid AND ss.expires_at>now() ORDER BY ss.created_at DESC LIMIT 200`, uid, id)
	if e != nil {
		fail(w, 503, "sessions unavailable")
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var created, expires time.Time
		if rows.Scan(&created, &expires) != nil {
			fail(w, 503, "sessions unavailable")
			return
		}
		items = append(items, map[string]any{"created_at": created, "expires_at": expires})
	}
	if rows.Err() != nil {
		fail(w, 503, "sessions unavailable")
		return
	}
	respond(w, 200, map[string]any{"sessions": items})
}
