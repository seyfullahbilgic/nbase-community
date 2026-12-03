package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func (s *server) projectResourcePolicy(ctx context.Context, id string) (cloudResources, error) {
	var c cloudResources
	e := s.db.QueryRowContext(ctx, "SELECT p.memory_mb,p.cpu_millicores,p.backup_retention FROM projects pr JOIN organizations o ON o.id=pr.organization_id JOIN platform_plans p ON p.id=o.plan_id WHERE pr.id=$1::uuid AND NOT o.suspended", id).Scan(&c.MemoryMB, &c.CPUMillicores, &c.BackupRetention)
	return c, e
}
func decodeProjectConfiguration(id string, ciphertext []byte) (cloudConfiguration, error) {
	c := cloudConfiguration{}
	c.Auth.MFA = true
	c.Storage.Backend = "file"
	c.Storage.MaxFileBytes = 52428800
	if len(ciphertext) > 0 {
		raw, e := openCredential("project-configuration:"+id, ciphertext)
		if e != nil {
			return c, e
		}
		if e = json.Unmarshal([]byte(raw), &c); e != nil {
			return c, e
		}
	}
	return c, nil
}
func maskConfiguration(c cloudConfiguration) cloudConfiguration {
	if c.Auth.SMTP.Password != "" {
		c.Auth.SMTP.Password = "[configured]"
	}
	if c.Storage.SecretKey != "" {
		c.Storage.SecretKey = "[configured]"
	}
	if c.Storage.AccessKey != "" {
		c.Storage.AccessKey = "[configured]"
	}
	for key, value := range c.Auth.OAuth {
		if value.Secret != "" {
			value.Secret = "[configured]"
		}
		c.Auth.OAuth[key] = value
	}
	if c.Auth.SAML.PrivateKey != "" {
		c.Auth.SAML.PrivateKey = "[configured]"
	}
	if c.Auth.SAML.PrivateKeyNext != "" {
		c.Auth.SAML.PrivateKeyNext = "[configured]"
	}
	if c.Auth.Captcha.Secret != "" {
		c.Auth.Captcha.Secret = "[configured]"
	}
	for key, value := range c.Auth.SMS.Credentials {
		if value != "" {
			c.Auth.SMS.Credentials[key] = "[configured]"
		}
	}
	for key, hook := range c.Auth.Hooks {
		if len(hook.Secrets) > 0 {
			hook.Secrets = []string{"[configured]"}
		}
		c.Auth.Hooks[key] = hook
	}
	c.FunctionSecrets = nil
	return c
}
func mergeConfiguration(old, patch map[string]any) map[string]any {
	for key, value := range patch {
		if value == nil {
			delete(old, key)
			continue
		}
		if marker, ok := value.(string); ok && marker == "[configured]" {
			continue
		}
		if list, ok := value.([]any); ok && len(list) == 1 && list[0] == "[configured]" {
			continue
		}
		if child, ok := value.(map[string]any); ok {
			base, _ := old[key].(map[string]any)
			if base == nil {
				base = map[string]any{}
			}
			old[key] = mergeConfiguration(base, child)
		} else {
			old[key] = value
		}
	}
	return old
}
func (s *server) projectSettings(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	policy, e := s.projectResourcePolicy(ctx, id)
	if e != nil {
		fail(w, 403, "project unavailable or organization suspended")
		return
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "settings unavailable")
		return
	}
	defer tx.Rollback()
	var ciphertext []byte
	var revision, applied int64
	e = tx.QueryRowContext(ctx, "SELECT configuration_ciphertext,configuration_revision,applied_configuration_revision FROM projects WHERE id=$1::uuid AND backend='supabase' FOR UPDATE", id).Scan(&ciphertext, &revision, &applied)
	if e != nil {
		fail(w, 409, "Supabase project required")
		return
	}
	cfg, e := decodeProjectConfiguration(id, ciphertext)
	if e != nil {
		fail(w, 503, "configuration decryption failed")
		return
	}
	cfg.Resources = policy
	cfg.Revision = revision
	if r.Method == "GET" {
		respond(w, 200, map[string]any{"settings": maskConfiguration(cfg), "revision": revision, "applied_revision": applied})
		return
	}
	var patch map[string]any
	if !decode(w, r, &patch) {
		return
	}
	if patch == nil {
		fail(w, 400, "JSON object required")
		return
	}
	oldRaw, _ := json.Marshal(cfg)
	var old map[string]any
	json.Unmarshal(oldRaw, &old)
	merged := mergeConfiguration(old, patch)
	raw, e := json.Marshal(merged)
	if e != nil {
		fail(w, 400, "invalid settings")
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var next cloudConfiguration
	if decoder.Decode(&next) != nil {
		fail(w, 400, "unknown or invalid settings field")
		return
	}
	cfg = next
	if len(cfg.FunctionSecrets) > 0 {
		fail(w, 400, "use the project secrets endpoint")
		return
	}
	if cfg.PublicURL != "" && !actor(r).Admin && cfg.PublicURL != ipProjectURL(id) {
		u, _ := url.Parse(cfg.PublicURL)
		var verified bool
		if u == nil || s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM platform_domains WHERE project_id=$1::uuid AND hostname=$2 AND kind='api' AND verified)", id, u.Hostname()).Scan(&verified) != nil || !verified {
			fail(w, 400, "public_url must use a verified project API domain")
			return
		}
	}
	if cfg.Auth.SAML.Enabled && cfg.Auth.SAML.PrivateKey == "" {
		key, e := rsa.GenerateKey(rand.Reader, 2048)
		if e != nil {
			fail(w, 503, "SAML key generation unavailable")
			return
		}
		cfg.Auth.SAML.PrivateKey = base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(key))
	}
	cfg.Resources = policy
	cfg.Revision = 0
	if e = validateCloudConfiguration(cfg); e != nil {
		fail(w, 400, e.Error())
		return
	}
	raw, _ = json.Marshal(cfg)
	sealed, e := sealCredential("project-configuration:"+id, string(raw))
	if e != nil {
		fail(w, 503, "encryption unavailable")
		return
	}
	if tx.QueryRowContext(ctx, "UPDATE projects SET configuration_ciphertext=$2,configuration_revision=configuration_revision+1 WHERE id=$1::uuid RETURNING configuration_revision", id, sealed).Scan(&revision) != nil || tx.Commit() != nil {
		fail(w, 503, "settings persistence failed")
		return
	}
	respond(w, 200, map[string]any{"status": "saved_apply_configuration_required", "revision": revision})
}
func (s *server) loadProjectConfiguration(ctx context.Context, id string) (cloudConfiguration, error) {
	var b []byte
	var revision int64
	e := s.db.QueryRowContext(ctx, "SELECT configuration_ciphertext,configuration_revision FROM projects WHERE id=$1::uuid AND backend='supabase'", id).Scan(&b, &revision)
	if e != nil {
		return cloudConfiguration{}, e
	}
	cfg, e := decodeProjectConfiguration(id, b)
	if e != nil {
		return cfg, e
	}
	cfg.Resources, e = s.projectResourcePolicy(ctx, id)
	if e != nil {
		return cfg, e
	}
	cfg.Revision = revision
	cfg.FunctionSecrets = map[string]string{}
	rows, e := s.db.QueryContext(ctx, "SELECT name,ciphertext FROM platform_secrets WHERE project_id=$1::uuid", id)
	if e != nil {
		return cfg, e
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var encrypted []byte
		if e = rows.Scan(&name, &encrypted); e != nil {
			return cfg, e
		}
		plain, e := openCredential("project-secret:"+id+":"+name, encrypted)
		if e != nil {
			return cfg, e
		}
		cfg.FunctionSecrets[name] = plain
	}
	return cfg, rows.Err()
}
func (s *server) cloudRequest(ctx context.Context, id, method, path string, body io.Reader) (*http.Response, error) {
	token := os.Getenv("NBASE_PROVISIONER_TOKEN")
	if len(token) < 32 {
		return nil, fmt.Errorf("provisioner token missing")
	}
	req, e := http.NewRequestWithContext(ctx, method, "http://supabase-provisioner:8092/v1/stacks/"+strings.ToLower(id)+"/"+path, body)
	if e != nil {
		return nil, e
	}
	req.Header.Set("X-Provisioner-Token", token)
	req.Header.Set("Content-Type", "application/json")
	transport := s.supabaseTransport
	if transport == nil {
		transport = internalServiceTransport
	}
	return (&http.Client{Transport: transport, Timeout: 28 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
}
func (s *server) projectCloudOperation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var backend string
	if s.db.QueryRowContext(ctx, "SELECT backend FROM projects WHERE id=$1::uuid", id).Scan(&backend) != nil {
		fail(w, 404, "project not found")
		return
	}
	if backend != "supabase" {
		fail(w, 409, "Supabase project required")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/v1/projects/"+r.PathValue("id")+"/supabase/")
	var body io.Reader
	if path == "configure" {
		cfg, e := s.loadProjectConfiguration(ctx, id)
		if e != nil {
			fail(w, 503, "configuration unavailable")
			return
		}
		b, _ := json.Marshal(cfg)
		body = bytes.NewReader(b)
	} else if r.Method != "GET" && r.Method != "HEAD" && r.Method != "DELETE" {
		r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
		b, e := io.ReadAll(r.Body)
		if e != nil {
			fail(w, 413, "request exceeds 2 MiB")
			return
		}
		if !json.Valid(b) {
			fail(w, 400, "valid JSON required")
			return
		}
		body = bytes.NewReader(b)
	}
	if r.Method == "GET" && (path == "logs" || path == "metrics") {
		path += "?" + r.URL.RawQuery
	}
	resp, e := s.cloudRequest(ctx, id, r.Method, path, body)
	if e != nil {
		fail(w, 503, "provisioner unavailable")
		return
	}
	defer resp.Body.Close()
	data, e := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
	if e != nil || len(data) > 2<<20 || !json.Valid(data) {
		fail(w, 502, "invalid provisioner response")
		return
	}
	if resp.StatusCode == 200 && strings.HasPrefix(path, "metrics") {
		var sample struct {
			CPU     float64 `json:"cpu_percent"`
			Memory  int64   `json:"memory_bytes"`
			Storage int64   `json:"storage_bytes"`
		}
		if json.Unmarshal(data, &sample) == nil {
			s.db.ExecContext(ctx, "INSERT INTO project_usage(project_id,sampled_at,cpu_percent,memory_bytes,storage_bytes) VALUES($1::uuid,date_trunc('minute',now()),$2,$3,$4) ON CONFLICT DO NOTHING", id, sample.CPU, sample.Memory, sample.Storage)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	w.Write(data)
}
