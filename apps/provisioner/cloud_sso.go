package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

type adminHTTPBuffer struct{ bytes.Buffer }

func (b *adminHTTPBuffer) Write(data []byte) (int, error) {
	if b.Len()+len(data) > 2<<20 {
		return 0, errors.New("project admin response exceeds limit")
	}
	return b.Buffer.Write(data)
}

// This helper has no host mounts, Docker socket or control-plane credentials. It
// can connect only to the project's owned internal network and fixed Auth service.
func (p *provisioner) authAdminRequest(ctx context.Context, dir, id, method, path string, body []byte) (int, []byte, error) {
	if !projectID.MatchString(id) || (path != "/admin/sso/providers" && (!strings.HasPrefix(path, "/admin/sso/providers/") || !projectID.MatchString(strings.TrimPrefix(path, "/admin/sso/providers/")))) {
		return 0, nil, errors.New("invalid project admin route")
	}
	network := stackName(id) + "_project"
	raw, e := p.run(ctx, dir, "--host=unix:///var/run/docker.sock", "network", "inspect", network, "--format", "{{json .Labels}}")
	var labels map[string]string
	if e != nil || json.Unmarshal(raw, &labels) != nil || labels["com.nbase.project"] != id || labels["com.docker.compose.project"] != stackName(id) {
		return 0, nil, errors.New("project network ownership mismatch")
	}
	env, e := readEnv(dir)
	if e != nil || env["SERVICE_ROLE_KEY"] == "" {
		return 0, nil, errors.New("project credentials unavailable")
	}
	if _, e = p.run(ctx, dir, "--host=unix:///var/run/docker.sock", "image", "inspect", "busybox:1.36"); e != nil {
		if _, e = p.run(ctx, dir, "--host=unix:///var/run/docker.sock", "pull", "busybox:1.36"); e != nil {
			return 0, nil, errors.New("admin helper unavailable")
		}
	}
	req, e := http.NewRequest(method, "http://auth:9999"+path, bytes.NewReader(body))
	if e != nil {
		return 0, nil, e
	}
	req.Close = true
	req.Header.Set("Authorization", "Bearer "+env["SERVICE_ROLE_KEY"])
	req.Header.Set("Content-Type", "application/json")
	var input bytes.Buffer
	if e = req.Write(&input); e != nil {
		return 0, nil, e
	}
	operation, e := randomUUID()
	if e != nil {
		return 0, nil, e
	}
	name := stackName(id) + "-auth-admin-" + operation
	args := []string{"--host=unix:///var/run/docker.sock", "run", "--rm", "--name", name, "--network", network, "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true", "--memory", "64m", "--cpus", "0.25", "--pids-limit", "32", "--label", "com.nbase.project=" + id, "--label", "com.nbase.kind=auth-admin-helper", "-i", "busybox:1.36", "nc", "-w", "12", "auth", "9999"}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		p.run(cleanup, dir, "--host=unix:///var/run/docker.sock", "rm", "-f", name)
	}()
	run := p.stream
	if run == nil {
		run = runDockerStream
	}
	var output adminHTTPBuffer
	if e = run(ctx, dir, args, &input, &output); e != nil {
		return 0, nil, errors.New("project Auth admin request failed")
	}
	response, e := http.ReadResponse(bufio.NewReader(bytes.NewReader(output.Bytes())), req)
	if e != nil {
		return 0, nil, errors.New("invalid project Auth response")
	}
	defer response.Body.Close()
	data, e := io.ReadAll(io.LimitReader(response.Body, 2<<20+1))
	if e != nil || len(data) > 2<<20 || !json.Valid(data) {
		return 0, nil, errors.New("invalid project Auth response")
	}
	return response.StatusCode, data, nil
}
func (p *provisioner) ssoProviders(w http.ResponseWriter, r *http.Request) {
	id, provider := r.PathValue("id"), r.PathValue("provider_id")
	if !projectID.MatchString(id) || provider != "" && !projectID.MatchString(provider) {
		fail(w, 400, "invalid project or provider UUID")
		return
	}
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	default:
		fail(w, 429, "project administration busy")
		return
	}
	dir := filepath.Join(p.root, id)
	cfg, e := readCloudConfiguration(dir)
	if e != nil || !cfg.Auth.SAML.Enabled {
		fail(w, 409, "enable and apply project SAML settings first")
		return
	}
	if r.Method != "GET" && r.Method != "POST" && r.Method != "PUT" && r.Method != "DELETE" {
		fail(w, 405, "unsupported method")
		return
	}
	if r.Method == "POST" && provider != "" || r.Method != "GET" && r.Method != "POST" && provider == "" {
		fail(w, 400, "invalid provider operation")
		return
	}
	if r.Method != "GET" {
		lock, e := lockProject(p.root, id)
		if e != nil {
			fail(w, 409, "project busy")
			return
		}
		defer lock.Close()
	}
	var body []byte
	if r.Method == "POST" || r.Method == "PUT" {
		var in struct {
			Type             string         `json:"type"`
			MetadataURL      string         `json:"metadata_url,omitempty"`
			MetadataXML      string         `json:"metadata_xml,omitempty"`
			Domains          []string       `json:"domains"`
			AttributeMapping map[string]any `json:"attribute_mapping,omitempty"`
			NameIDFormat     string         `json:"name_id_format,omitempty"`
			Disabled         *bool          `json:"disabled,omitempty"`
		}
		if !decodeCloud(w, r, &in, 1<<20) {
			return
		}
		if r.Method == "POST" && in.Type != "saml" || in.MetadataURL != "" && in.MetadataXML != "" {
			fail(w, 400, "SAML type and one metadata source required")
			return
		}
		if in.MetadataURL != "" {
			u, e := url.Parse(in.MetadataURL)
			if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
				fail(w, 400, "SAML metadata URL must use HTTPS")
				return
			}
		}
		if len(in.Domains) > 100 {
			fail(w, 400, "at most 100 SSO domains")
			return
		}
		for _, domain := range in.Domains {
			if !validAuthDomain(domain) {
				fail(w, 400, "invalid SSO domain")
				return
			}
		}
		body, _ = json.Marshal(in)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	path := "/admin/sso/providers"
	if provider != "" {
		path += "/" + provider
	}
	status, data, e := p.authAdminRequest(ctx, dir, id, r.Method, path, body)
	if e != nil {
		fail(w, 503, e.Error())
		return
	}
	if status >= 400 {
		fail(w, status, fmt.Sprintf("project Auth rejected the SAML operation (HTTP %d)", status))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(data)
}
