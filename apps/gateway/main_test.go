package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestGatewayBoundary(t *testing.T) {
	calls := 0
	h := gatewayHandler(&url.URL{Scheme: "http", Host: "nbase_app_00000000000000000000000000000000:8080"}, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "nbase_app_00000000000000000000000000000000:8080" || r.URL.Path != "/" {
			t.Fatal("target changed")
		}
		for _, k := range []string{"Authorization", "X-API-Key", "X-Worker-Token", "Cookie", "Forwarded", "X-Forwarded-Host", "X-Forwarded-For"} {
			if r.Header.Get(k) != "" {
				t.Fatalf("forwarded sensitive header %s", k)
			}
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("ready"))}, nil
	}))
	for _, v := range []struct {
		method, path string
		want         int
	}{{"GET", "/", 200}, {"GET", "/other", 404}, {"GET", "/?target=http://evil", 404}, {"POST", "/", 405}} {
		r := httptest.NewRequest(v.method, v.path, nil)
		for _, k := range []string{"Authorization", "X-API-Key", "X-Worker-Token", "Cookie", "Forwarded", "X-Forwarded-Host", "X-Forwarded-For"} {
			r.Header.Set(k, "secret")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != v.want {
			t.Fatalf("status %d want %d", w.Code, v.want)
		}
	}
	if calls != 1 {
		t.Fatal("unsupported requests reached upstream")
	}
}
func TestGatewayResponseBound(t *testing.T) {
	h := gatewayHandler(&url.URL{Scheme: "http", Host: "fixed"}, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(strings.Repeat("x", 4097)))}, nil
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 502 {
		t.Fatal("oversized response accepted")
	}
}
