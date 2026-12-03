package main

import (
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

func (s *server) studioTicket(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	if a.ID == "" || a.Personal || len(a.SessionHash) == 0 {
		fail(w, 403, "interactive platform session required")
		return
	}
	var in struct {
		Section string `json:"section"`
	}
	if r.ContentLength > 0 && !decode(w, r, &in) {
		return
	}
	if _, ok := studioSections[in.Section]; !ok {
		fail(w, 400, "unknown Studio section")
		return
	}
	id := r.PathValue("id")
	if !s.canUseStudio(r.Context(), a, id) {
		fail(w, 403, "Studio requires project developer or administrator access")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	var hostname, studioURL string
	if origin := ipAccessOrigin("8081"); origin != "" {
		response, err := s.cloudRequest(ctx, id, "GET", "status", nil)
		if err != nil {
			fail(w, 503, "Studio ingress unavailable; refresh project health")
			return
		}
		if response.StatusCode != 200 {
			var problem struct {
				Code string `json:"code"`
			}
			json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&problem)
			response.Body.Close()
			switch problem.Code {
			case "not_deployed":
				respond(w, 409, map[string]string{"code": problem.Code, "error": "Studio açılmadan önce projeyi kurun. Proje ekranındaki Projeyi kur düğmesini kullanın."})
			case "state_missing", "state_unreadable":
				respond(w, 409, map[string]string{"code": problem.Code, "error": "Projenin state/anahtar kaydı erişilemiyor. Eski state bind mount'unu kontrol edin; yeni anahtar veya proje oluşturmayın."})
			case "metadata_repairable":
				respond(w, 409, map[string]string{"code": problem.Code, "error": "Proje metadata kaydı eksik. Mevcut projede Deploy işlemini tekrar çalıştırın; anahtarlar korunur."})
			default:
				fail(w, 503, "Studio bağlantısı hazırlanamadı. Proje durumunu ve provisioner erişimini kontrol edin.")
			}
			return
		}
		var readiness struct {
			Status          string `json:"status"`
			OperationStatus string `json:"operation_status"`
		}
		decodeErr := json.NewDecoder(io.LimitReader(response.Body, 32768)).Decode(&readiness)
		response.Body.Close()
		if decodeErr != nil {
			fail(w, 503, "Proje durumu okunamadı; durumu yenileyin.")
			return
		}
		if readiness.OperationStatus == "running" || readiness.Status == "provisioning" || readiness.Status == "stopped" || readiness.Status == "failed" || readiness.Status == "recovery_required" {
			respond(w, 409, map[string]string{"code": "project_not_ready", "error": "Studio için proje henüz hazır değil. Proje ekranından kurulum/başlatma işleminin tamamlanmasını bekleyin."})
			return
		}
		u, _ := url.Parse(origin)
		hostname = u.Host
		studioURL = origin + "/__nbase/open?project=" + id
	} else {
		if s.db.QueryRowContext(ctx, "SELECT hostname FROM platform_domains WHERE project_id=$1::uuid AND kind='studio' AND verified ORDER BY created_at LIMIT 1", id).Scan(&hostname) != nil {
			fail(w, 409, "Studio için IP erişimini etkinleştirin veya doğrulanmış bir Studio domain'i ekleyin")
			return
		}
		studioURL = "https://" + hostname + "/__nbase/open"
	}
	raw, e := randomAuthToken()
	if e != nil {
		fail(w, 503, "SSO ticket unavailable")
		return
	}
	h := sha256.Sum256([]byte(raw))
	if _, e = s.db.ExecContext(ctx, "INSERT INTO studio_tickets(token_hash,user_id,project_id,parent_session,hostname,expires_at) VALUES($1,$2::uuid,$3::uuid,$4,$5,now()+interval '60 seconds')", h[:], a.ID, id, a.SessionHash, hostname); e != nil {
		fail(w, 503, "SSO persistence failed")
		return
	}
	respond(w, 200, map[string]string{"url": studioURL + "#nbase_sso=" + raw + "&section=" + in.Section, "expires_in": "60", "note": "one-use fragment ticket; never logged in request URLs"})
}
func (s *server) canUseStudio(ctx context.Context, a platformActor, id string) bool {
	if a.Admin {
		return true
	}
	var org string
	if s.db.QueryRowContext(ctx, "SELECT organization_id::text FROM projects WHERE id=$1::uuid AND backend='supabase'", id).Scan(&org) != nil {
		return false
	}
	role, e := s.organizationRole(ctx, a, org)
	if e != nil || roleRank(role) < 2 {
		return false
	}
	role, e = s.projectRole(ctx, a, id, role)
	return e == nil && roleRank(role) >= 2
}
func studioHost(r *http.Request) string {
	host := strings.ToLower(r.Host)
	if h, _, e := net.SplitHostPort(host); e == nil {
		host = h
	}
	return strings.TrimSuffix(host, ".")
}
func (s *server) serveStudioHost(w http.ResponseWriter, r *http.Request) bool {
	host := studioHost(r)
	if host == rootDomain() || !validDomain(host) {
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var id string
	if s.db.QueryRowContext(ctx, "SELECT project_id::text FROM platform_domains WHERE hostname=$1 AND kind='studio' AND verified", host).Scan(&id) != nil {
		return false
	}
	s.serveStudioProject(w, r, id, host)
	return true
}
func (s *server) serveStudioProject(w http.ResponseWriter, r *http.Request, id, host string) bool {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	w.Header().Set("Content-Security-Policy", studioFramePolicy())
	if r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" {
		origin := r.Header.Get("Origin")
		if origin != "" && origin != "https://"+host && !(os.Getenv("NBASE_INSECURE_HTTP") == "enabled" && origin == "http://"+host) {
			fail(w, 403, "invalid Studio origin")
			return true
		}
	}
	name, contentType := "", ""
	switch r.URL.Path {
	case "/__nbase/embed.css":
		name, contentType = "web/studio-embed.css", "text/css; charset=utf-8"
	case "/__nbase/embed.js":
		name, contentType = "web/studio-embed.js", "text/javascript; charset=utf-8"
	case "/__nbase/brand.css":
		name, contentType = "web/brand.css", "text/css; charset=utf-8"
	case "/img/supabase-logo.svg", "/__nbase/brand/nbase-wordmark.png":
		name, contentType = "web/brand/nbase-wordmark.png", "image/png"
	case "/__nbase/brand/nbase-symbol.png":
		name, contentType = "web/brand/nbase-symbol.png", "image/png"
	}
	if name != "" {
		b, _ := webFiles.ReadFile(name)
		w.Header().Set("Content-Type", contentType)
		if strings.HasPrefix(name, "web/brand/") {
			w.Header().Set("Cache-Control", "public, max-age=86400")
		}
		w.Write(b)
		return true
	}
	if r.URL.Path == "/__nbase/boot.js" {
		b, _ := webFiles.ReadFile("web/studio-boot.js")
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(b)
		return true
	}
	if r.URL.Path == "/__nbase/open" {
		serveStudioBootstrap(w, r)
		return true
	}
	if r.URL.Path == "/__nbase/info" {
		respond(w, 200, map[string]any{"platform_url": consoleURL(), "sections": studioSections})
		return true
	}
	if r.URL.Path == "/__nbase/session" {
		if r.Method != "POST" {
			fail(w, 405, "POST required")
			return true
		}
		origin := r.Header.Get("Origin")
		if origin != "" && origin != "https://"+host && !(os.Getenv("NBASE_INSECURE_HTTP") == "enabled" && origin == "http://"+host) {
			fail(w, 403, "invalid Studio origin")
			return true
		}
		var in struct {
			Ticket string `json:"ticket"`
			Embed  bool   `json:"embed"`
			Theme  string `json:"theme"`
		}
		if !decode(w, r, &in) {
			return true
		}
		if len(in.Ticket) != 64 {
			fail(w, 401, "invalid ticket")
			return true
		}
		h := sha256.Sum256([]byte(in.Ticket))
		tx, e := s.db.BeginTx(ctx, nil)
		if e != nil {
			fail(w, 503, "Studio login unavailable")
			return true
		}
		defer tx.Rollback()
		var uid, email string
		var parent []byte
		var admin bool
		e = tx.QueryRowContext(ctx, `DELETE FROM studio_tickets t USING platform_users u,platform_sessions ss WHERE t.token_hash=$1 AND t.project_id=$2::uuid AND t.hostname=$3 AND t.expires_at>now() AND u.id=t.user_id AND u.active AND ss.token_hash=t.parent_session AND ss.expires_at>now() AND (u.mfa_secret IS NULL OR ss.mfa_verified) RETURNING t.user_id::text,u.email,u.site_admin,t.parent_session`, h[:], id, host).Scan(&uid, &email, &admin, &parent)
		if e != nil || !s.canUseStudio(ctx, platformActor{ID: uid, Email: email, Admin: admin}, id) {
			fail(w, 401, "invalid, used or unauthorized ticket")
			return true
		}
		token, e := randomAuthToken()
		if e != nil {
			fail(w, 503, "Studio session unavailable")
			return true
		}
		sessionHash := sha256.Sum256([]byte(token))
		if _, e = tx.ExecContext(ctx, "INSERT INTO studio_sessions(token_hash,user_id,project_id,parent_session,hostname,expires_at) VALUES($1,$2::uuid,$3::uuid,$4,$5,now()+interval '1 hour')", sessionHash[:], uid, id, parent, host); e != nil || tx.Commit() != nil {
			fail(w, 503, "Studio session persistence failed")
			return true
		}
		http.SetCookie(w, &http.Cookie{Name: "nbase_studio", Value: token, Path: "/", MaxAge: 3600, HttpOnly: true, Secure: os.Getenv("NBASE_INSECURE_HTTP") != "enabled", SameSite: http.SameSiteStrictMode})
		embedValue := "0"
		if in.Embed {
			embedValue = "1"
		}
		http.SetCookie(w, &http.Cookie{Name: "nbase_studio_embed", Value: embedValue, Path: "/", MaxAge: 3600, HttpOnly: true, Secure: os.Getenv("NBASE_INSECURE_HTTP") != "enabled", SameSite: http.SameSiteStrictMode})
		respond(w, 200, map[string]string{"status": "authenticated"})
		return true
	}
	cookie, e := r.Cookie("nbase_studio")
	if e != nil || len(cookie.Value) != 64 {
		serveStudioBootstrap(w, r)
		return true
	}
	digest := sha256.Sum256([]byte(cookie.Value))
	var a platformActor
	e = s.db.QueryRowContext(ctx, `SELECT u.id::text,u.email,u.site_admin FROM studio_sessions st JOIN platform_users u ON u.id=st.user_id JOIN platform_sessions ss ON ss.token_hash=st.parent_session WHERE st.token_hash=$1 AND st.project_id=$2::uuid AND st.hostname=$3 AND st.expires_at>now() AND ss.expires_at>now() AND u.active AND (u.mfa_secret IS NULL OR ss.mfa_verified)`, digest[:], id, host).Scan(&a.ID, &a.Email, &a.Admin)
	if e != nil || !s.canUseStudio(ctx, a, id) {
		fail(w, 403, "Studio session expired or permission revoked")
		return true
	}
	if ipAccessOrigin("8081") != "" && !s.ipProjectAvailable(ctx, id) {
		fail(w, 503, "project in maintenance or unavailable")
		return true
	}
	resp, e := s.cloudRequest(ctx, id, "GET", "studio-credentials", nil)
	if e != nil {
		fail(w, 503, "Studio backend unavailable")
		return true
	}
	var credentials struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	e = json.NewDecoder(io.LimitReader(resp.Body, 2048)).Decode(&credentials)
	resp.Body.Close()
	if e != nil || resp.StatusCode != 200 || credentials.Username == "" || credentials.Password == "" {
		fail(w, 503, "Studio credentials unavailable")
		return true
	}
	target := &url.URL{Scheme: "http", Host: "nbase-supa-" + strings.ReplaceAll(id, "-", "") + "-api-gw-1:8000"}
	proxy := &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(target)
		p.Out.Host = host
		isolateStudioCookies(p.Out, r)
		for _, name := range []string{"X-API-Key", "X-Provisioner-Token", "X-Worker-Token", "X-CSRF-Token", "Forwarded", "X-Forwarded-Host", "X-Forwarded-For"} {
			p.Out.Header.Del(name)
		}
		p.Out.Header.Set("X-Forwarded-Host", host)
		proto := "https"
		if ipAccessOrigin("8081") != "" && strings.Contains(host, ":") {
			proto = "http"
		}
		p.Out.Header.Set("X-Forwarded-Proto", proto)
		// HTML decoration needs plain text; immutable Next assets can retain
		// the browser's negotiated compression without changing their bytes.
		if !studioStaticAsset(r) {
			p.Out.Header.Set("Accept-Encoding", "identity")
		}
		p.Out.SetBasicAuth(credentials.Username, credentials.Password)
	}, Transport: s.ipProxyTransport(), ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) { fail(w, 503, "Studio gateway unavailable") }, ModifyResponse: func(resp *http.Response) error {
		// Replace the IP listener's default no-store rather than appending a
		// second, contradictory Cache-Control header to the response.
		w.Header().Del("Cache-Control")
		studioCachePolicy(resp, r)
		protectPlatformCookies(resp)
		resp.Header.Del("X-Frame-Options")
		resp.Header.Set("Content-Security-Policy", mergeStudioPolicy(resp.Header.Get("Content-Security-Policy")))
		return decorateStudioResponse(resp, r)
	}}
	w.Header().Set("Content-Security-Policy", studioFramePolicy())
	proxy.ServeHTTP(w, r.WithContext(ctx))
	return true
}
func serveStudioBootstrap(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		fail(w, 401, "Studio login required")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	io.WriteString(w, `<!doctype html><html lang="tr"><meta charset="utf-8"><title>nBase Studio</title><body><p id="status">Studio oturumu açılıyor…</p><a id="platform" hidden>nBase paneline dön</a><script src="/__nbase/boot.js" defer></script></body></html>`)
}

func studioFramePolicy() string {
	origin := strings.TrimRight(os.Getenv("NBASE_PUBLIC_ORIGIN"), "/")
	parsed, e := url.Parse(origin)
	ancestor := "'none'"
	if e == nil && (parsed.Scheme == "https" || parsed.Scheme == "http" && ipAccessOrigin("8081") != "") && parsed.Host != "" && parsed.User == nil && parsed.RawQuery == "" && parsed.Fragment == "" && parsed.Path == "" && !strings.ContainsAny(origin, "; \r\n'\"") {
		ancestor = origin
	}
	return "frame-ancestors " + ancestor + "; object-src 'none'; base-uri 'self'"
}

// Preserve upstream script/style restrictions when allowing only our platform to embed Studio.
func mergeStudioPolicy(upstream string) string {
	directives := []string{}
	present := map[string]bool{}
	for _, raw := range strings.Split(upstream, ";") {
		directive := strings.TrimSpace(raw)
		fields := strings.Fields(directive)
		if len(fields) == 0 {
			continue
		}
		name := strings.ToLower(fields[0])
		if name == "frame-ancestors" {
			continue
		}
		present[name] = true
		directives = append(directives, directive)
	}
	for _, raw := range strings.Split(studioFramePolicy(), ";") {
		directive := strings.TrimSpace(raw)
		fields := strings.Fields(directive)
		if len(fields) > 0 && !present[fields[0]] {
			directives = append(directives, directive)
		}
	}
	return strings.Join(directives, "; ")
}
