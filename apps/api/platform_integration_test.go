package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

type testPlatformSession struct {
	cookie *http.Cookie
	csrf   string
}

func TestCloudPlatformIntegration(t *testing.T) {
	dsn := os.Getenv("NBASE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	t.Setenv("NBASE_PLATFORM_ENABLED", "enabled")
	t.Setenv("NBASE_PLATFORM_SIGNUP", "disabled")
	t.Setenv("NBASE_CORE_KEY", strings.Repeat("ab", 32))
	t.Setenv("NBASE_SUPABASE_STACKS", "enabled")
	t.Setenv("NBASE_INSECURE_HTTP", "enabled")
	db, e := sql.Open("pgx", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if e = migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	s := &server{db: db, key: strings.Repeat("k", 32)}
	h := s.handler()
	call := func(method, path string, body any, session testPlatformSession, root bool, pat string, want int) any {
		t.Helper()
		buf, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, strings.NewReader(string(buf)))
		req.Header.Set("Content-Type", "application/json")
		if root {
			req.Header.Set("X-API-Key", s.key)
		}
		if session.cookie != nil {
			req.AddCookie(session.cookie)
			req.Header.Set("X-CSRF-Token", session.csrf)
		}
		if pat != "" {
			req.Header.Set("Authorization", "Bearer "+pat)
		}
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		var out any
		json.Unmarshal(res.Body.Bytes(), &out)
		if res.Code != want {
			var msg any
			if m, ok := out.(map[string]any); ok {
				msg = m["error"]
			}
			t.Fatalf("%s %s status %d expected %d: %v", method, path, res.Code, want, msg)
		}
		return out
	}
	login := func(email, password, code string, want int) testPlatformSession {
		t.Helper()
		b, _ := json.Marshal(map[string]string{"email": email, "password": password, "code": code})
		r := httptest.NewRequest("POST", "/v1/platform/login", strings.NewReader(string(b)))
		r.RemoteAddr = "203.0.113.7:1234"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("login status %d want %d", w.Code, want)
		}
		if want != 200 {
			return testPlatformSession{}
		}
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		cookies := w.Result().Cookies()
		if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
			t.Fatal("unsafe session cookie")
		}
		return testPlatformSession{cookies[0], out["csrf_token"].(string)}
	}
	password := "platform-test-password-123"
	empty := testPlatformSession{}
	rootUser := call("POST", "/v1/platform/bootstrap", map[string]string{"email": "root@cloud.test", "password": password, "name": "Root"}, empty, true, "", 201).(map[string]any)
	call("POST", "/v1/platform/bootstrap", map[string]string{"email": "other@cloud.test", "password": password}, empty, true, "", 409)
	rootSession := login("root@cloud.test", password, "", 200)
	orgRoot := call("POST", "/v1/organizations", map[string]string{"name": "Cloud Root"}, rootSession, false, "", 201).(map[string]any)["id"].(string)
	addMember := func(org, email, role string, by testPlatformSession) string {
		t.Helper()
		created := call("POST", "/v1/admin/users", map[string]string{"email": email, "password": password, "name": email}, rootSession, false, "", 201).(map[string]any)
		call("POST", "/v1/organizations/"+org+"/members", map[string]string{"email": email, "role": role}, by, false, "", 200)
		return created["id"].(string)
	}
	aliceID := addMember(orgRoot, "alice@cloud.test", "developer", rootSession)
	_ = aliceID
	bobID := addMember(orgRoot, "bob@cloud.test", "developer", rootSession)
	alice := login("alice@cloud.test", password, "", 200)
	if call("GET", "/v1/platform/me", nil, alice, false, "", 200).(map[string]any)["mfa_enabled"] != false {
		t.Fatal("unprotected account did not expose its MFA setup state")
	}
	bob := login("bob@cloud.test", password, "", 200)
	orgA := call("POST", "/v1/organizations", map[string]string{"name": "Alice Cloud"}, alice, false, "", 201).(map[string]any)["id"].(string)
	orgB := call("POST", "/v1/organizations", map[string]string{"name": "Bob Cloud"}, bob, false, "", 201).(map[string]any)["id"].(string)
	createProject := func(org, name string, session testPlatformSession, want int) any {
		return call("POST", "/v1/projects", map[string]string{"organization_id": org, "name": name, "runtime": "docker", "backend": "supabase"}, session, false, "", want)
	}
	p := createProject(orgA, "Alice Project", alice, 201).(map[string]any)["id"].(string)
	q := createProject(orgB, "Bob Project", bob, 201).(map[string]any)["id"].(string)
	call("GET", "/v1/projects/"+q+"/supabase", nil, alice, false, "", 404)
	call("GET", "/v1/projects?organization_id="+orgB, nil, alice, false, "", 403)
	orgs := call("GET", "/v1/organizations", nil, alice, false, "", 200).([]any)
	for _, v := range orgs {
		if v.(map[string]any)["id"] == orgB {
			t.Fatal("cross-organization inventory leak")
		}
	}
	missingCSRF := alice
	missingCSRF.csrf = ""
	call("POST", "/v1/projects", map[string]string{"organization_id": orgA, "name": "No CSRF", "runtime": "docker"}, missingCSRF, false, "", 403)
	// Only pre-existing accounts can be added to an organization.
	t.Setenv("NBASE_SMTP_HOST", "")
	call("POST", "/v1/organizations/"+orgA+"/members", map[string]string{"email": "unverified@cloud.test", "role": "viewer"}, alice, false, "", 409)
	t.Setenv("NBASE_SMTP_HOST", "smtp.example.test")
	t.Setenv("NBASE_SMTP_FROM", "noreply@example.test")
	t.Setenv("NBASE_PUBLIC_ORIGIN", "https://console.example.test")
	viewerID := addMember(orgA, "viewer@cloud.test", "viewer", alice)
	_ = viewerID
	viewer := login("viewer@cloud.test", password, "", 200)
	call("GET", "/v1/projects?organization_id="+orgA, nil, viewer, false, "", 200)
	call("POST", "/v1/projects/"+p+"/supabase/stop", nil, viewer, false, "", 403)
	call("GET", "/v1/projects/"+p+"/secrets", nil, viewer, false, "", 403)
	call("POST", "/v1/organizations/"+orgA+"/members", map[string]string{"email": "bob@cloud.test", "role": "developer"}, alice, false, "", 200)
	call("PUT", "/v1/projects/"+p+"/members/"+bobID, map[string]string{"role": "viewer"}, alice, false, "", 200)
	call("POST", "/v1/projects/"+p+"/supabase/stop", nil, bob, false, "", 403)
	catalog := call("GET", "/v1/projects?organization_id="+orgA, nil, bob, false, "", 200).([]any)
	foundRestriction := false
	for _, item := range catalog {
		row := item.(map[string]any)
		if row["id"] == p {
			foundRestriction = row["role"] == "viewer"
		}
	}
	if !foundRestriction {
		t.Fatal("catalog lost the project viewer restriction")
	}
	// Simulate a permission-store outage only in the disposable integration DB.
	func() {
		if _, err := db.ExecContext(ctx, "ALTER TABLE platform_project_grants RENAME TO platform_project_grants_unavailable"); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := db.ExecContext(ctx, "ALTER TABLE platform_project_grants_unavailable RENAME TO platform_project_grants"); err != nil {
				t.Error(err)
			}
		}()
		call("GET", "/v1/projects?organization_id="+orgA, nil, bob, false, "", 503)
		call("POST", "/v1/projects/"+p+"/supabase/stop", nil, bob, false, "", 503)
		if s.canUseStudio(ctx, platformActor{ID: bobID}, p) {
			t.Fatal("Studio accepted unavailable permission store")
		}
	}()
	// Previously-issued links no longer have a public acceptance endpoint.
	call("POST", "/v1/platform/invitations/accept", map[string]string{"token": strings.Repeat("a", 64), "password": password}, empty, false, "", 405)
	pat := call("POST", "/v1/platform/tokens", map[string]any{"organization_id": orgA, "name": "readonly", "scope": "read", "days": 1}, bob, false, "", 201).(map[string]any)["token"].(string)
	call("GET", "/v1/projects?organization_id="+orgA, nil, empty, false, pat, 200)
	call("GET", "/v1/projects?organization_id="+orgB, nil, empty, false, pat, 403)
	call("POST", "/v1/projects", map[string]string{}, empty, false, pat, 403)
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			buf, _ := json.Marshal(map[string]string{"organization_id": orgA, "name": "Quota " + string(rune('A'+i)), "runtime": "docker"})
			r := httptest.NewRequest("POST", "/v1/projects", strings.NewReader(string(buf)))
			r.AddCookie(alice.cookie)
			r.Header.Set("X-CSRF-Token", alice.csrf)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			codes <- w.Code
		}(i)
	}
	wg.Wait()
	close(codes)
	success, limited := 0, 0
	for c := range codes {
		if c == 201 {
			success++
		} else if c == 409 {
			limited++
		} else {
			t.Fatalf("unexpected quota status %d", c)
		}
	}
	if success != 1 || limited != 1 {
		t.Fatal("quota reservation not atomic")
	}
	secretValue := "private-test-value-not-a-deployment-secret"
	call("PUT", "/v1/projects/"+p+"/secrets/MY_API_KEY", map[string]string{"value": secretValue}, alice, false, "", 200)
	call("PUT", "/v1/projects/"+p+"/secrets/SUPABASE_SERVICE_ROLE_KEY", map[string]string{"value": "bad"}, alice, false, "", 400)
	var encrypted []byte
	if db.QueryRowContext(ctx, "SELECT ciphertext FROM platform_secrets WHERE project_id=$1::uuid AND name='MY_API_KEY'", p).Scan(&encrypted) != nil || strings.Contains(string(encrypted), secretValue) {
		t.Fatal("secret stored in plaintext")
	}
	plain, e := openCredential("project-secret:"+p+":MY_API_KEY", encrypted)
	if e != nil || plain != secretValue {
		t.Fatal("secret cannot be recovered with correct AAD")
	}
	if strings.Contains(stringMustJSON(call("GET", "/v1/organizations/"+orgA+"/audit", nil, alice, false, "", 200)), secretValue) {
		t.Fatal("audit leaked secret")
	}
	call("PATCH", "/v1/organizations/"+orgA+"/members/"+aliceID, map[string]string{"role": "viewer"}, alice, false, "", 409)
	call("PUT", "/v1/admin/organizations/"+orgA+"/plan", map[string]string{"plan": "pro"}, alice, false, "", 403)
	call("PUT", "/v1/admin/organizations/"+orgA+"/plan", map[string]string{"plan": "pro"}, rootSession, false, "", 200)

	t.Setenv("NBASE_PROVISIONER_TOKEN", strings.Repeat("z", 32))

	call("POST", "/v1/projects/"+p+"/supabase/deploy", map[string]any{"http_port": 8088}, alice, false, "", 400)
	call("POST", "/v1/projects/"+p+"/supabase/deploy", map[string]any{"public_url": "https://unverified.example.test"}, alice, false, "", 400)
	// Settings secrets remain encrypted and masked; resource limits come from the plan.
	t.Setenv("NBASE_ALLOW_PROJECT_EGRESS", "enabled")
	settings := map[string]any{"network_egress": true, "auth": map[string]any{"smtp": map[string]any{"host": "mail.example.test", "port": 587, "from": "test@example.test", "password": secretValue}}, "resources": map[string]any{"memory_mb": 131072, "cpu_millicores": 64000, "backup_retention": 365}}
	call("PATCH", "/v1/projects/"+p+"/settings", settings, alice, false, "", 200)
	saved := call("GET", "/v1/projects/"+p+"/settings", nil, alice, false, "", 200).(map[string]any)["settings"].(map[string]any)
	if strings.Contains(stringMustJSON(saved), secretValue) || saved["resources"].(map[string]any)["memory_mb"] != float64(16384) {
		t.Fatal("settings secret leak or client resource escalation")
	}
	call("PATCH", "/v1/projects/"+p+"/settings", map[string]any{"auth": map[string]any{"smtp": map[string]any{"password": "[configured]"}}}, alice, false, "", 200)
	cfg, e := s.loadProjectConfiguration(ctx, p)
	if e != nil || cfg.Auth.SMTP.Password != secretValue {
		t.Fatal("masked settings round trip lost secret")
	}
	call("PATCH", "/v1/projects/"+p+"/settings", map[string]any{"unknown_setting": true}, alice, false, "", 400)
	call("GET", "/v1/projects/"+p+"/settings", nil, viewer, false, "", 403)
	// Domain ownership proof is scoped to project and active domains cannot be released before edge acknowledgement.
	t.Setenv("NBASE_PROVISIONER_TOKEN", strings.Repeat("z", 32))
	s.supabaseTransport = coreRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"status":"ok"}`))}, nil
	})
	claim := call("POST", "/v1/projects/"+p+"/domains", map[string]string{"hostname": "studio.example.test", "kind": "studio"}, alice, false, "", 201).(map[string]any)
	challenge := claim["challenge"].(string)
	s.lookupTXT = func(context.Context, string) ([]string, error) { return []string{"nbase=" + challenge}, nil }
	call("POST", "/v1/projects/"+q+"/domains", map[string]string{"hostname": "studio.example.test", "kind": "studio"}, bob, false, "", 409)
	call("POST", "/v1/projects/"+p+"/domains/studio.example.test/verify", map[string]string{"challenge": strings.Repeat("x", 64)}, alice, false, "", 401)
	call("POST", "/v1/projects/"+p+"/domains/studio.example.test/verify", map[string]string{"challenge": challenge}, alice, false, "", 200)
	ticket := call("POST", "/v1/projects/"+p+"/studio/session", nil, alice, false, "", 200).(map[string]any)
	u, _ := url.Parse(ticket["url"].(string))
	fragments, _ := url.ParseQuery(u.Fragment)
	rawTicket := fragments.Get("nbase_sso")
	handshake := func(token string, want int) *http.Cookie {
		t.Helper()
		b, _ := json.Marshal(map[string]string{"ticket": token})
		r := httptest.NewRequest("POST", "https://studio.example.test/__nbase/session", strings.NewReader(string(b)))
		r.Header.Set("Origin", "https://studio.example.test")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("Studio handshake status %d want %d", w.Code, want)
		}
		if want == 200 {
			return w.Result().Cookies()[0]
		}
		return nil
	}
	studioCookie := handshake(rawTicket, 200)
	handshake(rawTicket, 401)
	call("POST", "/v1/projects/"+p+"/studio/session", nil, viewer, false, "", 403)
	// IP Studio works without resolving the previously configured Studio hostname.
	func() {
		oldOrigin := os.Getenv("NBASE_PUBLIC_ORIGIN")
		t.Setenv("NBASE_IP_ACCESS", "enabled")
		t.Setenv("NBASE_PUBLIC_ORIGIN", "http://192.0.2.10")
		defer t.Setenv("NBASE_IP_ACCESS", "disabled")
		defer t.Setenv("NBASE_PUBLIC_ORIGIN", oldOrigin)
		previousTransport := s.supabaseTransport
		s.supabaseTransport = coreRoundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"code":"not_deployed","error":"stack not found"}`))}, nil
		})
		missing := call("POST", "/v1/projects/"+p+"/studio/session", nil, alice, false, "", 409).(map[string]any)
		if missing["code"] != "not_deployed" {
			t.Fatal("Studio hid missing deployment behind ingress error")
		}
		s.supabaseTransport = coreRoundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"status":"ready","operation_status":"running"}`))}, nil
		})
		busy := call("POST", "/v1/projects/"+p+"/studio/session", nil, alice, false, "", 409).(map[string]any)
		if busy["code"] != "project_not_ready" {
			t.Fatal("Studio opened before the deployment job finished")
		}
		s.supabaseTransport = previousTransport
		ticket := call("POST", "/v1/projects/"+p+"/studio/session", nil, alice, false, "", 200).(map[string]any)
		u, _ := url.Parse(ticket["url"].(string))
		if u.Host != "192.0.2.10:8081" || u.Query().Get("project") != p {
			t.Fatal("IP Studio still depends on domain")
		}
		fragment, _ := url.ParseQuery(u.Fragment)
		raw := fragment.Get("nbase_sso")
		ipHandshake := func(token, origin string, want int) *http.Cookie {
			b, _ := json.Marshal(map[string]string{"ticket": token})
			r := httptest.NewRequest("POST", "http://192.0.2.10:8081/__nbase/session", strings.NewReader(string(b)))
			r.Header.Set("Origin", origin)
			w := httptest.NewRecorder()
			s.serveIPStudio(w, r)
			if w.Code != want {
				t.Fatalf("IP Studio handshake %d want %d", w.Code, want)
			}
			if want == 200 {
				return w.Result().Cookies()[0]
			}
			return nil
		}
		ipHandshake(raw, "http://attacker.test", 403)
		cookie := ipHandshake(raw, "http://192.0.2.10:8081", 200)
		if cookie.Secure {
			t.Fatal("HTTP Studio cookie marked Secure")
		}
		ipHandshake(raw, "http://192.0.2.10:8081", 401)
		// Authenticated Studio bundles retain compression and browser-only caching;
		// the same authorization and maintenance checks still precede proxying.
		previousStudioTransport := s.supabaseTransport
		s.supabaseTransport = coreRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			body := "compressed-bundle"
			headers := http.Header{}
			switch {
			case strings.HasSuffix(r.URL.Path, "/ip-access"):
				body = `{"allowed":true}`
			case strings.HasSuffix(r.URL.Path, "/studio-credentials"):
				body = `{"username":"studio-user","password":"studio-password"}`
			default:
				user, password, ok := r.BasicAuth()
				if !ok || user != "studio-user" || password != "studio-password" || r.Header.Get("Accept-Encoding") != "gzip" || strings.Contains(r.Header.Get("Cookie"), "nbase_") {
					t.Fatal("Studio compression or credential isolation regressed")
				}
				headers.Set("Content-Type", "application/javascript")
				headers.Set("Content-Encoding", "gzip")
				headers.Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			return &http.Response{StatusCode: 200, Header: headers, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		asset := httptest.NewRequest("GET", "http://192.0.2.10:8081/_next/static/chunks/abc123.js", nil)
		asset.AddCookie(cookie)
		asset.AddCookie(alice.cookie)
		asset.AddCookie(&http.Cookie{Name: "nbase_oidc_pending", Value: "private-sso-ticket"})
		asset.Header.Set("Accept-Encoding", "gzip")
		assetResponse := httptest.NewRecorder()
		s.serveIPStudio(assetResponse, asset)
		if assetResponse.Code != 200 || assetResponse.Header().Get("Content-Encoding") != "gzip" || assetResponse.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" || assetResponse.Body.String() != "compressed-bundle" {
			t.Fatalf("Studio bundle response: status=%d encoding=%q cache=%q body=%q", assetResponse.Code, assetResponse.Header().Get("Content-Encoding"), assetResponse.Header().Get("Cache-Control"), assetResponse.Body.String())
		}
		upstreamTransport := s.supabaseTransport
		s.supabaseTransport = coreRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			response, err := upstreamTransport.RoundTrip(r)
			if err == nil && strings.HasSuffix(r.URL.Path, "abc123.js") {
				response.Header.Add("Set-Cookie", "nbase_session=forged; Path=/")
				response.Header.Add("Set-Cookie", "nbase_oidc_pending=forged; Path=/")
				response.Header.Add("Set-Cookie", "studio_theme=dark; Path=/")
				response.Header.Set("Clear-Site-Data", `"cookies"`)
			}
			return response, err
		})
		cookieResponse := httptest.NewRecorder()
		s.serveIPStudio(cookieResponse, asset)
		kept := cookieResponse.Result().Cookies()
		if cookieResponse.Code != 200 || len(kept) != 1 || kept[0].Name != "studio_theme" || cookieResponse.Header().Get("Clear-Site-Data") != "" {
			t.Fatal("Studio upstream modified platform authentication cookies")
		}
		s.supabaseTransport = previousStudioTransport
		// Data proxy forwards only caller credentials, never management cookies/keys.
		previous := s.supabaseTransport
		s.supabaseTransport = coreRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.HasSuffix(r.URL.Path, "/ip-access") {
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"allowed":true}`))}, nil
			}
			if r.URL.Host != "nbase-supa-"+strings.ReplaceAll(p, "-", "")+"-api-gw-1:8000" || r.URL.Path != "/rest/v1/notes" || r.Header.Get("Cookie") != "" || r.Header.Get("X-API-Key") != "" || r.Header.Get("Authorization") != "Bearer caller-jwt" || r.Header.Get("Apikey") != "caller-anon" {
				t.Fatal("unsafe IP data proxy request")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Set-Cookie": []string{"nbase_session=attacker; Path=/"}, "Clear-Site-Data": []string{`"cookies"`}}, Body: io.NopCloser(strings.NewReader(`[]`))}, nil
		})
		r := httptest.NewRequest("GET", ipProjectURL(p)+"/rest/v1/notes", nil)
		r.AddCookie(alice.cookie)
		r.Header.Set("X-API-Key", "operator-secret")
		r.Header.Set("Authorization", "Bearer caller-jwt")
		r.Header.Set("Apikey", "caller-anon")
		w := httptest.NewRecorder()
		s.serveIPData(w, r)
		if w.Code != 200 || w.Header().Get("Set-Cookie") != "" || w.Header().Get("Clear-Site-Data") != "" {
			t.Fatal("IP data proxy failed cookie isolation")
		}
		s.supabaseTransport = coreRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			if !strings.HasSuffix(r.URL.Path, "/ip-access") {
				t.Fatal("maintenance bypass to project gateway")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"allowed":false}`))}, nil
		})
		w = httptest.NewRecorder()
		s.serveIPData(w, r)
		if w.Code != 503 {
			t.Fatal("maintenance did not block Data API")
		}
		s.supabaseTransport = previous
	}()
	s.supabaseTransport = coreRoundTripFunc(func(*http.Request) (*http.Response, error) { return nil, fmt.Errorf("offline") })
	call("DELETE", "/v1/projects/"+p+"/domains/studio.example.test", nil, alice, false, "", 503)
	var stillOwned bool
	db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM platform_domains WHERE project_id=$1::uuid AND hostname='studio.example.test')", p).Scan(&stillOwned)
	if !stillOwned {
		t.Fatal("domain released before route removal")
	}
	// Signed billing events are replay safe and cannot reinstate a deleted subscription.
	t.Setenv("NBASE_STRIPE_WEBHOOK_SECRET", "test-signature-secret")
	t.Setenv("NBASE_STRIPE_PRICE_PRO", "price_protest")
	db.ExecContext(ctx, "UPDATE organizations SET stripe_customer_id='cus_testcloud' WHERE id=$1::uuid", orgB)
	webhook := func(id, kind, status string, created int64, want int) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"id": id, "type": kind, "created": created, "data": map[string]any{"object": map[string]any{"id": "sub_testcloud", "customer": "cus_testcloud", "status": status, "items": map[string]any{"data": []any{map[string]any{"price": map[string]any{"id": "price_protest"}}}}}}})
		stamp := time.Now().Unix()
		mac := hmac.New(sha256.New, []byte("test-signature-secret"))
		fmt.Fprintf(mac, "%d.", stamp)
		mac.Write(b)
		r := httptest.NewRequest("POST", "/v1/billing/webhook", strings.NewReader(string(b)))
		r.Header.Set("Stripe-Signature", fmt.Sprintf("t=%d,v1=%x", stamp, mac.Sum(nil)))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("billing webhook status %d want %d", w.Code, want)
		}
	}
	now := time.Now().Unix()
	webhook("evt_cloudone", "customer.subscription.updated", "active", now, 200)
	webhook("evt_cloudone", "customer.subscription.updated", "active", now, 200)
	webhook("evt_cloudtwo", "customer.subscription.deleted", "canceled", now+1, 200)
	webhook("evt_cloudthree", "customer.subscription.updated", "active", now, 200)
	plan := call("GET", "/v1/organizations/"+orgB+"/plan", nil, bob, false, "", 200).(map[string]any)
	if plan["plan"] != "free" {
		t.Fatal("stale webhook reinstated canceled subscription")
	}
	call("PUT", "/v1/admin/organizations/"+orgB+"/plan", map[string]any{"suspended": true}, rootSession, false, "", 200)
	call("GET", "/v1/projects?organization_id="+orgB, nil, bob, false, "", 403)
	call("GET", "/v1/organizations/"+orgB+"/plan", nil, bob, false, "", 200)
	call("PUT", "/v1/admin/organizations/"+orgB+"/plan", map[string]any{"suspended": false}, rootSession, false, "", 200)

	// Monitoring uses stored tenant-scoped observations; logs are searchable without SQL interpolation.
	s.recordCloudState(ctx, p, []byte(`{"status":"degraded","services":[{"service":"db","state":"running","health":"healthy","password":"never-store"},{"service":"auth","state":"exited","health":"unhealthy"}],"message":"never-store"}`))
	overview := call("GET", "/v1/projects/"+p+"/overview", nil, viewer, false, "", 200).(map[string]any)
	if overview["status"] != "degraded" || overview["stale"] != false || strings.Contains(stringMustJSON(overview), "never-store") {
		t.Fatal("invalid or secret-bearing health snapshot")
	}
	db.ExecContext(ctx, "INSERT INTO project_usage(project_id,sampled_at,cpu_percent,memory_bytes,storage_bytes) VALUES($1::uuid,now()-interval '5 minutes',42,1048576,2097152)", p)
	staleMetrics := call("GET", "/v1/projects/"+p+"/overview", nil, alice, false, "", 200).(map[string]any)
	if staleMetrics["metrics_stale"] != true {
		t.Fatal("old resource samples reported fresh")
	}
	history := call("GET", "/v1/projects/"+p+"/metrics/history?hours=24", nil, viewer, false, "", 200).(map[string]any)
	if len(history["points"].([]any)) == 0 {
		t.Fatal("metric history empty")
	}
	call("GET", "/v1/projects/"+p+"/metrics/history?hours=999999", nil, alice, false, "", 400)
	logs := []logEntry{{Service: "auth", Timestamp: time.Now().UTC(), Severity: "error", Message: "login failed for test account"}, {Service: "db", Timestamp: time.Now().UTC(), Severity: "info", Message: "literal %_ and ' OR true --"}}
	if e := s.storeProjectLogs(ctx, p, logs); e != nil {
		t.Fatal(e)
	}
	if e := s.storeProjectLogs(ctx, p, logs); e != nil {
		t.Fatal(e)
	}
	results := call("GET", "/v1/projects/"+p+"/logs/search?service=auth&q=failed", nil, alice, false, "", 200).(map[string]any)
	if len(results["entries"].([]any)) != 1 {
		t.Fatal("log filter or deduplication failed")
	}
	results = call("GET", "/v1/projects/"+p+"/logs/search?q="+url.QueryEscape("' OR true --"), nil, alice, false, "", 200).(map[string]any)
	if len(results["entries"].([]any)) != 1 {
		t.Fatal("log search did not treat SQL text as literal")
	}
	call("GET", "/v1/projects/"+p+"/logs/search", nil, viewer, false, "", 403)
	call("GET", "/v1/projects/"+q+"/logs/search", nil, alice, false, "", 404)
	call("POST", "/v1/projects/"+p+"/alert-rules", map[string]any{"name": "RAM high", "metric": "memory_percent", "threshold": 50}, viewer, false, "", 403)
	rule := call("POST", "/v1/projects/"+p+"/alert-rules", map[string]any{"name": "RAM high", "metric": "memory_percent", "threshold": 50}, alice, false, "", 200).(map[string]any)
	t.Setenv("NBASE_PUBLIC_ORIGIN", "https://console.example.test")
	t.Setenv("NBASE_SMTP_HOST", "smtp.example.test")
	t.Setenv("NBASE_SMTP_FROM", "noreply@example.test")
	if e := s.evaluateProjectAlerts(ctx, p, 42, 12*1024*1024*1024, 4096, nil); e != nil {
		t.Fatal(e)
	}
	var mailCount int
	db.QueryRowContext(ctx, "SELECT count(*) FROM platform_mail_outbox").Scan(&mailCount)
	if e := s.evaluateProjectAlerts(ctx, p, 43, 12*1024*1024*1024, 4096, nil); e != nil {
		t.Fatal(e)
	}
	var mailCountAfter int
	db.QueryRowContext(ctx, "SELECT count(*) FROM platform_mail_outbox").Scan(&mailCountAfter)
	if mailCountAfter != mailCount {
		t.Fatal("repeated alert notification")
	}
	alerts := call("GET", "/v1/projects/"+p+"/alerts", nil, viewer, false, "", 200).([]any)
	if len(alerts) != 1 || alerts[0].(map[string]any)["resolved_at"] != nil {
		t.Fatal("alert incident lifecycle failed")
	}
	alertID := fmt.Sprintf("%.0f", alerts[0].(map[string]any)["id"])
	call("POST", "/v1/projects/"+p+"/alerts/"+alertID+"/acknowledge", nil, viewer, false, "", 403)
	call("POST", "/v1/projects/"+p+"/alerts/"+alertID+"/acknowledge", nil, alice, false, "", 200)
	if e := s.evaluateProjectAlerts(ctx, p, 2, 1024, 4096, nil); e != nil {
		t.Fatal(e)
	}
	alerts = call("GET", "/v1/projects/"+p+"/alerts", nil, alice, false, "", 200).([]any)
	if alerts[0].(map[string]any)["resolved_at"] == nil {
		t.Fatal("alert did not resolve")
	}
	call("DELETE", "/v1/projects/"+q+"/alert-rules/"+rule["id"].(string), nil, alice, false, "", 404)
	call("DELETE", "/v1/projects/"+p+"/alert-rules/"+rule["id"].(string), nil, alice, false, "", 200)

	call("GET", "/v1/projects/"+p+"/supabase/sso/providers", nil, viewer, false, "", 403)
	call("GET", "/v1/projects/"+q+"/supabase/sso/providers", nil, alice, false, "", 404)
	// Advanced project Auth secrets remain encrypted and masked; unsafe hook/origin configurations are rejected.
	if _, e := db.ExecContext(ctx, "INSERT INTO platform_domains(hostname,project_id,kind,verified) VALUES('api.example.test',$1::uuid,'api',true)", p); e != nil {
		t.Fatal(e)
	}
	hookSecret := "v1,whsec_" + strings.Repeat("A", 40)
	call("PATCH", "/v1/projects/"+p+"/settings", map[string]any{"public_url": "https://api.example.test", "auth": map[string]any{"saml": map[string]any{"enabled": true}, "captcha": map[string]any{"enabled": true, "provider": "turnstile", "secret": secretValue}, "sms": map[string]any{"enabled": true, "provider": "twilio", "credentials": map[string]string{"account_sid": "fixture-account", "auth_token": secretValue, "message_service_sid": "fixture-service"}}, "hooks": map[string]any{"custom_access_token": map[string]any{"enabled": true, "uri": "https://hooks.example.test/auth", "secrets": []string{hookSecret}}}}}, alice, false, "", 200)
	advanced := call("GET", "/v1/projects/"+p+"/settings", nil, alice, false, "", 200).(map[string]any)
	if strings.Contains(stringMustJSON(advanced), secretValue) || strings.Contains(stringMustJSON(advanced), hookSecret) {
		t.Fatal("advanced Auth secrets exposed")
	}
	call("PATCH", "/v1/projects/"+p+"/settings", map[string]any{"auth": map[string]any{"hooks": map[string]any{"custom_access_token": map[string]any{"secrets": []string{"[configured]"}}}}}, alice, false, "", 200)
	advancedConfig, e := s.loadProjectConfiguration(ctx, p)
	if e != nil || advancedConfig.Auth.Hooks["custom_access_token"].Secrets[0] != hookSecret || validateSAMLKey(advancedConfig.Auth.SAML.PrivateKey) != nil {
		t.Fatal("advanced Auth settings roundtrip or SAML key generation failed")
	}
	call("PATCH", "/v1/projects/"+p+"/settings", map[string]any{"auth": map[string]any{"hooks": map[string]any{"custom_access_token": map[string]any{"uri": "file:///etc/passwd"}}}}, alice, false, "", 400)
	call("PATCH", "/v1/projects/"+p+"/settings", map[string]any{"auth": map[string]any{"webauthn": map[string]any{"passkeys": true, "rp_id": "app.example.test", "rp_display_name": "Example", "origins": []string{"https://attacker.example.test"}}}}, alice, false, "", 400)

	// Explicit null removes configuration instead of retaining Go's previous struct/map values.
	call("PATCH", "/v1/projects/"+p+"/settings", map[string]any{"auth": map[string]any{"sms": nil, "hooks": map[string]any{"custom_access_token": nil}, "oauth": map[string]any{"github": map[string]any{"enabled": false, "client_id": "fixture", "secret": secretValue}}}}, alice, false, "", 200)
	call("PATCH", "/v1/projects/"+p+"/settings", map[string]any{"auth": map[string]any{"oauth": map[string]any{"github": nil}}}, alice, false, "", 200)
	clearedConfig, e := s.loadProjectConfiguration(ctx, p)
	if e != nil || clearedConfig.Auth.SMS.Enabled || len(clearedConfig.Auth.SMS.Credentials) != 0 || len(clearedConfig.Auth.Hooks) != 0 || len(clearedConfig.Auth.OAuth) != 0 {
		t.Fatal("null did not remove old Auth configuration")
	}
	// A real local signed-JWT identity provider verifies PKCE, issuer/audience and nonce.
	provider := startFakeOIDC(t)
	t.Setenv("NBASE_OIDC_ISSUER", provider.server.URL)
	t.Setenv("NBASE_OIDC_CLIENT_ID", "fixture-client")
	t.Setenv("NBASE_OIDC_CLIENT_SECRET", "fixture-client-secret")
	t.Setenv("NBASE_OIDC_AUTO_LINK", "")
	performOIDC(t, h, provider, empty, "alice@cloud.test", "alice-subject", false, false, false, 403)
	linked := performOIDC(t, h, provider, alice, "alice@cloud.test", "alice-subject", true, false, false, 302)
	if responseCookie(linked, "nbase_session") != nil {
		t.Fatal("link flow unexpectedly created another session")
	}
	oidcLogin := performOIDC(t, h, provider, empty, "alice@cloud.test", "alice-subject", false, false, false, 302)
	oidcSession := responseCookie(oidcLogin, "nbase_session")
	if oidcSession == nil {
		t.Fatal("OIDC session missing")
	}
	call("GET", "/v1/platform/me", nil, testPlatformSession{cookie: oidcSession}, false, "", 200)
	performOIDC(t, h, provider, empty, "alice@cloud.test", "alice-subject", false, true, false, 401)
	performOIDC(t, h, provider, empty, "alice@cloud.test", "alice-subject", false, false, true, 401)
	// MFA enrollment revokes old personal tokens and recovery codes are one-use.
	setup := call("POST", "/v1/platform/mfa", map[string]string{"action": "setup", "password": password}, bob, false, "", 200).(map[string]any)
	qr, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(setup["qr_code"].(string), "data:image/png;base64,"))
	if err != nil {
		t.Fatal("MFA QR is not valid base64")
	}
	image, err := png.Decode(bytes.NewReader(qr))
	if err != nil || image.Bounds().Dx() != 320 {
		t.Fatal("MFA QR is not a scannable-size PNG")
	}
	if !strings.HasPrefix(setup["otpauth_uri"].(string), "otpauth://totp/") {
		t.Fatal("Authenticator URI missing")
	}
	code, _ := totp(setup["secret"].(string), time.Now().Unix()/30)
	recovery := call("POST", "/v1/platform/mfa", map[string]string{"action": "confirm", "code": code}, bob, false, "", 200).(map[string]any)["recovery_codes"].([]any)
	call("GET", "/v1/projects?organization_id="+orgA, nil, empty, false, pat, 401)
	login("bob@cloud.test", password, code, 401) // Enrollment code cannot be replayed.
	login("bob@cloud.test", password, "", 202)
	type passwordChallenge struct {
		ticket string
		cookie *http.Cookie
	}
	beginPasswordMFA := func() passwordChallenge {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"email": "bob@cloud.test", "password": password})
		req := httptest.NewRequest("POST", "/v1/platform/login", strings.NewReader(string(body)))
		req.RemoteAddr = "203.0.113.9:1234"
		response := httptest.NewRecorder()
		h.ServeHTTP(response, req)
		var out struct {
			MFA    bool   `json:"mfa_required"`
			Ticket string `json:"ticket"`
		}
		if response.Code != 202 || json.Unmarshal(response.Body.Bytes(), &out) != nil || !out.MFA || len(out.Ticket) != 64 || responseCookie(response, "nbase_session") != nil {
			t.Fatalf("password step did not stop at MFA: %d", response.Code)
		}
		cookie := responseCookie(response, "nbase_login_pending")
		if cookie == nil || !cookie.HttpOnly || cookie.Path != "/v1/platform/login" || cookie.MaxAge != 300 {
			t.Fatal("MFA passwordChallengeAttempt browser binding missing")
		}
		call("GET", "/v1/platform/me", nil, testPlatformSession{cookie: cookie}, false, "", 401)
		return passwordChallenge{out.Ticket, cookie}
	}
	finishPasswordMFA := func(passwordChallengeAttempt passwordChallenge, code string, withCookie bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"ticket": passwordChallengeAttempt.ticket, "code": code})
		req := httptest.NewRequest("POST", "/v1/platform/login/mfa", strings.NewReader(string(body)))
		req.RemoteAddr = "203.0.113.9:1234"
		if withCookie {
			req.AddCookie(passwordChallengeAttempt.cookie)
		}
		response := httptest.NewRecorder()
		h.ServeHTTP(response, req)
		if response.Code != want {
			t.Fatalf("MFA finish %d want %d", response.Code, want)
		}
		return response
	}
	passwordChallengeAttempt := beginPasswordMFA()
	finishPasswordMFA(passwordChallengeAttempt, recovery[3].(string), false, 401)
	finishPasswordMFA(passwordChallengeAttempt, "invalid", true, 401)
	passwordSignedIn := finishPasswordMFA(passwordChallengeAttempt, recovery[3].(string), true, 200)
	passwordSessionCookie := responseCookie(passwordSignedIn, "nbase_session")
	if passwordSessionCookie == nil {
		t.Fatal("MFA did not create a session")
	}
	passwordIdentity := call("GET", "/v1/platform/me", nil, testPlatformSession{cookie: passwordSessionCookie}, false, "", 200).(map[string]any)
	if passwordIdentity["mfa_enabled"] != true {
		t.Fatal("MFA-enabled identity reported as unprotected")
	}
	finishPasswordMFA(passwordChallengeAttempt, recovery[4].(string), true, 401)
	login("bob@cloud.test", password, recovery[3].(string), 401)
	// Authenticator codes also complete step two, and cannot be replayed.
	totpChallenge := beginPasswordMFA()
	freshCode, _ := totp(setup["secret"].(string), time.Now().Unix()/30+1)
	finishPasswordMFA(totpChallenge, freshCode, true, 200)
	replayChallenge := beginPasswordMFA()
	finishPasswordMFA(replayChallenge, freshCode, true, 401)
	originBody, _ := json.Marshal(map[string]string{"ticket": replayChallenge.ticket, "code": recovery[4].(string)})
	originRequest := httptest.NewRequest("POST", "/v1/platform/login/mfa", strings.NewReader(string(originBody)))
	originRequest.AddCookie(replayChallenge.cookie)
	originRequest.Header.Set("Origin", "https://untrusted.example")
	originResponse := httptest.NewRecorder()
	h.ServeHTTP(originResponse, originRequest)
	if originResponse.Code != 403 {
		t.Fatal("MFA accepted an untrusted browser origin")
	}
	limitedPasswordChallenge := beginPasswordMFA()
	for attempt := 0; attempt < 5; attempt++ {
		finishPasswordMFA(limitedPasswordChallenge, "invalid", true, 401)
	}
	finishPasswordMFA(limitedPasswordChallenge, recovery[4].(string), true, 401)
	expiredPasswordChallenge := beginPasswordMFA()
	expiredDigest := sha256.Sum256([]byte(expiredPasswordChallenge.ticket))
	if _, err := db.ExecContext(ctx, "UPDATE platform_login_challenges SET expires_at=now()-interval '1 minute' WHERE token_hash=$1", expiredDigest[:]); err != nil {
		t.Fatal(err)
	}
	finishPasswordMFA(expiredPasswordChallenge, recovery[4].(string), true, 401)
	// A changed password invalidates a challenge even if it has not expired.
	pendingPasswordChange := beginPasswordMFA()
	bob2 := login("bob@cloud.test", password, recovery[0].(string), 200)
	login("bob@cloud.test", password, recovery[0].(string), 401)
	call("POST", "/v1/platform/password", map[string]string{"current_password": password, "new_password": "new-platform-password-123"}, bob2, false, "", 200)
	call("GET", "/v1/platform/me", nil, bob2, false, "", 401)
	finishPasswordMFA(pendingPasswordChange, recovery[4].(string), true, 401)
	login("bob@cloud.test", password, recovery[1].(string), 401)
	login("bob@cloud.test", "new-platform-password-123", recovery[1].(string), 200)

	t.Setenv("NBASE_OIDC_AUTO_LINK", "enabled")
	oidcMFA := performOIDC(t, h, provider, empty, "bob@cloud.test", "bob-subject", false, false, false, 302)
	if responseCookie(oidcMFA, "nbase_session") != nil {
		t.Fatal("OIDC bypassed local MFA")
	}
	pending := responseCookie(oidcMFA, "nbase_oidc_pending")
	if pending == nil {
		t.Fatal("OIDC MFA challenge missing")
	}
	location, _ := url.Parse(oidcMFA.Header().Get("Location"))
	fragment, _ := url.ParseQuery(location.Fragment)
	ssoTicket := fragment.Get("sso_mfa")
	finishBody, _ := json.Marshal(map[string]string{"ticket": ssoTicket, "code": recovery[2].(string)})
	finish := httptest.NewRequest("POST", "/v1/platform/sso/finish", strings.NewReader(string(finishBody)))
	finish.RemoteAddr = "198.51.100.103:1234"
	rejected := httptest.NewRecorder()
	h.ServeHTTP(rejected, finish)
	if rejected.Code != 401 {
		t.Fatal("OIDC MFA accepted without browser binding")
	}
	finish = httptest.NewRequest("POST", "/v1/platform/sso/finish", strings.NewReader(string(finishBody)))
	finish.RemoteAddr = "198.51.100.104:1234"
	finish.AddCookie(pending)
	finished := httptest.NewRecorder()
	h.ServeHTTP(finished, finish)
	if finished.Code != 200 || responseCookie(finished, "nbase_session") == nil {
		t.Fatalf("OIDC MFA finish failed: %d", finished.Code)
	}
	finish = httptest.NewRequest("POST", "/v1/platform/sso/finish", strings.NewReader(string(finishBody)))
	finish.RemoteAddr = "198.51.100.105:1234"
	finish.AddCookie(pending)
	replayedMFA := httptest.NewRecorder()
	h.ServeHTTP(replayedMFA, finish)
	if replayedMFA.Code != 401 {
		t.Fatal("OIDC MFA ticket replay accepted")
	}
	// Verification emails remain encrypted and one-use; reset/invitation entry points are retired.
	t.Setenv("NBASE_PUBLIC_ORIGIN", "https://console.example.test")
	t.Setenv("NBASE_PLATFORM_SIGNUP", "enabled")
	t.Setenv("NBASE_SMTP_HOST", "smtp.example.test")
	t.Setenv("NBASE_SMTP_FROM", "noreply@example.test")
	call("POST", "/v1/platform/signup", map[string]string{"email": "signup@cloud.test", "password": password}, empty, false, "", 201)
	login("signup@cloud.test", password, "", 401)
	mailToken := func(kind string) string {
		t.Helper()
		var payload []byte
		var id string
		if db.QueryRowContext(ctx, "SELECT o.payload,u.id::text FROM platform_mail_outbox o CROSS JOIN platform_users u WHERE u.email='signup@cloud.test' ORDER BY o.id DESC LIMIT 1").Scan(&payload, &id) != nil {
			t.Fatal("mail queue missing")
		}
		if strings.Contains(string(payload), "signup@cloud.test") {
			t.Fatal("mail outbox plaintext")
		}
		plain, e := openCredential("platform-mail", payload)
		if e != nil {
			t.Fatal(e)
		}
		var mail platformMail
		if json.Unmarshal([]byte(plain), &mail) != nil {
			t.Fatal("invalid queued mail")
		}
		needle := "/#" + kind + "="
		i := strings.Index(mail.Body, needle)
		if i < 0 {
			t.Fatal("mail token fragment missing")
		}
		return mail.Body[i+len(needle) : i+len(needle)+64]
	}
	verify := mailToken("verify")
	call("POST", "/v1/platform/email/verify-email", map[string]string{"token": verify}, empty, false, "", 200)
	call("POST", "/v1/platform/email/verify-email", map[string]string{"token": verify}, empty, false, "", 401)
	signupSession := login("signup@cloud.test", password, "", 200)
	call("POST", "/v1/platform/email/forgot-password", map[string]string{"email": "signup@cloud.test"}, empty, false, "", 405)
	call("POST", "/v1/platform/email/reset-password", map[string]string{"token": strings.Repeat("b", 64), "password": "unwanted-password-123"}, empty, false, "", 405)
	call("GET", "/v1/platform/me", nil, signupSession, false, "", 200)
	// Migration 59 revokes old reset/invitation tokens without revoking accounts.
	resetDigest := sha256.Sum256([]byte(strings.Repeat("b", 64)))
	if _, err := db.ExecContext(ctx, "INSERT INTO platform_email_tokens(token_hash,user_id,kind,expires_at) SELECT $1,id,'reset',now()+interval '1 hour' FROM platform_users WHERE email='signup@cloud.test'", resetDigest[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO organization_invitations(token_hash,organization_id,invited_by,email,role,expires_at) VALUES($1,$2::uuid,$3::uuid,'retired@cloud.test','viewer',now()+interval '1 hour')", resetDigest[:], orgRoot, rootUser["id"]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM schema_migrations WHERE version=59"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	var retired int
	if err := db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM organization_invitations)+(SELECT count(*) FROM platform_email_tokens WHERE kind='reset')").Scan(&retired); err != nil || retired != 0 {
		t.Fatal("retired links were retained")
	}
	call("GET", "/v1/platform/me", nil, signupSession, false, "", 200)
	// Old queued reset/invitation messages must be discarded before SMTP delivery.
	t.Setenv("NBASE_SMTP_HOST", "127.0.0.1")
	t.Setenv("NBASE_SMTP_PORT", "1")
	if _, err := db.ExecContext(ctx, "DELETE FROM platform_mail_outbox"); err != nil {
		t.Fatal(err)
	}
	mailTx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, subject := range []string{"Your nBase invitation", "Reset your nBase password"} {
		if err := queueMailTx(ctx, mailTx, "old@cloud.test", subject, "Retired link"); err != nil {
			mailTx.Rollback()
			t.Fatal(err)
		}
	}
	if err := mailTx.Commit(); err != nil {
		t.Fatal(err)
	}
	s.deliverMail()
	s.deliverMail()
	var legacyMail int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM platform_mail_outbox").Scan(&legacyMail); err != nil || legacyMail != 0 {
		t.Fatal("retired mail retained or transmitted")
	}
	call("POST", "/v1/platform/logout", nil, alice, false, "", 200)
	call("GET", "/v1/platform/me", nil, alice, false, "", 401)
	rStudio := httptest.NewRequest("GET", "https://studio.example.test/", nil)
	rStudio.AddCookie(studioCookie)
	wStudio := httptest.NewRecorder()
	h.ServeHTTP(wStudio, rStudio)
	if wStudio.Code != 403 {
		t.Fatal("Studio survived parent logout")
	}

	if rootUser["site_admin"] != true {
		t.Fatal("bootstrap admin missing")
	}
}
func stringMustJSON(value any) string { b, _ := json.Marshal(value); return string(b) }
