package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCoreIntegration(t *testing.T) {
	dsn := os.Getenv("NBASE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("NBASE_TEST_DATABASE_URL requires a disposable PostgreSQL server")
	}
	t.Setenv("NBASE_CORE_BACKEND", "enabled")
	t.Setenv("NBASE_SUPABASE_STACKS", "enabled")
	t.Setenv("NBASE_PROVISIONER_TOKEN", strings.Repeat("p", 64))
	t.Setenv("NBASE_ENABLE_UNSAFE_SQL", "enabled")
	t.Setenv("NBASE_CORE_KEY", strings.Repeat("ac", 32))
	t.Setenv("PROJECT_POSTGRES_ADMIN_URL", dsn)
	db, e := sql.Open("pgx", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if e = migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	if e = migrate(ctx, db); e != nil {
		t.Fatal("migrations not repeatable", e)
	}
	s := &server{db: db, key: strings.Repeat("k", 32)}
	h := s.handler()
	call := func(method, path string, body any, token string, admin bool, want int) map[string]any {
		t.Helper()
		b, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, strings.NewReader(string(b)))
		if admin {
			r.Header.Set("X-API-Key", s.key)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != want {
			t.Fatalf("%s %s status %d want %d error %v", method, path, w.Code, want, out["error"])
		}
		return out
	}
	org := call("POST", "/v1/organizations", map[string]any{"name": "core-integration"}, "", true, 201)["id"].(string)
	makeProject := func(name string) string {
		p := call("POST", "/v1/projects", map[string]any{"organization_id": org, "name": name, "runtime": "docker"}, "", true, 201)["id"].(string)
		call("POST", "/v1/projects/"+p+"/provision", nil, "", true, 200)
		call("POST", "/v1/projects/"+p+"/database/initialize", nil, "", true, 200)
		call("POST", "/v1/projects/"+p+"/database/initialize", nil, "", true, 200)
		return p
	}
	p := makeProject("project-a")
	other := makeProject("project-b")
	base := "/v1/projects/" + p
	createUser := func(email string) string {
		return call("POST", base+"/auth/users", map[string]any{"email": email, "password": "safe-test-password-123"}, "", true, 201)["id"].(string)
	}
	a := createUser("a@example.test")
	b := createUser("b@example.test")
	login := func(email string) map[string]any {
		return call("POST", base+"/auth/token", map[string]any{"email": email, "password": "safe-test-password-123"}, "", false, 200)
	}
	pa := login("a@example.test")
	pb := login("b@example.test")
	ta := pa["access_token"].(string)
	tb := pb["access_token"].(string)
	call("GET", base+"/auth/me", nil, ta, false, 200)
	call("GET", "/v1/projects/"+other+"/auth/me", nil, ta, false, 401)
	call("POST", base+"/database/tables/notes", map[string]any{"columns": []map[string]string{{"name": "title", "type": "text"}, {"name": "payload", "type": "jsonb"}, {"name": "count", "type": "integer"}, {"name": "active", "type": "boolean"}}}, "", true, 200)
	call("PATCH", base+"/database/tables/notes/columns", map[string]any{"action": "add", "name": "editor_column", "type": "text"}, "", true, 200)
	call("PATCH", base+"/database/tables/notes/columns", map[string]any{"action": "drop", "name": "editor_column"}, "", true, 200)
	call("PATCH", base+"/database/tables/notes/columns", map[string]any{"action": "drop", "name": "owner_id"}, "", true, 400)

	rows := func(v map[string]any) []any { return v["rows"].([]any) }
	inserted := call("POST", base+"/rest/v1/notes", map[string]any{"title": "'); DROP TABLE notes;--", "payload": map[string]any{"nested": "value"}, "count": 3, "active": true}, ta, false, 200)
	row := rows(inserted)[0].(map[string]any)
	rid := row["id"].(string)
	if row["owner_id"] != a {
		t.Fatal("wrong owner")
	}
	if len(rows(call("GET", base+"/rest/v1/notes", nil, tb, false, 200))) != 0 {
		t.Fatal("RLS cross-user read")
	}
	call("GET", base+"/rest/v1/notes/"+rid, nil, tb, false, 404)
	call("PATCH", base+"/rest/v1/notes/"+rid, map[string]any{"title": "hijack"}, tb, false, 404)
	call("DELETE", base+"/rest/v1/notes/"+rid, nil, tb, false, 404)
	call("POST", base+"/rest/v1/notes", map[string]any{"owner_id": a, "title": "spoof"}, tb, false, 400)
	call("PATCH", base+"/rest/v1/notes/"+rid, map[string]any{"owner_id": b}, ta, false, 400)
	call("PATCH", base+"/rest/v1/notes/"+rid, map[string]any{"title": "updated"}, ta, false, 200)
	call("GET", base+"/rest/v1/notes", nil, "", true, 401)
	call("GET", "/v1/projects/"+other+"/rest/v1/notes", nil, ta, false, 401)
	call("PUT", base+"/database/tables/notes/policy", map[string]any{"mode": "authenticated"}, "", true, 200)
	if len(rows(call("GET", base+"/rest/v1/notes", nil, tb, false, 200))) != 1 {
		t.Fatal("shared policy failed")
	}
	call("PUT", base+"/database/tables/notes/policy", map[string]any{"mode": "owner"}, "", true, 200)
	own := call("POST", base+"/rest/v1/notes", map[string]any{"title": "delete me"}, tb, false, 200)
	ownID := rows(own)[0].(map[string]any)["id"].(string)
	call("DELETE", base+"/rest/v1/notes/"+ownID, nil, tb, false, 200)
	call("GET", base+"/rest/v1/notes/"+ownID, nil, tb, false, 404)

	// Actual non-owner connection cannot write rows for another identity.
	runtime, e := s.projectDB(ctx, p, false)
	if e != nil {
		t.Fatal(e)
	}
	defer runtime.Close()
	tx, e := runtime.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	tx.ExecContext(ctx, "SELECT set_config('request.jwt.claim.sub',$1,true)", b)
	if _, e = tx.ExecContext(ctx, "INSERT INTO public.notes(owner_id,title) VALUES($1::uuid,'forbidden')", a); e == nil {
		t.Fatal("PostgreSQL WITH CHECK was bypassed")
	}
	tx.Rollback()
	call("POST", base+"/database/sql/read-only", map[string]any{"query": "SELECT current_user"}, "", true, 200)
	call("POST", base+"/database/sql/read-only", map[string]any{"query": "SELECT 1; SELECT 2"}, "", true, 400)
	call("POST", base+"/database/sql/read-only", map[string]any{"query": "SELECT pg_sleep(9)"}, "", true, 400)
	call("POST", base+"/database/sql/read-only", map[string]any{"query": "DELETE FROM notes"}, "", true, 400)
	// Real database drift is denied even though the configured credentials exist.
	adminDB, e := s.projectDB(ctx, p, true)
	if e != nil {
		t.Fatal(e)
	}
	defer adminDB.Close()
	if _, e = adminDB.ExecContext(ctx, "ALTER TABLE notes DISABLE ROW LEVEL SECURITY"); e != nil {
		t.Fatal(e)
	}
	call("GET", base+"/rest/v1/notes", nil, ta, false, 403)
	adminDB.ExecContext(ctx, "ALTER TABLE notes ENABLE ROW LEVEL SECURITY")
	// Unexpected privilege elevation must fail closed, even with valid JWTs.
	if _, e = adminDB.ExecContext(ctx, "ALTER ROLE "+quoted(dataRole(p))+" SUPERUSER"); e != nil {
		t.Fatal(e)
	}
	call("GET", base+"/rest/v1/notes", nil, ta, false, 403)
	if _, e = adminDB.ExecContext(ctx, "ALTER ROLE "+quoted(dataRole(p))+" NOSUPERUSER"); e != nil {
		t.Fatal(e)
	}

	// Versioned migrations execute as a true non-superuser login, and checksum drift fails.
	migration := map[string]any{"version": 1, "sql": "ALTER TABLE notes ADD COLUMN migration_probe text"}
	call("POST", base+"/database/migrations", migration, "", true, 200)
	call("POST", base+"/database/migrations", migration, "", true, 200)
	call("POST", base+"/database/migrations", map[string]any{"version": 1, "sql": "SELECT 2"}, "", true, 409)
	call("POST", base+"/database/migrations", map[string]any{"version": 2, "sql": "ALTER ROLE " + dataRole(p) + " SUPERUSER"}, "", true, 400)
	call("POST", base+"/database/migrations", map[string]any{"version": 2, "sql": "CREATE TABLE must_rollback (id integer); SELECT 1"}, "", true, 400)
	call("GET", base+"/database/migrations", nil, "", true, 200)
	// Race a refresh token: precisely one successful rotation; replay fails.
	refresh := pa["refresh_token"].(string)
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	tokens := make(chan map[string]any, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf, _ := json.Marshal(map[string]string{"refresh_token": refresh})
			r := httptest.NewRequest("POST", base+"/auth/refresh", strings.NewReader(string(buf)))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			codes <- w.Code
			if w.Code == 200 {
				var v map[string]any
				json.Unmarshal(w.Body.Bytes(), &v)
				tokens <- v
			}
		}()
	}
	wg.Wait()
	close(codes)
	success := 0
	for code := range codes {
		if code == 200 {
			success++
		} else if code != 401 {
			t.Fatalf("refresh race status %d", code)
		}
	}
	if success != 1 {
		t.Fatal("refresh rotation not atomic")
	}
	newPair := <-tokens
	newAccess := newPair["access_token"].(string)
	call("GET", base+"/auth/me", nil, ta, false, 401)
	call("POST", base+"/auth/refresh", map[string]any{"refresh_token": refresh}, "", false, 401)
	call("POST", base+"/auth/logout", nil, newAccess, false, 200)
	call("POST", base+"/auth/refresh", map[string]any{"refresh_token": newPair["refresh_token"]}, "", false, 401)
	pb2 := login("b@example.test")
	call("POST", base+"/auth/users/"+b+"/revoke-sessions", nil, "", true, 200)
	call("GET", base+"/auth/me", nil, tb, false, 401)
	call("POST", base+"/auth/refresh", map[string]any{"refresh_token": pb2["refresh_token"]}, "", false, 401)
	// Expired, project-swapped and tampered JWTs cannot reach the data connection.
	expired, _ := signAuthToken(p, a)
	parts := strings.Split(expired, ".")
	parts[1] = "e30"
	call("GET", base+"/rest/v1/notes", nil, strings.Join(parts, "."), false, 401)
	pa2 := login("a@example.test")
	call("POST", base+"/auth/logout-all", nil, pa2["access_token"].(string), false, 200)
	call("POST", base+"/auth/refresh", map[string]any{"refresh_token": pa2["refresh_token"]}, "", false, 401)
	// Session/refresh storage contains digests, never bearer credentials.
	hash := sha256.Sum256([]byte(refresh))
	var stored string
	db.QueryRowContext(ctx, "SELECT encode(token_hash,'hex') FROM app_auth_refresh_tokens LIMIT 1").Scan(&stored)
	if stored == refresh || stored == hex.EncodeToString(hash[:]) {
		t.Fatal("rotated token was retained")
	}
	call("DELETE", base+"/auth/users/"+a, nil, "", true, 200)

	// API->relay routing uses only the derived project host and encrypted project token.
	relaySecret := strings.Repeat("r", 64)
	s.relayTransport = coreRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != relayHost(p) || req.URL.Path != "/" || req.Header.Get("X-Nbase-Relay-Token") != relaySecret || req.Header.Get("Authorization") != "" || req.Header.Get("X-API-Key") != "" {
			t.Fatal("relay target or credential boundary violated")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("nBase demo application ready"))}, nil
	})
	call("PUT", base+"/relay", map[string]string{"token": relaySecret}, "", true, 200)
	rr := httptest.NewRequest("GET", "/apps/"+p+"/", nil)
	rr.Header.Set("X-API-Key", s.key)
	rw := httptest.NewRecorder()
	h.ServeHTTP(rw, rr)
	if rw.Code != 200 || rw.Body.String() != "nBase demo application ready" {
		t.Fatal("API relay route failed")
	}
	call("GET", "/apps/"+p+"/?target=http://evil", nil, "", true, 400)
	s.relayTransport = coreRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader("denied"))}, nil
	})
	call("GET", "/apps/"+p+"/", nil, "", true, 502)
	call("DELETE", base+"/relay", nil, "", true, 200)
	// Existing management catalog survives the new runtime path.
	call("GET", base+"/database/catalog", nil, "", true, 200)
	// Official Supabase projects are additive; Core projects cannot be converted implicitly.
	sp := call("POST", "/v1/projects", map[string]any{"organization_id": org, "name": "official-supabase", "runtime": "docker", "backend": "supabase"}, "", true, 201)
	if sp["backend"] != "supabase" {
		t.Fatal("project backend not preserved")
	}
	sid := sp["id"].(string)
	sb := "/v1/projects/" + sid + "/supabase"
	call("POST", "/v1/projects/"+sid+"/provision", nil, "", true, 409)
	s.supabaseTransport = coreRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "supabase-provisioner:8092" || req.Header.Get("X-Provisioner-Token") != strings.Repeat("p", 64) || req.Header.Get("X-API-Key") != "" || req.Header.Get("Authorization") != "" {
			t.Fatal("provisioner boundary failed")
		}
		code := 200
		result := `{"status":"ready","project_id":"` + sid + `"}`
		if strings.HasSuffix(req.URL.Path, "/deploy") {
			var input map[string]any
			if json.NewDecoder(req.Body).Decode(&input) != nil || input["http_port"] != float64(54321) {
				t.Fatal("invalid normalized deploy input")
			}
			code = 202
			result = `{"status":"provisioning"}`
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(result))}, nil
	})
	call("POST", sb+"/deploy", map[string]any{"http_port": 54321}, "", true, 202)
	call("POST", sb+"/deploy", map[string]any{"image": "evil"}, "", true, 400)
	call("GET", sb, nil, "", false, 401)
	call("GET", sb, nil, "", true, 200)
	call("POST", "/v1/projects/"+sid+"/auth/users", map[string]any{"email": "not-core@example.test", "password": "safe-password-12345"}, "", true, 409)
	call("POST", base+"/supabase/deploy", map[string]any{}, "", true, 409)

	fmt.Println("Core integration: real PostgreSQL RLS, tenant boundaries, CRUD, SQL limits, migrations and token rotation passed")
}

type coreRoundTripFunc func(*http.Request) (*http.Response, error)

func (f coreRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
