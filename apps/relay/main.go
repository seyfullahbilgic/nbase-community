package main

import (
	"context"
	"crypto/subtle"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

// A narrowly scoped relay for one project socket. No Docker socket access,
// no tenant-network attachment, no arbitrary upstream URL or path.
func main() {
	token := os.Getenv("NBASE_RELAY_TOKEN")
	if len(token) < 32 {
		log.Fatal("NBASE_RELAY_TOKEN must be at least 32 characters")
	}
	socket := "/run/nbase-proxy/proxy.sock"
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "unix", socket)
	}, DisableKeepAlives: true, ResponseHeaderTimeout: 3 * time.Second}
	defer transport.CloseIdleConnections()
	handler := relayHandler(token, transport)
	srv := &http.Server{Addr: ":8091", Handler: handler, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 6 * time.Second, WriteTimeout: 6 * time.Second, IdleTimeout: 10 * time.Second}
	fmt.Println("nBase single-project relay listening on :8091")
	log.Fatal(srv.ListenAndServe())
}

func relayHandler(token string, transport http.RoundTripper) http.Handler {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/" || r.URL.RawQuery != "" {
			http.Error(w, "unsupported route", 404)
			return
		}
		supplied := r.Header.Get("X-Nbase-Relay-Token")
		if len(supplied) != len(token) || subtle.ConstantTimeCompare([]byte(supplied), []byte(token)) != 1 {
			http.Error(w, "unauthorized", 401)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "GET", "http://unix/", nil)
		if err != nil {
			http.Error(w, "invalid request", 500)
			return
		}
		response, err := transport.RoundTrip(req)
		if err != nil {
			http.Error(w, "project proxy unavailable", 503)
			return
		}
		defer response.Body.Close()
		if response.StatusCode != 200 {
			http.Error(w, "project proxy unhealthy", 502)
			return
		}
		body, err := io.ReadAll(io.LimitReader(response.Body, 4097))
		if err != nil || len(body) > 4096 {
			http.Error(w, "invalid upstream response", 502)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Nbase-Route", "project-socket-relay")
		w.WriteHeader(200)
		if _, err = w.Write(body); err != nil {
			log.Printf("relay copy error: %v", err)
		}
	})

	return handler
}
