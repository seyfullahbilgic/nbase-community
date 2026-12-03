package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

type edgeDomain struct {
	Hostname string `json:"hostname"`
	Kind     string `json:"kind"`
}

var edgeLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func edgeHostname(host string) bool {
	if len(host) > 253 || !strings.Contains(host, ".") || net.ParseIP(host) != nil || strings.HasSuffix(host, ".") {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !edgeLabel.MatchString(label) {
			return false
		}
	}
	return true
}
func edgeRootHostname() string {
	u, e := url.Parse(os.Getenv("NBASE_PUBLIC_ORIGIN"))
	if e != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}
func (p *provisioner) controlContainers(ctx context.Context, dir, service string) ([]string, error) {
	project := os.Getenv("NBASE_CONTROL_COMPOSE_PROJECT")
	if project == "" {
		project = "docker"
	}
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`).MatchString(project) {
		return nil, errors.New("invalid control-plane project name")
	}
	raw, e := p.run(ctx, dir, "--host=unix:///var/run/docker.sock", "ps", "--filter", "label=com.docker.compose.project="+project, "--filter", "label=com.docker.compose.service="+service, "--filter", "label=com.nbase.control-plane="+project, "--format", "{{.ID}}")
	if e != nil {
		return nil, e
	}
	ids := strings.Fields(string(raw))
	for _, id := range ids {
		if !regexp.MustCompile(`^[0-9a-f]{12,64}$`).MatchString(id) {
			return nil, errors.New("invalid control-plane container identity")
		}
	}
	if len(ids) == 0 {
		return nil, errors.New("control-plane service not found")
	}
	return ids, nil
}
func (p *provisioner) connectIngress(ctx context.Context, dir, id string) error {
	network := stackName(id) + "_ingress"
	raw, e := p.run(ctx, dir, "--host=unix:///var/run/docker.sock", "network", "inspect", network, "--format", "{{json .}}")
	if e != nil {
		return errors.New("project ingress network unavailable")
	}
	var info struct {
		Labels     map[string]string
		Containers map[string]json.RawMessage
	}
	if json.Unmarshal(raw, &info) != nil || info.Labels["com.nbase.project"] != id || info.Labels["com.docker.compose.project"] != stackName(id) {
		return errors.New("project ingress ownership mismatch")
	}
	for _, service := range []string{"api", "edge"} {
		ids, e := p.controlContainers(ctx, dir, service)
		if e != nil {
			return e
		}
		for _, container := range ids {
			connected := false
			for current := range info.Containers {
				if strings.HasPrefix(current, container) {
					connected = true
				}
			}
			if !connected {
				if _, e = p.run(ctx, dir, "--host=unix:///var/run/docker.sock", "network", "connect", network, container); e != nil {
					return fmt.Errorf("cannot attach trusted %s to project ingress", service)
				}
			}
		}
	}
	return nil
}
func buildEdgeConfig(projects map[string][]edgeDomain) (map[string]any, error) {
	return buildEdgeConfigMaintenance(projects, nil)
}
func buildEdgeConfigMaintenance(projects map[string][]edgeDomain, maintenance map[string]bool) (map[string]any, error) {
	root := edgeRootHostname()
	if !edgeHostname(root) {
		return nil, errors.New("NBASE_PUBLIC_ORIGIN must be the platform HTTPS origin")
	}
	routes := []any{}
	hosts := map[string]string{root: "platform"}
	appendRoute := func(host, upstream string, strip bool) {
		headers := map[string]any{}
		if strip {
			headers["request"] = map[string]any{"delete": []string{"X-API-Key", "X-Provisioner-Token", "X-Worker-Token"}}
		}
		routes = append(routes, map[string]any{"match": []any{map[string]any{"host": []string{host}}}, "handle": []any{map[string]any{"handler": "reverse_proxy", "upstreams": []any{map[string]any{"dial": upstream}}, "headers": headers}}, "terminal": true})
	}
	appendRoute(root, "api:8080", false)
	ids := []string{}
	for id := range projects {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if !projectID.MatchString(id) {
			return nil, errors.New("invalid edge project")
		}
		for _, domain := range projects[id] {
			if !edgeHostname(domain.Hostname) || domain.Kind != "api" && domain.Kind != "studio" {
				return nil, errors.New("invalid edge domain")
			}
			if owner, exists := hosts[domain.Hostname]; exists && owner != id {
				return nil, errors.New("hostname belongs to another project or platform")
			}
			hosts[domain.Hostname] = id
			upstream := "api:8080"
			if domain.Kind == "api" {
				upstream = stackName(id) + "-api-gw-1:8000"
			}
			if maintenance[id] {
				routes = append(routes, map[string]any{"match": []any{map[string]any{"host": []string{domain.Hostname}}}, "handle": []any{map[string]any{"handler": "static_response", "status_code": 503, "body": "Project maintenance in progress", "headers": map[string]any{"Retry-After": []string{"60"}}}}, "terminal": true})
			} else {
				appendRoute(domain.Hostname, upstream, domain.Kind == "api")
			}
		}
	}
	apps := map[string]any{"http": map[string]any{"servers": map[string]any{"public": map[string]any{"listen": []string{":443"}, "routes": routes}}}}
	if email := os.Getenv("NBASE_ACME_EMAIL"); email != "" {
		issuer := map[string]any{"module": "acme", "email": email}
		if directory := os.Getenv("NBASE_ACME_DIRECTORY"); directory != "" {
			u, e := url.Parse(directory)
			if e != nil || u.Scheme != "https" || u.Host == "" {
				return nil, errors.New("ACME directory must use HTTPS")
			}
			issuer["ca"] = directory
		}
		apps["tls"] = map[string]any{"automation": map[string]any{"policies": []any{map[string]any{"issuers": []any{issuer}}}}}
	}
	return map[string]any{"admin": map[string]any{"listen": "unix//run/nbase-edge/admin.sock"}, "apps": apps}, nil
}
func (p *provisioner) syncEdge(ctx context.Context, id string, domains []edgeDomain) error {
	if os.Getenv("NBASE_EDGE_ENABLED") != "enabled" {
		return errors.New("edge routing is disabled by the host operator")
	}
	if len(domains) > 10 {
		return errors.New("at most 10 project domains")
	}
	dir := filepath.Join(p.root, id)
	if _, e := readState(dir); e != nil {
		return errors.New("stack not found")
	}
	if len(domains) > 0 {
		if e := p.connectIngress(ctx, dir, id); e != nil {
			return e
		}
	}
	root := filepath.Join(p.root, "edge")
	if e := noSymlinks(root); e != nil {
		return e
	}
	if e := os.MkdirAll(root, 0700); e != nil {
		return e
	}
	lockPath := filepath.Join(root, "edge.lock")
	if e := noSymlinks(lockPath); e != nil {
		return e
	}
	lock, e := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return e
	}
	defer lock.Close()
	if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); e != nil {
		return e
	}
	entries, e := os.ReadDir(root)
	if e != nil {
		return e
	}
	all := map[string][]edgeDomain{}
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".json")
		if !projectID.MatchString(name) {
			continue
		}
		path := filepath.Join(root, entry.Name())
		if e = noSymlinks(path); e != nil {
			return e
		}
		raw, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		var values []edgeDomain
		if json.Unmarshal(raw, &values) != nil {
			return errors.New("invalid persisted edge state")
		}
		all[name] = values
	}
	all[id] = domains
	maintenance := map[string]bool{}
	for project := range all {
		var enabled bool
		if raw, e := os.ReadFile(filepath.Join(root, "maintenance-"+project+".json")); e == nil {
			json.Unmarshal(raw, &enabled)
		}
		var suspended bool
		if raw, e := os.ReadFile(filepath.Join(root, "suspended-"+project+".json")); e == nil {
			json.Unmarshal(raw, &suspended)
		}
		maintenance[project] = enabled || suspended
	}
	config, e := buildEdgeConfigMaintenance(all, maintenance)
	if e != nil {
		return e
	}
	raw, _ := json.Marshal(config)
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	var previousDigest string
	if prior, e := os.ReadFile(filepath.Join(root, "routing-digest.json")); e == nil {
		json.Unmarshal(prior, &previousDigest)
	}
	if previousDigest == digest {
		return atomicJSON(filepath.Join(root, id+".json"), domains)
	}
	request, e := http.NewRequestWithContext(ctx, "POST", "http://localhost/load", bytes.NewReader(raw))
	if e != nil {
		return e
	}
	request.Header.Set("Content-Type", "application/json")
	client := &http.Client{Transport: &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", "/run/nbase-edge/admin.sock")
	}}, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(request)
	if e != nil {
		return errors.New("Caddy admin API unavailable")
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		return errors.New("Caddy rejected routing configuration")
	}
	if e = atomicJSON(filepath.Join(root, id+".json"), domains); e != nil {
		return e
	}
	return atomicJSON(filepath.Join(root, "routing-digest.json"), digest)
}
func (p *provisioner) edgeAction(w http.ResponseWriter, r *http.Request, id, action string) bool {
	if action == "studio-credentials" {
		if r.Method != "GET" {
			fail(w, 405, "GET required")
			return true
		}
		env, e := readEnv(filepath.Join(p.root, id))
		if e != nil {
			fail(w, 404, "stack not found")
			return true
		}
		if env["DASHBOARD_USERNAME"] == "" || env["DASHBOARD_PASSWORD"] == "" {
			fail(w, 503, "Studio credential state is incomplete; restore existing credentials")
			return true
		}
		writeJSON(w, 200, map[string]string{"username": env["DASHBOARD_USERNAME"], "password": env["DASHBOARD_PASSWORD"]})
		return true
	}
	if action != "domains" {
		return false
	}
	if r.Method != "POST" {
		fail(w, 405, "POST required")
		return true
	}
	var in struct {
		Domains   []edgeDomain `json:"domains"`
		Suspended *bool        `json:"suspended"`
	}
	if !decodeCloud(w, r, &in, 8192) {
		return true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if in.Suspended != nil {
		root := filepath.Join(p.root, "edge")
		if e := noSymlinks(root); e != nil {
			fail(w, 409, "unsafe edge state")
			return true
		}
		if e := os.MkdirAll(root, 0700); e != nil {
			fail(w, 503, "edge persistence unavailable")
			return true
		}
		if e := atomicJSON(filepath.Join(root, "suspended-"+id+".json"), *in.Suspended); e != nil {
			fail(w, 503, "edge persistence unavailable")
			return true
		}
	}
	if e := p.syncEdge(ctx, id, in.Domains); e != nil {
		fail(w, 409, e.Error())
		return true
	}
	writeJSON(w, 200, map[string]string{"status": "edge_configuration_applied", "tls": "certificate issuance depends on DNS and ACME reachability"})
	return true
}

func (p *provisioner) edgeMaintenance(ctx context.Context, id string, enabled bool) error {
	root := filepath.Join(p.root, "edge")
	if os.Getenv("NBASE_IP_ACCESS") == "enabled" {
		if e := noSymlinks(root); e != nil {
			return e
		}
		if e := os.MkdirAll(root, 0700); e != nil {
			return e
		}
		return atomicJSON(filepath.Join(root, "maintenance-"+id+".json"), enabled)
	}
	domainFile := filepath.Join(root, id+".json")
	raw, e := os.ReadFile(domainFile)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	var domains []edgeDomain
	if json.Unmarshal(raw, &domains) != nil {
		return errors.New("invalid edge state")
	}
	if len(domains) == 0 {
		return nil
	}
	if os.Getenv("NBASE_EDGE_ENABLED") != "enabled" {
		return errors.New("active public routes require an enabled edge controller for safe maintenance")
	}
	if e = noSymlinks(root); e != nil {
		return e
	}
	if e = atomicJSON(filepath.Join(root, "maintenance-"+id+".json"), enabled); e != nil {
		return e
	}
	return p.syncEdge(ctx, id, domains)
}
