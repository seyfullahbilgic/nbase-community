package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func (s *server) registerSupabaseRoutes(mux *http.ServeMux) {
	if os.Getenv("NBASE_SUPABASE_STACKS") != "enabled" {
		return
	}
	mux.HandleFunc("GET /v1/projects/{id}/supabase", s.authorize(s.supabaseStack))
	for _, action := range []string{"deploy", "start", "stop", "restart", "credentials"} {
		mux.HandleFunc("POST /v1/projects/{id}/supabase/"+action, s.authorize(s.supabaseStack))
	}
	mux.HandleFunc("GET /v1/projects/{id}/supabase/connection", s.authorize(s.supabaseStack))
}
func (s *server) supabaseStack(w http.ResponseWriter, r *http.Request) {
	id := strings.ToLower(r.PathValue("id"))
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "invalid project UUID")
		return
	}
	action := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	if action == "supabase" {
		action = "status"
	}
	if action != "status" && action != "connection" && action != "deploy" && action != "start" && action != "stop" && action != "restart" && action != "credentials" {
		fail(w, 404, "unknown action")
		return
	}
	token := os.Getenv("NBASE_PROVISIONER_TOKEN")
	if len(token) < 32 {
		fail(w, 503, "Supabase provisioner disabled")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	var backend, runtime string
	e := s.db.QueryRowContext(ctx, "SELECT backend,runtime FROM projects WHERE id=$1::uuid", id).Scan(&backend, &runtime)
	if e == sql.ErrNoRows {
		fail(w, 404, "project not found")
		return
	}
	if e != nil {
		fail(w, 503, "project lookup failed")
		return
	}
	if backend != "supabase" || runtime != "docker" {
		fail(w, 409, "Supabase Docker project required; Core projects are preserved")
		return
	}
	var body io.Reader
	if action == "credentials" {
		var in struct {
			Reveal bool `json:"reveal"`
		}
		if !decode(w, r, &in) {
			return
		}
		if !in.Reveal {
			fail(w, 400, "explicit reveal:true required")
			return
		}
		body = strings.NewReader(`{"reveal":true}`)
	}
	if action == "deploy" {
		var input struct {
			PublicURL string `json:"public_url"`
			SiteURL   string `json:"site_url"`
			HTTPPort  int    `json:"http_port"`
		}
		if !decode(w, r, &input) {
			return
		}

		if !actor(r).Admin {
			if input.HTTPPort != 0 {
				fail(w, 400, "host port selection is restricted to the host operator")
				return
			}
			if input.PublicURL != "" && input.PublicURL != ipProjectURL(id) {
				u, parseErr := url.Parse(input.PublicURL)
				var verified bool
				if parseErr != nil || u == nil || s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM platform_domains WHERE project_id=$1::uuid AND hostname=$2 AND kind='api' AND verified)", id, u.Hostname()).Scan(&verified) != nil || !verified {
					fail(w, 400, "public_url must use a verified project API domain")
					return
				}
			}
		}
		if input.PublicURL == "" && ipProjectURL(id) == "" {
			var hostname string
			if s.db.QueryRowContext(ctx, "SELECT hostname FROM platform_domains WHERE project_id=$1::uuid AND kind='api' AND verified ORDER BY created_at LIMIT 1", id).Scan(&hostname) == nil {
				input.PublicURL = "https://" + hostname
			}
		}
		policy, e := s.projectResourcePolicy(ctx, id)
		if e != nil {
			fail(w, 503, "resource policy unavailable")
			return
		}
		b, _ := json.Marshal(map[string]any{"public_url": input.PublicURL, "site_url": input.SiteURL, "http_port": input.HTTPPort, "memory_mb": policy.MemoryMB, "cpu_millicores": policy.CPUMillicores})
		body = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, r.Method, "http://supabase-provisioner:8092/v1/stacks/"+id+"/"+action, body)
	if e != nil {
		fail(w, 503, "provisioner request unavailable")
		return
	}
	req.Header.Set("X-Provisioner-Token", token)
	req.Header.Set("Content-Type", "application/json")
	transport := s.supabaseTransport
	if transport == nil {
		transport = internalServiceTransport
	}
	client := &http.Client{Transport: transport, Timeout: 23 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		fail(w, 503, "Supabase provisioner unavailable")
		return
	}
	defer resp.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(resp.Body, 32769))
	if e != nil || len(raw) > 32768 || !json.Valid(raw) {
		fail(w, 502, "invalid provisioner response")
		return
	}
	if resp.StatusCode == 200 && action == "status" {
		s.recordCloudState(ctx, id, raw)
		if os.Getenv("NBASE_EDGE_ENABLED") == "enabled" {
			if e = s.syncProjectDomains(ctx, id); e != nil { /* status remains actual project readiness; edge status is reported separately */
			}
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 500 {
		fail(w, 502, "provisioner failed; inspect its project status")
		return
	}
	if resp.StatusCode == 200 && action == "connection" && ipProjectURL(id) != "" {
		var connection map[string]any
		if json.Unmarshal(raw, &connection) == nil {
			connection["url"] = ipProjectURL(id)
			raw, _ = json.Marshal(connection)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	w.Write(raw)
}
