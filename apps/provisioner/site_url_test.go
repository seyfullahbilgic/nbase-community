package main

import "testing"

func TestIPModeSiteURL(t *testing.T) {
	t.Setenv("NBASE_PUBLIC_ORIGIN", "http://192.168.100.230")
	t.Setenv("NBASE_IP_ACCESS", "enabled")
	if err := validateInput(stackInput{SiteURL: "http://192.168.100.230:3000"}); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"http://192.168.100.231:3000", "http://example.com:3000", "http://192.168.100.230:3000/path", "http://user@192.168.100.230:3000", "http://192.168.100.230:3000?redirect=1"} {
		if validateURL(raw, false) == nil {
			t.Fatalf("unsafe site URL accepted: %s", raw)
		}
	}
	t.Setenv("NBASE_IP_ACCESS", "disabled")
	if validateURL("http://192.168.100.230:3000", false) == nil {
		t.Fatal("IP HTTP accepted without opt-in")
	}
}
