package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testProject = "11111111-1111-4111-8111-111111111111"
const testUser = "22222222-2222-4222-8222-222222222222"

func TestJWTBoundaries(t *testing.T) {
	t.Setenv("NBASE_CORE_KEY", strings.Repeat("ab", 32))
	token, e := signAuthToken(testProject, testUser)
	if e != nil {
		t.Fatal(e)
	}
	c, e := verifyAuthToken(token, testProject)
	if e != nil || c.Subject != testUser {
		t.Fatal("JWT verification failed")
	}
	for _, v := range []struct{ token, project string }{{token, testUser}, {token + "x", testProject}, {"eyJhbGciOiJub25lIn0.e30.", testProject}, {strings.Repeat("x", 2049), testProject}} {
		if _, e = verifyAuthToken(v.token, v.project); e == nil {
			t.Fatal("accepted invalid JWT")
		}
	}
	t.Setenv("NBASE_CORE_KEY", strings.Repeat("cd", 32))
	if _, e = verifyAuthToken(token, testProject); e == nil {
		t.Fatal("accepted wrong signing key")
	}
}
func TestCredentialEncryption(t *testing.T) {
	t.Setenv("NBASE_CORE_KEY", strings.Repeat("ab", 32))
	a, e := sealCredential(testProject, "sensitive")
	if e != nil {
		t.Fatal(e)
	}
	v, e := openCredential(testProject, a)
	if e != nil || v != "sensitive" {
		t.Fatal("credential round trip")
	}
	if _, e = openCredential(testUser, a); e == nil {
		t.Fatal("cross-project credential accepted")
	}
	a[len(a)-1] ^= 1
	if _, e = openCredential(testProject, a); e == nil {
		t.Fatal("tampered credential accepted")
	}
}
func TestRandomAuthToken(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		v, e := randomAuthToken()
		b, err := hex.DecodeString(v)
		if e != nil || err != nil || len(b) != 32 || seen[v] {
			t.Fatal("invalid random token")
		}
		seen[v] = true
	}
}
func TestDataQueryInjectionBoundaries(t *testing.T) {
	for _, v := range []struct {
		method, table, id string
		body              map[string]any
	}{{"GET", "x;DROP TABLE users", "", nil}, {"GET", "nbase_tenant_migrations", "", nil}, {"DELETE", "notes", "", nil}, {"PATCH", "notes", testUser, map[string]any{"owner_id": testUser}}, {"POST", "notes", "", map[string]any{"x) VALUES (1);--": "bad"}}, {"GET", "notes", "' OR true--", nil}} {
		if _, _, e := dataQuery(v.method, v.table, v.id, v.body, 100); e == nil {
			t.Fatal("unsafe query accepted")
		}
	}
	q, args, e := dataQuery("POST", "notes", "", map[string]any{"title": "'); DROP TABLE notes;--"}, 100)
	if e != nil || strings.Contains(q, "DROP") || len(args) != 1 {
		t.Fatal("values not parameterized")
	}
}
func TestCoreDisabledAndAuthorization(t *testing.T) {
	t.Setenv("NBASE_CORE_BACKEND", "")
	t.Setenv("NBASE_EXPERIMENTAL_APP_AUTH", "")
	s := &server{key: strings.Repeat("k", 32)}
	h := s.handler()
	r := httptest.NewRequest("POST", "/v1/projects/"+testProject+"/auth/token", strings.NewReader(`{}`))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 405 && w.Code != 404 {
		t.Fatalf("disabled auth status %d", w.Code)
	}
	t.Setenv("NBASE_CORE_BACKEND", "enabled")
	h = s.handler()
	r = httptest.NewRequest("POST", "/v1/projects/"+testProject+"/database/initialize", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("admin authorization bypass")
	}
	empty := &server{}
	w = httptest.NewRecorder()
	empty.authorize(func(w http.ResponseWriter, r *http.Request) {})(w, r)
	if w.Code != 401 {
		t.Fatal("empty key bypass")
	}
}

func TestDestructiveRoutesDisabled(t *testing.T) {
	t.Setenv("NBASE_CORE_BACKEND", "enabled")
	t.Setenv("NBASE_ENABLE_UNSAFE_SQL", "")
	s := &server{key: strings.Repeat("k", 32)}
	for _, path := range []string{"/database/migrations", "/database/tables/notes"} {
		method := "POST"
		if strings.Contains(path, "tables") {
			method = "DELETE"
		}
		req := httptest.NewRequest(method, "/v1/projects/"+testProject+path, nil)
		req.Header.Set("X-API-Key", s.key)
		res := httptest.NewRecorder()
		s.handler().ServeHTTP(res, req)
		if res.Code != 404 && res.Code != 405 {
			t.Fatal("unsafe endpoint enabled by default", res.Code)
		}
	}
}

func TestAuthenticationRateLimit(t *testing.T) {
	h := authRateLimit(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	for i := 0; i < 31; i++ {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = "198.51.100.123:1234"
		w := httptest.NewRecorder()
		h(w, r)
		want := 204
		if i == 30 {
			want = 429
		}
		if w.Code != want {
			t.Fatalf("rate limit request %d status %d", i, w.Code)
		}
	}
}

func TestJWTExpiryAndFutureIssue(t *testing.T) {
	t.Setenv("NBASE_CORE_KEY", strings.Repeat("ab", 32))
	for _, offset := range []int64{-7200, 7200} {
		now := time.Now().Unix() + offset
		claims := authClaims{Subject: testUser, Project: testProject, Issuer: "nbase", ID: strings.Repeat("1", 64), Issued: now, Expires: now + 3600}
		raw, _ := json.Marshal(claims)
		payload := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9." + base64.RawURLEncoding.EncodeToString(raw)
		key, _ := signingKey(testProject)
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(payload))
		token := payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
		if _, err := verifyAuthToken(token, testProject); err == nil {
			t.Fatal("accepted expired or future-issued JWT")
		}
	}
}
