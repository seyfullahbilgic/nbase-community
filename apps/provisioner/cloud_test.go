package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCloudConfigurationIsolation(t *testing.T) {
	p := &provisioner{root: t.TempDir()}
	dir := filepath.Join(p.root, fixtureID)
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15431}); e != nil {
		t.Fatal(e)
	}
	cfg := cloudConfiguration{Resources: cloudResources{MemoryMB: 8192, CPUMillicores: 2000, BackupRetention: 3}, FunctionSecrets: map[string]string{"MY_KEY": "literal-$VALUE-${HOME}"}}
	cfg.Auth.SMTP.Password = "mail-${PASSWORD}"
	rendered, e := renderStack(dir, fixtureID, mustEnv(t, dir))
	if e != nil {
		t.Fatal(e)
	}
	applyCloudConfiguration(rendered, cfg)
	services := rendered["services"].(map[string]any)
	var memory int64
	var cpu float64
	for name, value := range services {
		service := value.(map[string]any)
		memory += service["mem_limit"].(int64)
		cpu += service["cpus"].(float64)
		env := service["environment"].(map[string]any)
		if name != "functions" && env["MY_KEY"] != nil {
			t.Fatal("function secret crossed service boundary")
		}
		if name == "functions" && env["MY_KEY"] != "literal-$$VALUE-$${HOME}" {
			t.Fatal("Compose interpolation not escaped")
		}
	}
	if memory > 8192*1024*1024 || cpu > 2.00001 {
		t.Fatal("resource plan exceeded")
	}
	if _, ok := rendered["networks"].(map[string]any)["egress"]; ok {
		t.Fatal("egress enabled by default")
	}
	cfg.NetworkEgress = true
	t.Setenv("NBASE_ALLOW_PROJECT_EGRESS", "disabled")
	if validateCloudConfiguration(cfg) == nil {
		t.Fatal("operator egress gate bypassed")
	}
	cfg.DatabaseEgress = true
	cfg.NetworkEgress = false
	if validateCloudConfiguration(cfg) == nil {
		t.Fatal("database egress bypassed network review")
	}
	cfg.NetworkEgress = true
	t.Setenv("NBASE_ALLOW_PROJECT_EGRESS", "enabled")
	withDatabase, e := renderStack(dir, fixtureID, mustEnv(t, dir))
	if e != nil {
		t.Fatal(e)
	}
	applyCloudConfiguration(withDatabase, cfg)
	networks := withDatabase["services"].(map[string]any)["db"].(map[string]any)["networks"].(map[string]any)
	if _, ok := networks["egress"]; !ok {
		t.Fatal("reviewed database webhook egress not applied")
	}
	for _, name := range []string{"../bad", "main", "dependencies", "nbase-health", "UPPER", "x/y"} {
		if validFunctionName(name) {
			t.Fatal("protected function accepted")
		}
	}
}
func mustEnv(t *testing.T, dir string) map[string]string {
	t.Helper()
	env, e := readEnv(dir)
	if e != nil {
		t.Fatal(e)
	}
	return env
}
func TestCloudEdgeFailClosed(t *testing.T) {
	t.Setenv("NBASE_PUBLIC_ORIGIN", "https://console.example.test")
	config, e := buildEdgeConfigMaintenance(map[string][]edgeDomain{fixtureID: {{Hostname: "api.example.test", Kind: "api"}, {Hostname: "studio.example.test", Kind: "studio"}}}, map[string]bool{fixtureID: true})
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(config)
	if !bytes.Contains(raw, []byte("unix//run/nbase-edge/admin.sock")) || bytes.Contains(raw, []byte("0.0.0.0:2019")) {
		t.Fatal("edge admin exposed on project network")
	}
	if !bytes.Contains(raw, []byte("Project maintenance")) {
		t.Fatal("maintenance route absent")
	}
	_, e = buildEdgeConfig(map[string][]edgeDomain{fixtureID: {{Hostname: "console.example.test", Kind: "api"}}})
	if e == nil {
		t.Fatal("platform hostname hijack")
	}
	_, e = buildEdgeConfig(map[string][]edgeDomain{fixtureID: {{Hostname: "api.example.test", Kind: "api"}}, fixtureOther: {{Hostname: "api.example.test", Kind: "api"}}})
	if e == nil {
		t.Fatal("cross-project hostname collision")
	}
}
func TestCloudReleaseAndS3Guards(t *testing.T) {
	for _, id := range []string{"../escape", strings.Repeat("f", 40)} {
		if _, e := loadRelease(id); e == nil {
			t.Fatal("untrusted release accepted")
		}
	}
	if _, e := releaseCompose(upstreamCommit); e != nil {
		t.Fatal(e)
	}
	t.Setenv("NBASE_BACKUP_S3_ENDPOINT", "http://public.example.test")
	if _, e := backupRemote(); e == nil {
		t.Fatal("plaintext remote backup endpoint accepted")
	}
	path := filepath.Join(t.TempDir(), "source.ts")
	if e := atomicSource(path, []byte("v1")); e != nil {
		t.Fatal(e)
	}
	if e := atomicSource(path, []byte("v2")); e != nil {
		t.Fatal(e)
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "v2" {
		t.Fatal("source replacement failed")
	}
}

func TestGeneratedCaddyConfig(t *testing.T) {
	if os.Getenv("NBASE_TEST_CADDY") != "1" {
		t.Skip("requires local Docker and pinned Caddy image")
	}
	t.Setenv("NBASE_PUBLIC_ORIGIN", "https://console.example.test")
	t.Setenv("NBASE_ACME_EMAIL", "operator@example.test")
	config, e := buildEdgeConfigMaintenance(map[string][]edgeDomain{fixtureID: {{Hostname: "api.example.test", Kind: "api"}, {Hostname: "studio.example.test", Kind: "studio"}}}, map[string]bool{fixtureID: true})
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	filename := filepath.Join(dir, "caddy.json")
	if e := atomicJSON(filename, config); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, e := runDocker(ctx, dir, "--host=unix:///var/run/docker.sock", "run", "--rm", "--network", "none", "--mount", "type=bind,src="+filename+",dst=/etc/caddy/test.json,readonly", "caddy:2.10.2-alpine", "caddy", "validate", "--config", "/etc/caddy/test.json")
	if e != nil {
		t.Fatalf("generated Caddy JSON rejected: %s", out)
	}
}

func TestCentralLogParsingAndRedaction(t *testing.T) {
	budget := 10000
	raw := "2026-10-30T12:00:00.123Z ERROR Bearer abcdefghijklmnopqrstuvwxyz\n2026-10-30T12:00:01Z debug test\nnot-a-timestamp ignored\n2026-10-30T12:00:02Z np_" + strings.Repeat("a", 64) + "\n"
	entries := parseCollectedLogs("auth", raw, &budget)
	if len(entries) != 3 || entries[0].Severity != "error" || entries[1].Severity != "debug" {
		t.Fatal("log parsing failed")
	}
	b, _ := json.Marshal(entries)
	if strings.Contains(string(b), "abcdefghijklmnopqrstuvwxyz") || strings.Contains(string(b), strings.Repeat("a", 64)) {
		t.Fatal("token retained in central log")
	}
	budget = 1
	if len(parseCollectedLogs("auth", raw, &budget)) != 0 {
		t.Fatal("log response budget exceeded")
	}
}

func TestMultiFileFunctionPackage(t *testing.T) {
	root := filepath.Join(t.TempDir(), "example")
	files := map[string]string{"index.ts": "import {value} from './lib/value.ts'; Deno.serve(()=>new Response(value));", "lib/value.ts": "export const value='one'"}
	if e := replaceFunctionFiles(root, files); e != nil {
		t.Fatal(e)
	}
	read, e := readFunctionFiles(root)
	if e != nil || len(read) != 2 || read["lib/value.ts"] != files["lib/value.ts"] {
		t.Fatal("multi-file roundtrip failed")
	}
	if e := replaceFunctionFiles(root, map[string]string{"index.ts": "Deno.serve(()=>new Response('two'))"}); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(root, "lib/value.ts")); !os.IsNotExist(e) {
		t.Fatal("stale dependency retained")
	}
	for _, bad := range []map[string]string{{"index.ts": "safe", "../escape.ts": "bad"}, {"index.ts": "safe", "lib/.env": "bad"}, {"index.ts": "safe", "lib/socket": "bad"}, {"other.ts": "missing entry"}} {
		if replaceFunctionFiles(root, bad) == nil {
			t.Fatal("invalid package accepted")
		}
	}
	read, e = readFunctionFiles(root)
	if e != nil || !strings.Contains(read["index.ts"], "two") {
		t.Fatal("rejected update mutated source")
	}
	if e := os.Symlink("/tmp", filepath.Join(root, "link")); e != nil {
		t.Fatal(e)
	}
	if _, e := readFunctionFiles(root); e == nil {
		t.Fatal("source symlink accepted")
	}
}

func TestProjectMigrationSQLGuards(t *testing.T) {
	source := "CREATE TABLE example(value text); INSERT INTO example VALUES ('quote $$ \\\\ marker');"
	script, e := migrationBatchSQL([]projectMigration{{Version: "20260101000001", Name: "example", SQL: source}})
	if e != nil || strings.Contains(script, source) || !strings.Contains(script, "BEGIN;") || !strings.Contains(script, "REVOKE ALL ON SCHEMA") {
		t.Fatal("migration script framing failed")
	}
	for _, items := range [][]projectMigration{{}, {{Version: "1';DROP SCHEMA public;--", Name: "bad", SQL: "SELECT 1"}}, {{Version: "1", Name: "one", SQL: "SELECT 1"}, {Version: "1", Name: "duplicate", SQL: "SELECT 2"}}} {
		if _, e := migrationBatchSQL(items); e == nil {
			t.Fatal("invalid migration metadata accepted")
		}
	}
}
func TestProjectMigrationTransactions(t *testing.T) {
	if os.Getenv("NBASE_TEST_DOCKER") != "1" {
		t.Skip("requires disposable PostgreSQL Docker test")
	}
	key, e := randomHex(32)
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("POSTGRES_PASSWORD", key)
	random, e := randomHex(8)
	if e != nil {
		t.Fatal(e)
	}
	name := "nbase-migration-test-" + random
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, e = runDocker(ctx, dir, "--host=unix:///var/run/docker.sock", "run", "-d", "--name", name, "-e", "POSTGRES_PASSWORD", "postgres:17-alpine"); e != nil {
		t.Fatal("disposable PostgreSQL start failed")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		runDocker(cleanup, dir, "--host=unix:///var/run/docker.sock", "rm", "-fv", name)
	}()
	ready := false
	for attempt := 0; attempt < 100; attempt++ {
		if _, e = runDocker(ctx, dir, "--host=unix:///var/run/docker.sock", "exec", name, "pg_isready", "-h", "127.0.0.1", "-U", "postgres"); e == nil {
			ready = true
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !ready {
		t.Fatal("PostgreSQL readiness failed")
	}
	apply := func(items []projectMigration) error {
		script, e := migrationBatchSQL(items)
		if e != nil {
			return e
		}
		return runDockerStream(ctx, dir, []string{"--host=unix:///var/run/docker.sock", "exec", "-i", name, "psql", "-U", "postgres", "-v", "ON_ERROR_STOP=1"}, strings.NewReader(script), discardMigrationOutput{})
	}
	first := projectMigration{Version: "20260101000001", Name: "first", SQL: "CREATE TABLE migration_probe(value text); INSERT INTO migration_probe VALUES('initial');"}
	if e = apply([]projectMigration{first}); e != nil {
		t.Fatal("multi-statement migration failed")
	}
	if e = apply([]projectMigration{first}); e != nil {
		t.Fatal("idempotent migration retry failed")
	}
	changed := first
	changed.SQL = "SELECT 1"
	if apply([]projectMigration{changed}) == nil {
		t.Fatal("changed checksum accepted")
	}
	bad := []projectMigration{{Version: "20260101000002", Name: "change", SQL: "UPDATE migration_probe SET value='mutated'"}, {Version: "20260101000003", Name: "broken", SQL: "SELECT * FROM nonexistent_migration_fixture"}}
	if apply(bad) == nil {
		t.Fatal("broken migration batch succeeded")
	}
	raw, e := runDocker(ctx, dir, "--host=unix:///var/run/docker.sock", "exec", name, "psql", "-U", "postgres", "-At", "-c", "SELECT value FROM migration_probe")
	if e != nil || strings.TrimSpace(string(raw)) != "initial" {
		t.Fatal("failed batch was not rolled back")
	}
	if apply([]projectMigration{{Version: "20260101000004", Name: "escape", SQL: "COMMIT; UPDATE migration_probe SET value='escaped'"}}) == nil {
		t.Fatal("transaction escape accepted")
	}
}

func TestAdvancedAuthConfiguration(t *testing.T) {
	p := testProvisioner(t)
	dir := filepath.Join(p.root, fixtureID)
	os.Mkdir(dir, 0700)
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15431}); e != nil {
		t.Fatal(e)
	}
	cfg, e := readCloudConfiguration(dir)
	if e != nil {
		t.Fatal(e)
	}
	cfg.NetworkEgress = true
	t.Setenv("NBASE_ALLOW_PROJECT_EGRESS", "enabled")
	cfg.Auth.Captcha = cloudCaptcha{Enabled: true, Provider: "turnstile", Secret: "fixture-${SECRET}"}
	cfg.Auth.SMS = cloudSMS{Enabled: true, MFA: true, Provider: "twilio", Credentials: map[string]string{"account_sid": "fixture-sid", "auth_token": "fixture-token", "message_service_sid": "fixture-service"}}
	cfg.Auth.Sessions = cloudSessions{SinglePerUser: true, TimeboxSeconds: 3600}
	cfg.Auth.WebAuthn = cloudWebAuthn{Passkeys: true, MFA: true, RPID: "app.example.test", RPDisplayName: "Example", Origins: []string{"https://app.example.test"}}
	cfg.Auth.Hooks = map[string]cloudHook{"custom_access_token": {Enabled: true, URI: "pg-functions://postgres/public/custom_hook"}}
	if e := validateCloudConfiguration(cfg); e != nil {
		t.Fatal(e)
	}
	rendered, e := renderStack(dir, fixtureID, mustEnv(t, dir))
	if e != nil {
		t.Fatal(e)
	}
	applyCloudConfiguration(rendered, cfg)
	auth := rendered["services"].(map[string]any)["auth"].(map[string]any)["environment"].(map[string]any)
	for key, want := range map[string]any{"GOTRUE_EXTERNAL_PHONE_ENABLED": "true", "GOTRUE_SMS_TWILIO_AUTH_TOKEN": "fixture-token", "GOTRUE_SECURITY_CAPTCHA_SECRET": "fixture-$${SECRET}", "GOTRUE_PASSKEY_ENABLED": "true", "GOTRUE_MFA_WEB_AUTHN_ENROLL_ENABLED": "true", "GOTRUE_SESSIONS_TIMEBOX": "3600s", "GOTRUE_HOOK_CUSTOM_ACCESS_TOKEN_URI": "pg-functions://postgres/public/custom_hook"} {
		if auth[key] != want {
			t.Fatalf("incorrect GoTrue configuration for %s", key)
		}
	}
	cfg.Auth.Hooks["custom_access_token"] = cloudHook{Enabled: true, URI: "file:///etc/passwd"}
	if validateCloudConfiguration(cfg) == nil {
		t.Fatal("file Auth hook accepted")
	}
	cfg.Auth.Hooks = nil
	cfg.Auth.WebAuthn.Origins = []string{"https://unrelated.example.test"}
	if validateCloudConfiguration(cfg) == nil {
		t.Fatal("unrelated WebAuthn origin accepted")
	}
}

func TestSAMLAdminHelperIsolation(t *testing.T) {
	p := testProvisioner(t)
	dir := filepath.Join(p.root, fixtureID)
	os.Mkdir(dir, 0700)
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15431}); e != nil {
		t.Fatal(e)
	}
	p.run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "network inspect") {
			return json.Marshal(map[string]string{"com.nbase.project": fixtureID, "com.docker.compose.project": stackName(fixtureID)})
		}
		return nil, nil
	}
	p.stream = func(_ context.Context, _ string, args []string, input io.Reader, out io.Writer) error {
		command := strings.Join(args, " ")
		if strings.Contains(command, "--mount") || strings.Contains(command, "SERVICE_ROLE") || !strings.Contains(command, "--cap-drop ALL") || !strings.Contains(command, "--network "+stackName(fixtureID)+"_project") {
			return fmt.Errorf("unsafe admin helper")
		}
		req, e := http.ReadRequest(bufio.NewReader(input))
		if e != nil {
			return e
		}
		if req.URL.Path != "/admin/sso/providers" || !strings.HasPrefix(req.Header.Get("Authorization"), "Bearer eyJ") {
			return fmt.Errorf("missing isolated Auth request")
		}
		response := `{"items":[]}`
		_, e = fmt.Fprintf(out, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(response), response)
		return e
	}
	code, data, e := p.authAdminRequest(context.Background(), dir, fixtureID, "GET", "/admin/sso/providers", nil)
	if e != nil || code != 200 || !bytes.Contains(data, []byte("items")) {
		t.Fatal("Auth admin helper failed")
	}
	p.run = func(context.Context, string, ...string) ([]byte, error) {
		return []byte(`{"com.nbase.project":"other"}`), nil
	}
	if _, _, e = p.authAdminRequest(context.Background(), dir, fixtureID, "GET", "/admin/sso/providers", nil); e == nil {
		t.Fatal("cross-project network accepted")
	}
}

func TestFunctionRestartFailureRestoresPackage(t *testing.T) {
	p := testProvisioner(t)
	dir := filepath.Join(p.root, fixtureID)
	os.Mkdir(dir, 0700)
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15431}); e != nil {
		t.Fatal(e)
	}
	root := filepath.Join(dir, "assets/volumes/functions", "example")
	if e := replaceFunctionFiles(root, map[string]string{"index.ts": "old-entry", "lib.ts": "old-library"}); e != nil {
		t.Fatal(e)
	}
	attempts := 0
	p.run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "restart") {
			attempts++
			if attempts == 1 {
				return nil, fmt.Errorf("fixture restart failure")
			}
		}
		return []byte("[]"), nil
	}
	req := httptest.NewRequest("PUT", "/v1/stacks/"+fixtureID+"/functions/example", strings.NewReader(`{"files":{"index.ts":"new-entry","other.ts":"new-library"}}`))
	req.Header.Set("X-Provisioner-Token", p.token)
	w := httptest.NewRecorder()
	p.handler().ServeHTTP(w, req)
	if w.Code != 202 {
		t.Fatalf("job request status %d", w.Code)
	}
	deadline := time.Now().Add(3 * time.Second)
	finished := false
	for time.Now().Before(deadline) {
		state, e := readState(dir)
		if e == nil && state.OperationStatus == "failed" {
			finished = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !finished {
		t.Fatal("failed deployment did not finish")
	}
	files, e := readFunctionFiles(root)
	if e != nil || files["index.ts"] != "old-entry" || files["lib.ts"] != "old-library" || len(files) != 2 {
		t.Fatal("failed runtime deployment left modified source")
	}
}

func TestIPMaintenanceWithoutDomains(t *testing.T) {
	p := testProvisioner(t)
	dir := filepath.Join(p.root, fixtureID)
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15431}); e != nil {
		t.Fatal(e)
	}
	t.Setenv("NBASE_IP_ACCESS", "enabled")
	t.Setenv("NBASE_PUBLIC_ORIGIN", "http://192.0.2.10")
	raw := "http://192.0.2.10:8082/p/" + fixtureID
	if validateURL(raw, true) != nil {
		t.Fatal("operator IP URL rejected")
	}
	if validateURL("http://192.0.2.99:8082/p/"+fixtureID, true) == nil {
		t.Fatal("unapproved IP accepted")
	}
	allowed := func(want bool) {
		w := httptest.NewRecorder()
		p.cloudAction(w, httptest.NewRequest("GET", "/ip-access", nil), fixtureID, "ip-access")
		var out struct {
			Allowed bool `json:"allowed"`
		}
		json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != 200 || out.Allowed != want {
			t.Fatalf("IP maintenance gate: %d %v want %v", w.Code, out.Allowed, want)
		}
	}
	allowed(true)
	if e := p.edgeMaintenance(context.Background(), fixtureID, true); e != nil {
		t.Fatal(e)
	}
	allowed(false)
	if e := p.edgeMaintenance(context.Background(), fixtureID, false); e != nil {
		t.Fatal(e)
	}
	allowed(true)
	state, e := readState(dir)
	if e != nil {
		t.Fatal(e)
	}
	state.Status = "recovery_required"
	saveState(dir, state)
	allowed(false)
}
