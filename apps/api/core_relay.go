package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

func relayHost(id string) string {
	return "nbase_relay_" + strings.ReplaceAll(strings.ToLower(id), "-", "") + ":8091"
}
func (s *server) configureRelay(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "invalid project id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var ready bool
	if s.db.QueryRowContext(ctx, "SELECT status='ready' AND runtime='docker' FROM projects WHERE id=$1::uuid", id).Scan(&ready) != nil {
		fail(w, 404, "project not found")
		return
	}
	if !ready {
		fail(w, 409, "ready Docker project required")
		return
	}
	if r.Method == "PUT" {
		var in struct {
			Token string `json:"token"`
		}
		if !decode(w, r, &in) {
			return
		}
		if len(in.Token) < 32 || len(in.Token) > 256 || strings.ContainsAny(in.Token, "\r\n") {
			fail(w, 400, "relay token must be 32-256 characters without newlines")
			return
		}
		encrypted, e := sealCredential(id, in.Token)
		if e != nil {
			fail(w, 503, "core key unavailable")
			return
		}
		if _, e = s.db.ExecContext(ctx, "INSERT INTO project_relays(project_id,encrypted_token) VALUES($1::uuid,$2) ON CONFLICT(project_id) DO UPDATE SET encrypted_token=excluded.encrypted_token,updated_at=now()", id, encrypted); e != nil {
			fail(w, 503, "relay configuration unavailable")
			return
		}
	}
	if r.Method == "DELETE" {
		if _, e := s.db.ExecContext(ctx, "DELETE FROM project_relays WHERE project_id=$1::uuid", id); e != nil {
			fail(w, 503, "relay configuration unavailable")
			return
		}
		respond(w, 200, map[string]string{"status": "disabled", "route": "legacy-worker"})
		return
	}
	var enabled bool
	if s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM project_relays WHERE project_id=$1::uuid)", id).Scan(&enabled) != nil {
		fail(w, 503, "relay configuration unavailable")
		return
	}
	respond(w, 200, map[string]any{"enabled": enabled, "host": relayHost(id), "route": "/apps/" + id + "/", "fallback": "legacy-worker only when relay is disabled"})
}

// A configured relay fails closed. No worker fallback after a relay error.
func (s *server) relayPreview(w http.ResponseWriter, r *http.Request, id string) bool {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	var encrypted []byte
	e := s.db.QueryRowContext(ctx, "SELECT encrypted_token FROM project_relays WHERE project_id=$1::uuid", id).Scan(&encrypted)
	if errors.Is(e, sql.ErrNoRows) {
		return false
	}
	if e != nil {
		fail(w, 503, "relay configuration unavailable")
		return true
	}
	token, e := openCredential(id, encrypted)
	if e != nil {
		fail(w, 503, "relay credential unavailable")
		return true
	}
	req, e := http.NewRequestWithContext(ctx, "GET", "http://"+relayHost(id)+"/", nil)
	if e != nil {
		fail(w, 503, "relay unavailable")
		return true
	}
	req.Header.Set("X-Nbase-Relay-Token", token)
	transport := s.relayTransport
	if transport == nil {
		transport = &http.Transport{Proxy: nil, DisableKeepAlives: true, ResponseHeaderTimeout: 4 * time.Second}
	}
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		fail(w, 503, "relay unavailable")
		return true
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		fail(w, 502, "relay rejected request")
		return true
	}
	body, e := io.ReadAll(io.LimitReader(resp.Body, 4097))
	if e != nil || len(body) > 4096 {
		fail(w, 502, "invalid relay response")
		return true
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Nbase-Route", "project-socket-relay")
	w.WriteHeader(200)
	w.Write(body)
	return true
}
