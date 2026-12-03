package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIPAccessRequiresExplicitOrigin(t *testing.T) {
	t.Setenv("NBASE_IP_ACCESS", "enabled")
	t.Setenv("NBASE_INSECURE_HTTP", "enabled")
	for _, item := range []struct{ origin, want string }{{"http://192.0.2.10", "http://192.0.2.10:8081"}, {"http://[2001:db8::1]", "http://[2001:db8::1]:8081"}, {"https://192.0.2.10", ""}, {"http://attacker.test", ""}, {"http://user@192.0.2.10", ""}, {"http://192.0.2.10/path", ""}} {
		t.Setenv("NBASE_PUBLIC_ORIGIN", item.origin)
		if got := ipAccessOrigin("8081"); got != item.want {
			t.Fatalf("IP origin %q", got)
		}
	}
	t.Setenv("NBASE_PUBLIC_ORIGIN", "http://192.0.2.10")
	id := "11111111-1111-4111-8111-111111111111"
	if validateURL(ipProjectURL(id), true) != nil {
		t.Fatal("IP API URL rejected")
	}
	for _, bad := range []string{"http://192.0.2.11:8082/p/" + id, "http://192.0.2.10:8082/p/not-uuid", "http://192.0.2.10:8082/p/" + id + "?key=secret"} {
		if validateURL(bad, true) == nil {
			t.Fatal("unapproved URL accepted")
		}
	}
	s := &server{}
	for _, path := range []string{"/", "/v1/platform/me", "/p/" + id + "/project/default", "/p/" + id + "/rest/v1/../admin"} {
		w := httptest.NewRecorder()
		s.serveIPData(w, httptest.NewRequest("GET", "http://192.0.2.10:8082"+path, nil))
		if w.Code != 404 {
			t.Fatalf("management path exposed: %s", path)
		}
	}
	w := httptest.NewRecorder()
	s.serveIPStudio(w, httptest.NewRequest(http.MethodGet, "http://attacker.test:8081/", nil))
	if w.Code != 404 {
		t.Fatal("untrusted Host accepted")
	}
	t.Setenv("NBASE_IP_ACCESS", "disabled")
	if ipAccessOrigin("8081") != "" || validateURL("http://192.0.2.10:8082/p/"+id, true) == nil {
		t.Fatal("IP access enabled by default")
	}
}
