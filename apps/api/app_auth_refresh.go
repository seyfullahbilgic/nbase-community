package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"time"
)

func (s *server) appAuthRefresh(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "invalid project id")
		return
	}
	var in struct {
		RefreshToken string `json:"refresh_token"`
	}
	if !decode(w, r, &in) {
		return
	}
	raw, e := hex.DecodeString(in.RefreshToken)
	if e != nil || len(raw) != 32 {
		fail(w, 401, "invalid refresh token")
		return
	}
	h := sha256.Sum256([]byte(in.RefreshToken))
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "session unavailable")
		return
	}
	defer tx.Rollback()
	var uid string
	// Serialize issuance and revocation on the user row before touching sessions.
	e = tx.QueryRowContext(ctx, `SELECT u.id::text FROM app_auth_users u JOIN projects p ON p.id=u.project_id WHERE u.project_id=$2::uuid AND p.status='ready' AND u.id=(SELECT user_id FROM app_auth_refresh_tokens WHERE token_hash=$1) FOR UPDATE OF u`, h[:], id).Scan(&uid)
	if e != nil {
		fail(w, 401, "invalid refresh token")
		return
	}
	var old []byte
	e = tx.QueryRowContext(ctx, `DELETE FROM app_auth_refresh_tokens WHERE token_hash=$1 AND user_id=$2::uuid AND expires_at>now() RETURNING session_hash`, h[:], uid).Scan(&old)
	if e != nil {
		fail(w, 401, "invalid refresh token")
		return
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM app_auth_sessions WHERE token_hash=$1", old); e != nil {
		fail(w, 503, "session unavailable")
		return
	}
	pair, e := issueAuthPair(ctx, tx, id, uid)
	if e != nil {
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
func (s *server) appAuthLogoutAll(w http.ResponseWriter, r *http.Request) {
	s.logoutSessions(w, r, true)
}
func (s *server) logoutSessions(w http.ResponseWriter, r *http.Request, all bool) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "invalid project id")
		return
	}
	token := bearerToken(r)
	c, e := verifyAuthToken(token, id)
	if e != nil {
		fail(w, 401, "unauthorized")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "session unavailable")
		return
	}
	defer tx.Rollback()
	var uid string
	if tx.QueryRowContext(ctx, "SELECT id::text FROM app_auth_users WHERE id=$1::uuid AND project_id=$2::uuid FOR UPDATE", c.Subject, id).Scan(&uid) != nil {
		fail(w, 401, "unauthorized")
		return
	}
	h := sha256.Sum256([]byte(token))
	var exists bool
	if tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM app_auth_sessions WHERE token_hash=$1 AND user_id=$2::uuid AND expires_at>now())", h[:], uid).Scan(&exists) != nil || !exists {
		fail(w, 401, "unauthorized")
		return
	}
	q := "DELETE FROM app_auth_sessions WHERE token_hash=$1"
	var arg any = h[:]
	if all {
		q = "DELETE FROM app_auth_sessions WHERE user_id=$1::uuid"
		arg = uid
	}
	if _, e = tx.ExecContext(ctx, q, arg); e != nil {
		fail(w, 503, "session unavailable")
		return
	}
	if tx.Commit() != nil {
		fail(w, 503, "session unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, 200, map[string]string{"status": "signed_out"})
}
