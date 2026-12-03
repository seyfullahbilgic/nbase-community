package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

//go:embed all:upstream dependencies
var upstream embed.FS

func secureRoot(root string) error {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return errors.New("state root must be a clean absolute path")
	}
	if e := noSymlinks(root); e != nil {
		return e
	}
	if e := os.MkdirAll(root, 0700); e != nil {
		return e
	}
	info, e := os.Stat(root)
	if e != nil {
		return e
	}
	if info.Mode().Perm()&0077 != 0 {
		return errors.New("state root must have mode 0700")
	}
	return nil
}
func noSymlinks(path string) error {
	for p := path; p != "/" && p != "."; p = filepath.Dir(p) {
		i, e := os.Lstat(p)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return e
		}
		if i.Mode()&os.ModeSymlink != 0 {
			return errors.New("symlink in state path")
		}
	}
	return nil
}
func lockProject(root, id string) (*os.File, error) {
	if !projectID.MatchString(id) {
		return nil, errors.New("invalid UUID")
	}
	dir := filepath.Join(root, id)
	if e := noSymlinks(dir); e != nil {
		return nil, e
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	path := filepath.Join(dir, "operation.lock")
	if e := noSymlinks(path); e != nil {
		return nil, e
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		return nil, e
	}
	return f, nil
}
func atomicJSON(path string, value any) error {
	if e := noSymlinks(path); e != nil {
		return e
	}
	b, e := json.MarshalIndent(value, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".state-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if e = f.Chmod(0600); e != nil {
		f.Close()
		return e
	}
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}
func saveState(dir string, s stackState) error {
	s.Updated = time.Now().UTC()
	e := atomicJSON(filepath.Join(dir, "state.json"), s)
	if e == nil {
		saveOperation(dir, s)
	}
	return e
}
func readState(dir string) (stackState, error) {
	var s stackState
	p := filepath.Join(dir, "state.json")
	if e := noSymlinks(p); e != nil {
		return s, e
	}
	b, e := os.ReadFile(p)
	if e != nil {
		return s, e
	}
	e = json.Unmarshal(b, &s)
	return s, e
}
func readEnv(dir string) (map[string]string, error) {
	p := filepath.Join(dir, ".env")
	if e := noSymlinks(p); e != nil {
		return nil, e
	}
	b, e := os.ReadFile(p)
	if e != nil {
		return nil, e
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok {
			out[k] = v
		}
	}
	return out, nil
}
func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	return hex.EncodeToString(b), nil
}
func legacyJWT(secret, role, id string) (string, error) {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	now := time.Now().Unix()
	b, e := json.Marshal(map[string]any{"role": role, "iss": "supabase", "ref": id, "iat": now, "exp": now + 5*365*86400})
	if e != nil {
		return "", e
	}
	p := header + "." + base64.RawURLEncoding.EncodeToString(b)
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(p))
	return p + "." + base64.RawURLEncoding.EncodeToString(h.Sum(nil)), nil
}
func validateURL(raw string, public bool) error {
	if raw == "" {
		return nil
	}
	u, e := url.Parse(raw)
	if e == nil && public {
		origin, err := url.Parse(os.Getenv("NBASE_DATA_ORIGIN"))
		id := strings.TrimPrefix(u.Path, "/p/")
		matched, _ := regexp.MatchString(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`, id)
		if err == nil && origin.Scheme == "https" && origin.Host != "" && origin.Path == "" && origin.User == nil && u.Scheme == "https" && u.Host == origin.Host && u.Path == "/p/"+id && matched && u.User == nil && u.RawQuery == "" && u.Fragment == "" {
			return nil
		}
	}
	if e == nil && public && os.Getenv("NBASE_IP_ACCESS") == "enabled" {
		origin, err := url.Parse(os.Getenv("NBASE_PUBLIC_ORIGIN"))
		path := strings.TrimPrefix(u.Path, "/p/")
		if err == nil && origin.Scheme == "http" && net.ParseIP(origin.Hostname()) != nil && u.Scheme == "http" && u.Host == net.JoinHostPort(origin.Hostname(), "8082") && u.Path == "/p/"+path && len(path) == 36 && u.User == nil && u.RawQuery == "" && u.Fragment == "" {
			if matched, _ := regexp.MatchString(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`, path); matched {
				return nil
			}
		}
	}
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("URL must be an origin without credentials, query or path")
	}
	allowedIPHTTP := false
	if os.Getenv("NBASE_IP_ACCESS") == "enabled" {
		origin, err := url.Parse(os.Getenv("NBASE_PUBLIC_ORIGIN"))
		allowedIPHTTP = err == nil && origin.Scheme == "http" && net.ParseIP(origin.Hostname()) != nil && u.Hostname() == origin.Hostname()
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || allowedIPHTTP)) {
		return errors.New("HTTPS required except localhost")
	}
	if strings.ContainsAny(raw, "|$`&;<>\r\n'\"\\") {
		return errors.New("unsupported URL characters")
	}
	return nil
}
func validateInput(in stackInput) error {
	if e := validateURL(in.PublicURL, true); e != nil {
		return e
	}
	if e := validateURL(in.SiteURL, false); e != nil {
		return e
	}
	if in.HTTPPort != 0 && (in.HTTPPort < 1024 || in.HTTPPort > 65535) {
		return errors.New("http_port must be 1024-65535")
	}
	return nil
}
func (p *provisioner) prepare(dir, id string, in stackInput) error {
	if e := validateInput(in); e != nil {
		return e
	}
	existing, readErr := readEnv(dir)
	if readErr != nil && !os.IsNotExist(readErr) {
		return errors.New("existing credentials cannot be read safely")
	}
	if readErr == nil {
		if state, e := readState(dir); e == nil {
			if _, e = loadRelease(state.Upstream); e != nil {
				return errors.New("current release is no longer trusted by this controller")
			}
		}
		if in.PublicURL != "" && strings.TrimRight(in.PublicURL, "/") != existing["SUPABASE_PUBLIC_URL"] {
			return errors.New("existing endpoint cannot be changed by deploy")
		}
		if in.SiteURL != "" && strings.TrimRight(in.SiteURL, "/") != existing["SITE_URL"] {
			return errors.New("existing site URL cannot be changed by deploy")
		}
		if in.HTTPPort != 0 && strconv.Itoa(in.HTTPPort) != existing["NBASE_HTTP_PORT"] {
			return errors.New("existing port cannot be changed by deploy")
		}
		if existing["JWT_SECRET"] == "" || existing["POSTGRES_PASSWORD"] == "" {
			return errors.New("incomplete credential state; recovery required")
		}
		if _, e := readState(dir); os.IsNotExist(e) {
			if _, e = os.Stat(filepath.Join(dir, "compose.json")); e != nil {
				return errors.New("incomplete compose state; recovery required")
			}
			return repairStackMetadata(dir, id, existing)
		} else if e != nil {
			return errors.New("existing project state cannot be read safely")
		}
		return nil
	}
	env := map[string]string{
		"POSTGRES_HOST":                 "db",
		"POSTGRES_PORT":                 "5432",
		"POSTGRES_DB":                   "postgres",
		"JWT_EXPIRY":                    "3600",
		"DASHBOARD_USERNAME":            "nbase",
		"STUDIO_DEFAULT_ORGANIZATION":   "nBase",
		"STUDIO_DEFAULT_PROJECT":        id,
		"SITE_URL":                      "http://localhost:3000",
		"DISABLE_SIGNUP":                "true",
		"ENABLE_EMAIL_SIGNUP":           "true",
		"ENABLE_EMAIL_AUTOCONFIRM":      "false",
		"ENABLE_ANONYMOUS_USERS":        "false",
		"ENABLE_PHONE_SIGNUP":           "false",
		"ENABLE_PHONE_AUTOCONFIRM":      "false",
		"SMTP_PORT":                     "25",
		"SMTP_HOST":                     "",
		"SMTP_ADMIN_EMAIL":              "admin@localhost",
		"SMTP_USER":                     "",
		"SMTP_PASS":                     "",
		"SMTP_SENDER_NAME":              "nBase",
		"MAILER_URLPATHS_INVITE":        "/auth/v1/verify",
		"MAILER_URLPATHS_CONFIRMATION":  "/auth/v1/verify",
		"MAILER_URLPATHS_RECOVERY":      "/auth/v1/verify",
		"MAILER_URLPATHS_EMAIL_CHANGE":  "/auth/v1/verify",
		"ADDITIONAL_REDIRECT_URLS":      "",
		"FUNCTIONS_VERIFY_JWT":          "true",
		"PGRST_DB_SCHEMAS":              "public,graphql_public",
		"PGRST_DB_MAX_ROWS":             "1000",
		"PGRST_DB_EXTRA_SEARCH_PATH":    "public",
		"POOLER_PROXY_PORT_TRANSACTION": "6543",
		"POOLER_DEFAULT_POOL_SIZE":      "10",
		"POOLER_MAX_CLIENT_CONN":        "100",
		"POOLER_DB_POOL_SIZE":           "5",
		"POOLER_TENANT_ID": strings.ReplaceAll(id,
			"-",
			""),
		"STORAGE_TENANT_ID":           id,
		"GLOBAL_S3_BUCKET":            id,
		"REGION":                      "local",
		"IMGPROXY_AUTO_WEBP":          "true",
		"OPENAI_API_KEY":              "",
		"SUPABASE_PUBLISHABLE_KEY":    "",
		"SUPABASE_SECRET_KEY":         "",
		"JWT_KEYS":                    "",
		"JWT_JWKS":                    "",
		"ANON_KEY_ASYMMETRIC":         "",
		"SERVICE_ROLE_KEY_ASYMMETRIC": "",
	}
	for key, n := range map[string]int{"POSTGRES_PASSWORD": 32, "JWT_SECRET": 32, "DASHBOARD_PASSWORD": 32, "SECRET_KEY_BASE": 64, "REALTIME_DB_ENC_KEY": 8, "VAULT_ENC_KEY": 16, "PG_META_CRYPTO_KEY": 32, "S3_PROTOCOL_ACCESS_KEY_ID": 16, "S3_PROTOCOL_ACCESS_KEY_SECRET": 32} {
		v, e := randomHex(n)
		if e != nil {
			return e
		}
		env[key] = v
	}
	var e error
	env["ANON_KEY"], e = legacyJWT(env["JWT_SECRET"], "anon", id)
	if e != nil {
		return e
	}
	env["SERVICE_ROLE_KEY"], e = legacyJWT(env["JWT_SECRET"], "service_role", id)
	if e != nil {
		return e
	}
	port := in.HTTPPort
	if port == 0 {
		listener, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			return e
		}
		port = listener.Addr().(*net.TCPAddr).Port
		listener.Close()
	}
	env["NBASE_HTTP_PORT"] = strconv.Itoa(port)
	env["SUPABASE_PUBLIC_URL"] = "http://127.0.0.1:" + strconv.Itoa(port)
	if os.Getenv("NBASE_IP_ACCESS") == "enabled" {
		if origin, e := url.Parse(os.Getenv("NBASE_PUBLIC_ORIGIN")); e == nil && origin.Scheme == "http" && net.ParseIP(origin.Hostname()) != nil {
			env["SUPABASE_PUBLIC_URL"] = "http://" + net.JoinHostPort(origin.Hostname(), "8082") + "/p/" + id
		}
	}
	if origin := os.Getenv("NBASE_DATA_ORIGIN"); origin != "" {
		env["SUPABASE_PUBLIC_URL"] = origin + "/p/" + id
	}
	if in.PublicURL != "" {
		env["SUPABASE_PUBLIC_URL"] = strings.TrimRight(in.PublicURL, "/")
	}
	if in.SiteURL != "" {
		env["SITE_URL"] = strings.TrimRight(in.SiteURL, "/")
	}
	env["API_EXTERNAL_URL"] = env["SUPABASE_PUBLIC_URL"] + "/auth/v1"
	if e = extractAssets(dir); e != nil {
		return e
	}
	cfg, _ := readCloudConfiguration(dir)
	if in.MemoryMB > 0 {
		cfg.Resources.MemoryMB = in.MemoryMB
	}
	if in.CPUMillicores > 0 {
		cfg.Resources.CPUMillicores = in.CPUMillicores
	}
	if e = validateCloudConfiguration(cfg); e != nil {
		return e
	}
	config, e := renderStack(dir, id, env)
	if e != nil {
		return e
	}
	applyCloudConfiguration(config, cfg)
	if e = atomicJSON(filepath.Join(dir, "configuration.json"), cfg); e != nil {
		return e
	}
	if e = atomicJSON(filepath.Join(dir, "compose.json"), config); e != nil {
		return e
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%s\n", k, env[k])
	}
	path := filepath.Join(dir, ".env")
	if e = noSymlinks(path); e != nil {
		return e
	}
	temp, e := os.CreateTemp(dir, ".credentials-*")
	if e != nil {
		return e
	}
	defer os.Remove(temp.Name())
	if e = temp.Chmod(0600); e != nil {
		temp.Close()
		return e
	}
	if _, e = temp.WriteString(b.String()); e != nil {
		temp.Close()
		return e
	}
	if e = temp.Sync(); e != nil {
		temp.Close()
		return e
	}
	if e = temp.Close(); e != nil {
		return e
	}
	if e = os.Link(temp.Name(), path); e != nil {
		return e
	}

	return saveState(dir, stackState{ProjectID: id, Status: "created", Upstream: upstreamCommit, Endpoint: env["SUPABASE_PUBLIC_URL"]})
}
func extractAssets(dir string) error {
	version := upstreamCommit
	if state, e := readState(dir); e == nil && state.Upstream != "" {
		version = state.Upstream
	}
	return extractReleaseAssets(dir, version)
}
func installRuntimeDependencies(dir string) error {
	var e error

	e = fs.WalkDir(upstream, "dependencies/jose", func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		target := filepath.Join(dir, "assets/volumes/functions", path)
		if e = noSymlinks(target); e != nil {
			return e
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		b, e := upstream.ReadFile(path)
		if e != nil {
			return e
		}
		return os.WriteFile(target, b, 0644)
	})
	if e != nil {
		return e
	}
	health := filepath.Join(dir, "assets/volumes/functions/nbase-health")
	if e = noSymlinks(health); e != nil {
		return e
	}
	if e = os.MkdirAll(health, 0755); e != nil {
		return e
	}
	return os.WriteFile(filepath.Join(health, "index.ts"), []byte(`Deno.serve(() => Response.json({status:"ok",service:"nbase-edge"}));`), 0644)
}
