package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"time"
)

// IP mode is explicit and temporary. Never infer it from an untrusted Host header.
// Explicit HTTPS origins also use these internal, host-isolated listeners behind Tunnel.
func ipAccessOrigin(port string) string {
	key := map[string]string{"8081": "NBASE_STUDIO_ORIGIN", "8082": "NBASE_DATA_ORIGIN"}[port]
	if raw := os.Getenv(key); key != "" && raw != "" {
		u, err := url.Parse(raw)
		if err == nil && u.Scheme == "https" && validDomain(u.Host) && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && u.Host != rootDomain() {
			return raw
		}
		return ""
	}
	if os.Getenv("NBASE_IP_ACCESS") != "enabled" || os.Getenv("NBASE_INSECURE_HTTP") != "enabled" {
		return ""
	}
	u, e := url.Parse(os.Getenv("NBASE_PUBLIC_ORIGIN"))
	if e != nil || u.Scheme != "http" || net.ParseIP(u.Hostname()) == nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" {
		return ""
	}
	return "http://" + net.JoinHostPort(u.Hostname(), port)
}
func ipProjectURL(id string) string {
	if origin := ipAccessOrigin("8082"); origin != "" {
		return origin + "/p/" + id
	}
	return ""
}
func (s *server) serveIPStudio(w http.ResponseWriter, r *http.Request) {
	origin := ipAccessOrigin("8081")
	if origin == "" || !accessHostMatches(origin, r.Host) {
		fail(w, 404, "IP Studio access is disabled or host mismatch")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path == "/__nbase/boot.js" {
		b, _ := webFiles.ReadFile("web/studio-boot.js")
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(b)
		return
	}
	if r.URL.Path == "/__nbase/info" {
		respond(w, 200, map[string]any{"platform_url": consoleURL(), "sections": studioSections})
		return
	}
	id := ""
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if r.URL.Path == "/__nbase/open" && r.Method == "GET" {
		id = r.URL.Query().Get("project")
		if !uuidPattern.MatchString(id) {
			fail(w, 400, "project UUID required")
			return
		}
	} else if r.URL.Path == "/__nbase/session" && r.Method == "POST" {
		data, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 2048))
		if e != nil {
			fail(w, 400, "invalid ticket")
			return
		}
		var in struct {
			Ticket string `json:"ticket"`
		}
		if json.Unmarshal(data, &in) != nil || len(in.Ticket) != 64 {
			fail(w, 401, "invalid ticket")
			return
		}
		hash := sha256.Sum256([]byte(in.Ticket))
		if s.db.QueryRowContext(ctx, "SELECT project_id::text FROM studio_tickets WHERE token_hash=$1 AND hostname=$2 AND expires_at>now()", hash[:], r.Host).Scan(&id) != nil {
			fail(w, 401, "invalid ticket")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(data))
	} else {
		cookie, e := r.Cookie("nbase_studio")
		if e != nil || len(cookie.Value) != 64 {
			fail(w, 401, "open Studio from your project dashboard")
			return
		}
		hash := sha256.Sum256([]byte(cookie.Value))
		if s.db.QueryRowContext(ctx, "SELECT project_id::text FROM studio_sessions WHERE token_hash=$1 AND hostname=$2 AND expires_at>now()", hash[:], r.Host).Scan(&id) != nil {
			fail(w, 401, "Studio session expired")
			return
		}
	}
	s.serveStudioProject(w, r, id, r.Host)
}
func (s *server) serveIPData(w http.ResponseWriter, r *http.Request) {
	origin := ipAccessOrigin("8082")
	if origin == "" || !accessHostMatches(origin, r.Host) {
		fail(w, 404, "IP Data access disabled or host mismatch")
		return
	}
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 3)
	if len(parts) != 3 || parts[0] != "p" || !uuidPattern.MatchString(parts[1]) {
		fail(w, 404, "project API path required")
		return
	}
	id, path := parts[1], "/"+parts[2]
	allowed := false
	for _, prefix := range []string{"/auth/v1/", "/rest/v1/", "/storage/v1/", "/realtime/v1/", "/functions/v1/", "/graphql/v1"} {
		if strings.HasPrefix(path, strings.TrimSuffix(prefix, "/")+"/") || path == strings.TrimSuffix(prefix, "/") {
			allowed = true
		}
	}
	if !allowed || strings.Contains(path, "..") || strings.Contains(path, "\\") {
		fail(w, 404, "unknown project API")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	var ready bool
	e := s.db.QueryRowContext(ctx, `SELECT NOT o.suspended AND p.backend='supabase' FROM projects p JOIN organizations o ON o.id=p.organization_id WHERE p.id=$1::uuid`, id).Scan(&ready)
	cancel()
	if e != nil || !ready || !s.ipProjectAvailable(r.Context(), id) {
		fail(w, 503, "project unavailable")
		return
	}
	target := &url.URL{Scheme: "http", Host: "nbase-supa-" + strings.ReplaceAll(id, "-", "") + "-api-gw-1:8000"}
	proxy := &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(target)
		p.Out.URL.Path = path
		p.Out.URL.RawPath = ""
		stripCloudflareAccessHeaders(p.Out)
		for _, name := range []string{"Cookie", "X-API-Key", "X-Provisioner-Token", "X-Worker-Token", "X-CSRF-Token", "Forwarded", "X-Forwarded-Host", "X-Forwarded-For"} {
			p.Out.Header.Del(name)
		}
		// Preserve only caller-supplied apikey/Authorization; never inject admin credentials.
		p.Out.Header.Set("X-Forwarded-Proto", "http")
	}, Transport: s.ipProxyTransport(), ModifyResponse: func(resp *http.Response) error {
		// A project cannot overwrite same-IP platform session cookies.
		resp.Header.Del("Set-Cookie")
		resp.Header.Del("Clear-Site-Data")
		resp.Header.Set("X-Content-Type-Options", "nosniff")
		return nil
	}, ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
		fail(w, 503, "project gateway unavailable; refresh project health")
	}}
	proxy.ServeHTTP(w, r)
}
func (s *server) ipProxyTransport() http.RoundTripper {
	if s.supabaseTransport != nil {
		return s.supabaseTransport
	}
	return internalServiceTransport
}

func (s *server) ipProjectAvailable(parent context.Context, id string) bool {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	response, e := s.cloudRequest(ctx, id, "GET", "ip-access", nil)
	if e != nil {
		return false
	}
	defer response.Body.Close()
	var state struct {
		Allowed bool `json:"allowed"`
	}
	return response.StatusCode == 200 && json.NewDecoder(io.LimitReader(response.Body, 1024)).Decode(&state) == nil && state.Allowed
}

func accessHostMatches(origin, host string) bool {
	u, err := url.Parse(origin)
	return err == nil && u.Host == host
}
