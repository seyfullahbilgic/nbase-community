package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestRelayBoundaries(t *testing.T) {
	token := strings.Repeat("a", 64)
	calls := 0
	h := relayHandler(token, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "http://unix/" || len(r.Header) != 0 {
			t.Fatal("relay leaked headers or changed fixed socket request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("nBase demo application ready"))}, nil
	}))
	for _, v := range []struct {
		method, path, token string
		want                int
	}{{"GET", "/", "", 401}, {"GET", "/", "wrong", 401}, {"GET", "/", token, 200}, {"GET", "/other", token, 404}, {"GET", "/?target=evil", token, 404}, {"POST", "/", token, 404}} {
		r := httptest.NewRequest(v.method, v.path, nil)
		r.Header.Set("X-Nbase-Relay-Token", v.token)
		r.Header.Set("Authorization", "Bearer sensitive")
		r.Header.Set("X-API-Key", "sensitive")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != v.want {
			t.Fatalf("status %d want %d", w.Code, v.want)
		}
	}
	if calls != 1 {
		t.Fatal("unauthorized request reached socket")
	}
}
func TestRelayResponseBound(t *testing.T) {
	token := strings.Repeat("a", 64)
	h := relayHandler(token, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", 4097)))}, nil
	}))
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Nbase-Relay-Token", token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 502 {
		t.Fatal("oversized response accepted")
	}
}
