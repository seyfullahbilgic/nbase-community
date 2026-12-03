package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

func main() {
	upstream := os.Getenv("UPSTREAM_APP")
	if !strings.HasPrefix(upstream, "nbase_app_") || len(upstream) != 42 {
		log.Fatal("invalid fixed app name")
	}
	for _, c := range strings.TrimPrefix(upstream, "nbase_app_") {
		if !strings.ContainsRune("0123456789abcdef", c) {
			log.Fatal("invalid app name")
		}
	}
	target := &url.URL{Scheme: "http", Host: upstream + ":8080"}
	mux := gatewayHandler(target, &http.Transport{DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext, DisableKeepAlives: true, ResponseHeaderTimeout: 3 * time.Second})
	srv := &http.Server{Addr: ":8081", Handler: mux, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 6 * time.Second, WriteTimeout: 6 * time.Second, IdleTimeout: 10 * time.Second}
	// Optional per-project Unix socket listener; requires a private volume mount.
	// Default remains TCP-only for backward compatibility.
	if os.Getenv("NBASE_GATEWAY_UNIX_SOCKET") == "enabled" {
		socketPath := "/run/nbase-proxy/proxy.sock"
		if err := os.Remove(socketPath); err != nil && !os.IsNotExist(err) {
			log.Fatal(err)
		}
		listener, err := net.Listen("unix", socketPath)
		if err != nil {
			log.Fatal(err)
		}
		if err := os.Chmod(socketPath, 0600); err != nil {
			listener.Close()
			log.Fatal(err)
		}
		defer os.Remove(socketPath)
		log.Fatal(srv.Serve(listener))
	}
	log.Fatal(srv.ListenAndServe())
}

func gatewayHandler(target *url.URL, transport http.RoundTripper) http.Handler {
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = transport
	proxy.Director = nil
	proxy.Rewrite = func(p *httputil.ProxyRequest) { p.SetURL(target) }
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) { http.Error(w, "upstream unavailable", 502) }
	proxy.ModifyResponse = func(resp *http.Response) error {
		resp.Header.Set("Cache-Control", "no-store")
		resp.Header.Set("X-Content-Type-Options", "nosniff")
		b, e := io.ReadAll(io.LimitReader(resp.Body, 4097))
		resp.Body.Close()
		if e != nil || len(b) > 4096 {
			return fmt.Errorf("invalid upstream response")
		}
		resp.Body = io.NopCloser(bytes.NewReader(b))
		resp.ContentLength = int64(len(b))
		resp.Header.Set("Content-Length", strconv.Itoa(len(b)))
		return nil
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" || r.URL.RawQuery != "" {
			http.Error(w, "unsupported path", 404)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		r = r.WithContext(ctx)
		r.Header.Del("X-API-Key")
		r.Header.Del("X-Worker-Token")
		r.Header.Del("Authorization")
		r.Header.Del("Cookie")
		r.Header.Del("Forwarded")
		r.Header.Del("X-Forwarded-For")
		r.Header.Del("X-Forwarded-Host")
		r.Header.Del("X-Forwarded-Proto")
		proxy.ServeHTTP(w, r)
	})

	return mux
}
