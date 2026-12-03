package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"
)

// Project-scoped credentials; public signup remains disabled.
func (s *server) appAuthRegister(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "invalid project id")
		return
	}
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	addr, err := mail.ParseAddress(in.Email)
	if err != nil || addr.Address != in.Email || len(in.Email) > 254 || len(in.Password) < 12 || len(in.Password) > 72 {
		fail(w, 400, "invalid email or password (12-72 bytes)")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var ready bool
	err = s.db.QueryRowContext(ctx, "SELECT status='ready' AND backend='core' FROM projects WHERE id=$1::uuid", id).Scan(&ready)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "project not found")
		return
	}
	if err != nil {
		fail(w, 500, "database error")
		return
	}
	if !ready {
		fail(w, 409, "project is not ready")
		return
	}
	var uid string
	err = s.db.QueryRowContext(ctx, `INSERT INTO app_auth_users(project_id,email,password_hash)
 VALUES($1::uuid,$2,crypt($3,gen_salt('bf',12))) RETURNING id::text`, id, in.Email, in.Password).Scan(&uid)
	if err != nil {
		fail(w, 409, "account could not be created")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, 201, map[string]string{"id": uid, "email": in.Email, "project_id": id})
}
func (s *server) appAuthLogin(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "invalid project id")
		return
	}
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if len(in.Email) > 254 || len(in.Password) < 12 || len(in.Password) > 72 {
		fail(w, 401, "invalid credentials")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		fail(w, 503, "session unavailable")
		return
	}
	defer tx.Rollback()
	var uid string
	err = tx.QueryRowContext(ctx, `SELECT u.id::text FROM app_auth_users u JOIN projects p ON p.id=u.project_id WHERE u.project_id=$1::uuid AND p.status='ready' AND p.backend='core' AND u.email=$2 AND u.password_hash=crypt($3,u.password_hash) FOR UPDATE OF u`, id, in.Email, in.Password).Scan(&uid)
	if err != nil {
		fail(w, 401, "invalid credentials")
		return
	}
	pair, err := issueAuthPair(ctx, tx, id, uid)
	if err != nil {
		fail(w, 503, "session unavailable")
		return
	}
	if tx.Commit() != nil {
		fail(w, 503, "session unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, 200, pair)
}
func (s *server) appAuthMe(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "invalid project id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	c, err := s.authenticate(ctx, id, bearerToken(r))
	if err != nil {
		fail(w, 401, "unauthorized")
		return
	}
	var email string
	if s.db.QueryRowContext(ctx, "SELECT email FROM app_auth_users WHERE id=$1::uuid AND project_id=$2::uuid", c.Subject, id).Scan(&email) != nil {
		fail(w, 401, "unauthorized")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, 200, map[string]string{"id": c.Subject, "email": email, "project_id": id})
}
func (s *server) appAuthLogout(w http.ResponseWriter, r *http.Request) { s.logoutSessions(w, r, false) }
