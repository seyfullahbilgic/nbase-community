package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestConsolePathIsolation(t *testing.T) {
	t.Setenv("NBASE_CONSOLE_PATH", "/console")
	h := consoleHandler((&server{}).handler())
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/", 404}, {"/v1/platform/config", 404}, {"/consoleevil/", 404},
		{"/console", 308}, {"/console/", 200}, {"/console/app.js", 200}, {"/healthz", 200},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.status {
			t.Fatalf("%s: got %d", tc.path, w.Code)
		}
		if tc.path == "/console/" && (!strings.Contains(w.Body.String(), `src="/console/app.js"`) || !strings.Contains(w.Body.String(), `name="nbase-console-path" content="/console"`)) {
			t.Fatal("console HTML has root-relative assets")
		}
	}
	if c := loginChallengeCookie("test", 300); c.Path != "/console/v1/platform/login" {
		t.Fatal("MFA cookie does not cover public endpoint")
	}
}

func TestHTTPSProjectAccessIsolation(t *testing.T) {
	t.Setenv("NBASE_PUBLIC_ORIGIN", "https://console.example.test")
	t.Setenv("NBASE_INSECURE_HTTP", "disabled")
	t.Setenv("NBASE_IP_ACCESS", "disabled")
	t.Setenv("NBASE_DATA_ORIGIN", "https://data.example.test")
	t.Setenv("NBASE_STUDIO_ORIGIN", "https://studio.example.test")
	if ipAccessOrigin("8081") != "https://studio.example.test" {
		t.Fatal("HTTPS Studio unavailable")
	}
	id := "11111111-1111-4111-8111-111111111111"
	if validateURL(ipProjectURL(id), true) != nil {
		t.Fatal("HTTPS tenant API URL rejected")
	}
	s := &server{}
	for _, target := range []string{"https://data.example.test/v1/platform/me", "https://evil.test/p/" + id + "/rest/v1/"} {
		w := httptest.NewRecorder()
		s.serveIPData(w, httptest.NewRequest(http.MethodGet, target, nil))
		if w.Code != 404 {
			t.Fatal("management or foreign host accepted")
		}
	}
	for _, origin := range []string{"http://studio.example.test", "https://console.example.test", "https://studio.example.test/path", "https://user@studio.example.test"} {
		t.Setenv("NBASE_STUDIO_ORIGIN", origin)
		if ipAccessOrigin("8081") != "" {
			t.Fatalf("unsafe origin: %s", origin)
		}
	}
}
