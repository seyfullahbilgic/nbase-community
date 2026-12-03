package main

import (
	"net/http"
	"os"
	"regexp"
	"strings"
)

var consolePathPattern = regexp.MustCompile(`^(/[a-zA-Z0-9_-]+)+$`)

func consolePath() string {
	path := os.Getenv("NBASE_CONSOLE_PATH")
	if path != "" && !consolePathPattern.MatchString(path) {
		panic("NBASE_CONSOLE_PATH must contain only nonempty alphanumeric path segments")
	}
	return path
}

func consoleURL() string {
	return strings.TrimRight(os.Getenv("NBASE_PUBLIC_ORIGIN"), "/") + consolePath()
}

// Keep the management API and its assets inside the configured public path.
// Health checks remain available to the internal container network.
func consoleHandler(next http.Handler) http.Handler {
	path := consolePath()
	if path == "" {
		return next
	}
	stripped := http.StripPrefix(path, next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == path {
			http.Redirect(w, r, path+"/", http.StatusPermanentRedirect)
			return
		}
		if !strings.HasPrefix(r.URL.Path, path+"/") {
			http.NotFound(w, r)
			return
		}
		stripped.ServeHTTP(w, r)
	})
}
