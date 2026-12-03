package main

import (
	"net"
	"net/http"
	"strings"
	"time"
)

// Pool connections by upstream host. Session checks and credentials still run
// for every request; only TCP connections, never authorization, are reused.
var internalServiceTransport = &http.Transport{
	Proxy:        nil,
	DialContext:  (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	MaxIdleConns: 128, MaxIdleConnsPerHost: 16,
	IdleConnTimeout: 90 * time.Second, ResponseHeaderTimeout: 25 * time.Second,
}

func studioStaticAsset(r *http.Request) bool {
	if (r.Method != "GET" && r.Method != "HEAD") || !strings.HasPrefix(r.URL.Path, "/_next/static/") || strings.Contains(r.URL.Path, "..") {
		return false
	}
	for _, suffix := range []string{".js", ".css", ".woff", ".woff2", ".ttf", ".otf"} {
		if strings.HasSuffix(r.URL.Path, suffix) {
			return true
		}
	}
	return false
}

func studioCachePolicy(resp *http.Response, r *http.Request) {
	upstream := resp.Header.Get("Cache-Control")
	// Only versioned static files explicitly marked immutable by upstream can
	// be kept in the browser. HTML, API responses, errors and cookies stay private.
	if studioStaticAsset(r) && (resp.StatusCode == 200 || resp.StatusCode == 304) && len(resp.Header.Values("Set-Cookie")) == 0 {
		directives := []string{"private"}
		immutable, maxAge, restricted := false, false, false
		for _, raw := range strings.Split(upstream, ",") {
			d := strings.TrimSpace(raw)
			lower := strings.ToLower(d)
			immutable = immutable || lower == "immutable"
			maxAge = maxAge || strings.HasPrefix(lower, "max-age=")
			restricted = restricted || lower == "no-store" || strings.HasPrefix(lower, "no-cache")
			if lower != "public" && lower != "private" && !strings.HasPrefix(lower, "s-maxage=") && d != "" {
				directives = append(directives, d)
			}
		}
		if immutable && maxAge && !restricted {
			resp.Header.Set("Cache-Control", strings.Join(directives, ", "))
			return
		}
	}
	resp.Header.Set("Cache-Control", "no-store")
}

// Tenant upstreams must neither receive nor replace platform or Access authentication.
func platformCookie(name string) bool {
	return strings.HasPrefix(name, "CF_") || strings.HasPrefix(name, "nbase_") || strings.HasPrefix(name, "__Host-nbase_") || strings.HasPrefix(name, "__Secure-nbase_")
}

func isolateStudioCookies(out, in *http.Request) {
	stripCloudflareAccessHeaders(out)
	out.Header.Del("Cookie")
	for _, cookie := range in.Cookies() {
		if !platformCookie(cookie.Name) {
			out.AddCookie(cookie)
		}
	}
}

func protectPlatformCookies(resp *http.Response) {
	values := resp.Header.Values("Set-Cookie")
	resp.Header.Del("Set-Cookie")
	for _, value := range values {
		cookie, err := http.ParseSetCookie(value)
		if err == nil && !platformCookie(cookie.Name) {
			resp.Header.Add("Set-Cookie", value)
		}
	}
	// "cookies" also clears cookies shared by other origins under the same host/domain.
	resp.Header.Del("Clear-Site-Data")
}

// Access assertions and service credentials belong to the edge/control boundary,
// never to project containers. Supabase apikey/Authorization remain untouched.
func stripCloudflareAccessHeaders(request *http.Request) {
	for name := range request.Header {
		if strings.HasPrefix(strings.ToLower(name), "cf-access-") {
			request.Header.Del(name)
		}
	}
}
