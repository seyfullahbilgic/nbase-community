package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestStudioCacheScope(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, cache string
		status                    int
		cookie, wantCache         bool
	}{
		{"bundle", "GET", "/_next/static/chunks/abc123.js", "public, max-age=31536000, immutable", 200, false, true},
		{"font", "HEAD", "/_next/static/media/abc.woff2", "public, max-age=31536000, immutable", 200, false, true},
		{"revalidation", "GET", "/_next/static/chunks/abc.js", "public, max-age=600, immutable", 304, false, true},
		{"HTML", "GET", "/project/default/editor", "public, max-age=600, immutable", 200, false, false},
		{"API", "GET", "/api/platform/profile", "public, max-age=600, immutable", 200, false, false},
		{"mutable", "GET", "/_next/static/chunks/abc.js", "public, max-age=600", 200, false, false},
		{"denied", "GET", "/_next/static/chunks/abc.js", "public, max-age=600, immutable", 403, false, false},
		{"cookie", "GET", "/_next/static/chunks/abc.js", "public, max-age=600, immutable", 200, true, false},
		{"upstream restriction", "GET", "/_next/static/chunks/abc.js", "no-store, max-age=600, immutable", 200, false, false},
		{"traversal", "GET", "/_next/static/../profile.js", "public, max-age=600, immutable", 200, false, false},
		{"mutation", "POST", "/_next/static/chunks/abc.js", "public, max-age=600, immutable", 200, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, tc.path, nil)
			resp := &http.Response{StatusCode: tc.status, Header: make(http.Header)}
			resp.Header.Set("Cache-Control", tc.cache)
			if tc.cookie {
				resp.Header.Set("Set-Cookie", "session=sensitive")
			}
			studioCachePolicy(resp, r)
			got := resp.Header.Get("Cache-Control")
			if tc.wantCache {
				if !strings.HasPrefix(got, "private,") || !strings.Contains(got, "immutable") || strings.Contains(got, "public") {
					t.Fatal(got)
				}
			} else if got != "no-store" {
				t.Fatal(got)
			}
		})
	}
}

func TestStudioTransportReusesConnections(t *testing.T) {
	var connections atomic.Int32
	upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "asset") }))
	upstream.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	upstream.Start()
	defer upstream.Close()
	s := &server{}
	for range 3 {
		req, _ := http.NewRequest("GET", upstream.URL, nil)
		resp, err := s.ipProxyTransport().RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	if connections.Load() != 1 {
		t.Fatalf("opened %d connections for three requests", connections.Load())
	}
}

func TestStudioCookieIsolation(t *testing.T) {
	in := httptest.NewRequest("GET", "/", nil)
	for _, name := range []string{"nbase_session", "nbase_studio", "nbase_oidc_state", "nbase_oidc_pending", "__Host-nbase_session", "__Secure-nbase_future", "CF_Authorization", "CF_Binding", "CF_AppSession", "studio_theme"} {
		in.AddCookie(&http.Cookie{Name: name, Value: "sensitive"})
	}
	for _, name := range []string{"CF-Access-Jwt-Assertion", "CF-Access-Authenticated-User-Email", "CF-Access-Client-Id", "CF-Access-Client-Secret"} {
		in.Header.Set(name, "sensitive")
	}
	in.Header.Set("apikey", "user-api-key")
	in.Header.Set("Authorization", "Bearer user-jwt")
	out := in.Clone(in.Context())
	isolateStudioCookies(out, in)
	if got := out.Header.Get("Cookie"); got != "studio_theme=sensitive" {
		t.Fatalf("platform cookie forwarded: %s", got)
	}
	for name := range out.Header {
		if strings.HasPrefix(strings.ToLower(name), "cf-access-") {
			t.Fatal("Access credentials forwarded to tenant")
		}
	}
	if out.Header.Get("apikey") != "user-api-key" || out.Header.Get("Authorization") != "Bearer user-jwt" || in.Header.Get("CF-Access-Client-Secret") != "sensitive" {
		t.Fatal("caller credentials changed or input mutated")
	}
	resp := &http.Response{Header: make(http.Header)}
	for _, value := range []string{"nbase_session=forged; Path=/", "nbase_studio=forged; Domain=example.com; Path=/", "nbase_oidc_pending=forged", "__Host-nbase_session=forged; Secure; Path=/", "CF_Authorization=forged; Domain=example.com; Path=/", "CF_Binding=forged; Path=/", "studio_theme=dark; Path=/", "malformed"} {
		resp.Header.Add("Set-Cookie", value)
	}
	resp.Header.Set("Clear-Site-Data", `"cookies", "storage"`)
	protectPlatformCookies(resp)
	if got := resp.Header.Values("Set-Cookie"); len(got) != 1 || got[0] != "studio_theme=dark; Path=/" {
		t.Fatalf("unsafe upstream cookies: %v", got)
	}
	if resp.Header.Get("Clear-Site-Data") != "" {
		t.Fatal("upstream can clear platform authentication cookies")
	}
	if !strings.Contains(in.Header.Get("Cookie"), "nbase_session") {
		t.Fatal("input request was mutated")
	}
}
