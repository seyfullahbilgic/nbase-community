package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	jose "github.com/go-jose/go-jose/v4"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeOIDCProvider struct {
	server                           *httptest.Server
	mu                               sync.Mutex
	key                              *rsa.PrivateKey
	nonce, challenge, email, subject string
	badNonce, badAudience            bool
}

func startFakeOIDC(t *testing.T) *fakeOIDCProvider {
	t.Helper()
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	f := &fakeOIDCProvider{key: key}
	mux := http.NewServeMux()
	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]any{"issuer": f.server.URL, "authorization_endpoint": f.server.URL + "/authorize", "token_endpoint": f.server.URL + "/token", "jwks_uri": f.server.URL + "/keys", "response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &f.key.PublicKey, KeyID: "fixture", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		client, secret, ok := r.BasicAuth()
		if !ok {
			client = r.Form.Get("client_id")
			secret = r.Form.Get("client_secret")
		}
		if client != "fixture-client" || secret != "fixture-client-secret" {
			fail(w, 401, "invalid client")
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge {
			fail(w, 401, "invalid PKCE verifier")
			return
		}
		nonce := f.nonce
		if f.badNonce {
			nonce = "wrong-nonce"
		}
		audience := "fixture-client"
		if f.badAudience {
			audience = "wrong-client"
		}
		claims := map[string]any{"iss": f.server.URL, "aud": audience, "sub": f.subject, "email": f.email, "email_verified": true, "name": "SSO fixture", "nonce": nonce, "exp": time.Now().Add(10 * time.Minute).Unix(), "iat": time.Now().Unix()}
		raw, _ := json.Marshal(claims)
		signer, e := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: f.key}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "fixture"))
		if e != nil {
			fail(w, 500, "signer failed")
			return
		}
		signed, e := signer.Sign(raw)
		if e != nil {
			fail(w, 500, "signer failed")
			return
		}
		encoded, e := signed.CompactSerialize()
		if e != nil {
			fail(w, 500, "signer failed")
			return
		}
		respond(w, 200, map[string]any{"access_token": "fixture-provider-access", "token_type": "Bearer", "expires_in": 3600, "id_token": encoded})
	})
	return f
}
func performOIDC(t *testing.T, h http.Handler, provider *fakeOIDCProvider, session testPlatformSession, email, subject string, link bool, badNonce, badAudience bool, want int) *httptest.ResponseRecorder {
	t.Helper()
	target := "/v1/platform/sso/start"
	if link {
		target += "?link=1"
	}
	r := httptest.NewRequest("GET", target, nil)
	r.RemoteAddr = "198.51.100.100:1234"
	if session.cookie != nil {
		r.AddCookie(session.cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 302 {
		t.Fatalf("SSO start status %d", w.Code)
	}
	parsed, e := url.Parse(w.Header().Get("Location"))
	if e != nil {
		t.Fatal(e)
	}
	query := parsed.Query()
	if query.Get("code_challenge_method") != "S256" || query.Get("nonce") == "" {
		t.Fatal("PKCE or nonce absent")
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].SameSite != http.SameSiteLaxMode || !cookies[0].HttpOnly {
		t.Fatal("unsafe OIDC state cookie")
	}
	provider.mu.Lock()
	provider.nonce = query.Get("nonce")
	provider.challenge = query.Get("code_challenge")
	provider.email = email
	provider.subject = subject
	provider.badNonce = badNonce
	provider.badAudience = badAudience
	provider.mu.Unlock()
	callback := "/v1/platform/sso/callback?code=fixture-code&state=" + url.QueryEscape(query.Get("state"))
	r = httptest.NewRequest("GET", callback, nil)
	r.RemoteAddr = "198.51.100.101:1234"
	r.AddCookie(cookies[0])
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	if out.Code != want {
		var failure map[string]any
		json.Unmarshal(out.Body.Bytes(), &failure)
		t.Fatalf("SSO callback status %d want %d: %v", out.Code, want, failure["error"])
	}
	// The authorization state cannot be replayed even if the first login failed.
	replay := httptest.NewRequest("GET", callback, nil)
	replay.RemoteAddr = "198.51.100.102:1234"
	replay.AddCookie(cookies[0])
	replayed := httptest.NewRecorder()
	h.ServeHTTP(replayed, replay)
	if replayed.Code != 401 {
		t.Fatal("OIDC state replay accepted")
	}
	return out
}
func responseCookie(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == name && cookie.MaxAge >= 0 {
			return cookie
		}
	}
	return nil
}
func TestOIDCOriginAndStudioFramePolicy(t *testing.T) {
	t.Setenv("NBASE_INSECURE_HTTP", "")
	for _, raw := range []string{"http://public.example.test", "https://user:password@example.test", "https://example.test/#bad", "https://example.test/?bad"} {
		if oidcOrigin(raw, true) {
			t.Fatal("unsafe identity origin accepted")
		}
	}
	t.Setenv("NBASE_PUBLIC_ORIGIN", "https://console.example.test")
	if !strings.Contains(studioFramePolicy(), "frame-ancestors https://console.example.test") {
		t.Fatal("Studio cannot embed in configured platform")
	}
	t.Setenv("NBASE_PUBLIC_ORIGIN", "https://example.test; script-src *")
	if !strings.Contains(studioFramePolicy(), "frame-ancestors 'none'") {
		t.Fatal("CSP origin injection accepted")
	}
}

func TestStudioEmbeddingPreservesUpstreamCSP(t *testing.T) {
	t.Setenv("NBASE_PUBLIC_ORIGIN", "https://console.example.test")
	policy := mergeStudioPolicy("script-src 'self'; style-src 'self'; frame-ancestors 'none'; base-uri 'none'")
	if !strings.Contains(policy, "script-src 'self'") || !strings.Contains(policy, "base-uri 'none'") || !strings.Contains(policy, "frame-ancestors https://console.example.test") || strings.Contains(policy, "frame-ancestors 'none'") {
		t.Fatal("Studio embedding weakened unrelated upstream CSP restrictions")
	}
}
