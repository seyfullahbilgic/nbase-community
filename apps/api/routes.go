package main

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"os"
	"time"
)

// Phase 17: a stable project-scoped route, authenticated and localhost-bound.
// Phase 24 delegates to the validated dedicated per-project reverse proxy.
func (s *server) projectRoute(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "invalid project id")
		return
	}
	if r.URL.Query().Get("target") != "" {
		fail(w, 400, "custom targets are not supported")
		return
	}
	if r.URL.Path != "/apps/"+id+"/" {
		fail(w, 404, "unsupported app path")
		return
	}
	if r.URL.RawQuery != "" {
		fail(w, 400, "query parameters not supported")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	var status, runtime string
	err := s.db.QueryRowContext(ctx, "SELECT status,runtime FROM projects WHERE id=$1::uuid", id).Scan(&status, &runtime)
	if err == sql.ErrNoRows {
		fail(w, 404, "project not found")
		return
	}
	if err != nil {
		fail(w, 500, "database error")
		return
	}
	if status != "ready" || runtime != "docker" {
		fail(w, 409, "route requires ready Docker project")
		return
	}
	if os.Getenv("NBASE_CORE_BACKEND") == "enabled" && s.relayPreview(w, r, id) {
		return
	}
	token := os.Getenv("WORKER_TOKEN")
	if len(token) < 32 {
		fail(w, 503, "Docker worker disabled")
		return
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "http://docker-worker:8090/v1/apps/"+id+"/proxy/preview", nil)
	if err != nil {
		fail(w, 500, "gateway request failed")
		return
	}
	req.Header.Set("X-Worker-Token", token)
	resp, err := doWorkerRequest(req, 10 * time.Second)
	if err != nil {
		fail(w, 503, "Docker worker unavailable")
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	if err != nil || len(body) > 4096 {
		fail(w, 502, "invalid upstream response")
		return
	}
	if resp.StatusCode != 200 {
		fail(w, 502, "dedicated project proxy unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-nBase-Route", "dedicated-project-proxy")
	w.WriteHeader(200)
	_, _ = w.Write(body)

}

func (s *server) routeInfo(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "invalid project id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var status, runtime string
	err := s.db.QueryRowContext(ctx, "SELECT status,runtime FROM projects WHERE id=$1::uuid", id).Scan(&status, &runtime)
	if err == sql.ErrNoRows {
		fail(w, 404, "project not found")
		return
	}
	if err != nil {
		fail(w, 500, "database error")
		return
	}
	if status != "ready" || runtime != "docker" {
		fail(w, 409, "route requires a ready Docker project")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, 200, map[string]any{"project_id": id, "route": "/apps/" + id + "/", "method": "GET", "authentication": "X-API-Key", "exposure": "loopback-only", "upstream": "dedicated-project-reverse-proxy-via-worker-exec", "public": false})
}
