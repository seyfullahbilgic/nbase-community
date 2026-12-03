package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAuthRateLimitWindowAndForwarding(t *testing.T) {
	authLimits.Lock()
	previous, sweep := authLimits.entries, authLimits.nextSweep
	authLimits.entries = make(map[string]struct {
		count int
		until time.Time
	})
	authLimits.nextSweep = time.Now().Add(time.Minute)
	authLimits.Unlock()
	defer func() {
		authLimits.Lock()
		authLimits.entries, authLimits.nextSweep = previous, sweep
		authLimits.Unlock()
	}()
	handler := authRateLimit(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	request := func() int {
		r := httptest.NewRequest("POST", "/auth/login", nil)
		r.RemoteAddr = "192.0.2.1:1234"
		r.Header.Set("X-Forwarded-For", time.Now().String())
		w := httptest.NewRecorder()
		handler(w, r)
		return w.Code
	}
	for i := 0; i < 30; i++ {
		if got := request(); got != 204 {
			t.Fatalf("request %d: %d", i, got)
		}
	}
	if got := request(); got != 429 {
		t.Fatalf("spoofed forwarding bypassed limit: %d", got)
	}
	authLimits.Lock()
	v := authLimits.entries["192.0.2.1"]
	v.until = time.Now().Add(-time.Second)
	authLimits.entries["192.0.2.1"] = v
	authLimits.Unlock()
	// Expiry must reset this key even when the global sweep is not due.
	if got := request(); got != 204 {
		t.Fatalf("expired window did not reset: %d", got)
	}
}
