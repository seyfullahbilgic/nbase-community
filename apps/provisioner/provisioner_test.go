package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fixtureID = "11111111-1111-4111-8111-111111111111"
const fixtureOther = "22222222-2222-4222-8222-222222222222"

func testProvisioner(t *testing.T) *provisioner {
	t.Helper()
	root := t.TempDir()
	os.Chmod(root, 0700)
	return &provisioner{root: root, token: strings.Repeat("t", 64), slots: make(chan struct{}, 2), run: func(context.Context, string, ...string) ([]byte, error) { return []byte("[]"), nil }}
}
func TestUpstreamIntegrity(t *testing.T) {
	var m struct {
		Commit string
		Files  map[string]string
	}
	raw, e := upstream.ReadFile("upstream/manifest.json")
	if e != nil {
		t.Fatal(e)
	}
	if json.Unmarshal(raw, &m) != nil || m.Commit != upstreamCommit {
		t.Fatal("upstream commit mismatch")
	}
	for name, want := range m.Files {
		b, e := upstream.ReadFile("upstream/" + name)
		if e != nil {
			t.Fatal(e)
		}
		sum := sha256.Sum256(b)
		if fmt.Sprintf("%x", sum) != want {
			t.Fatalf("upstream file changed: %s", name)
		}
	}
}
func TestPrepareIsolationAndRepeatability(t *testing.T) {
	p := testProvisioner(t)
	a := filepath.Join(p.root, fixtureID)
	b := filepath.Join(p.root, fixtureOther)
	os.Mkdir(a, 0700)
	os.Mkdir(b, 0700)
	if e := p.prepare(a, fixtureID, stackInput{HTTPPort: 15431}); e != nil {
		t.Fatal(e)
	}
	if e := p.prepare(b, fixtureOther, stackInput{HTTPPort: 15432}); e != nil {
		t.Fatal(e)
	}
	first, _ := readEnv(a)
	second, _ := readEnv(b)
	for _, key := range []string{"JWT_SECRET", "POSTGRES_PASSWORD", "ANON_KEY", "SERVICE_ROLE_KEY", "DASHBOARD_PASSWORD", "VAULT_ENC_KEY"} {
		if first[key] == second[key] || first[key] == "" {
			t.Fatalf("shared or empty credential %s", key)
		}
	}
	if e := p.prepare(a, fixtureID, stackInput{}); e != nil {
		t.Fatal(e)
	}
	again, _ := readEnv(a)
	if first["JWT_SECRET"] != again["JWT_SECRET"] {
		t.Fatal("redeploy rotated credentials")
	}
	if e := p.prepare(a, fixtureID, stackInput{PublicURL: "https://different.example"}); e == nil {
		t.Fatal("silently changed endpoint")
	}
	info, _ := os.Stat(filepath.Join(a, ".env"))
	if info.Mode().Perm() != 0600 {
		t.Fatal("credential permissions")
	}
	var config map[string]any
	raw, _ := os.ReadFile(filepath.Join(a, "compose.json"))
	json.Unmarshal(raw, &config)
	services := config["services"].(map[string]any)
	if len(services) != 11 {
		t.Fatal("upstream services omitted")
	}
	for name, v := range services {
		s := v.(map[string]any)
		if _, ok := s["container_name"]; ok {
			t.Fatal("global container name")
		}
		if s["labels"].(map[string]any)["com.nbase.project"] != fixtureID {
			t.Fatal("wrong labels")
		}
		if _, ok := s["ports"]; ok && name != "api-gw" {
			t.Fatal("exposed internal service")
		}
	}
	if config["networks"].(map[string]any)["project"].(map[string]any)["internal"] != true {
		t.Fatal("tenant network not internal")
	}
	var mainSource []byte
	mainSource, _ = os.ReadFile(filepath.Join(a, "assets/volumes/functions/main/index.ts"))
	if bytes.Contains(mainSource, []byte("jsr:@panva/jose")) {
		t.Fatal("online bootstrap dependency")
	}
	parts := strings.Split(first["ANON_KEY"], ".")
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	mac := hmac.New(sha256.New, []byte(first["JWT_SECRET"]))
	mac.Write([]byte(parts[0] + "." + parts[1]))
	if !hmac.Equal(sig, mac.Sum(nil)) {
		t.Fatal("invalid Supabase API key")
	}
}
func TestInputAndFilesystemGuards(t *testing.T) {
	for _, in := range []stackInput{{PublicURL: "http://evil.example"}, {SiteURL: "https://a.example/x"}, {PublicURL: "https://user:pass@a.example"}, {PublicURL: "https://a.example/?x=1"}, {HTTPPort: 22}, {HTTPPort: 70000}} {
		if validateInput(in) == nil {
			t.Fatal("unsafe input accepted")
		}
	}
	p := testProvisioner(t)
	outside := t.TempDir()
	os.Symlink(outside, filepath.Join(p.root, fixtureID))
	if _, e := lockProject(p.root, fixtureID); e == nil {
		t.Fatal("symlink accepted")
	}
	if _, e := lockProject(p.root, "../../escape"); e == nil {
		t.Fatal("path traversal accepted")
	}
}
func TestOperationLock(t *testing.T) {
	p := testProvisioner(t)
	one, e := lockProject(p.root, fixtureID)
	if e != nil {
		t.Fatal(e)
	}
	if two, e := lockProject(p.root, fixtureID); e == nil {
		two.Close()
		t.Fatal("concurrent operation accepted")
	}
	one.Close()
	two, e := lockProject(p.root, fixtureID)
	if e != nil {
		t.Fatal("lock not released")
	}
	two.Close()
}
func TestAuthenticationAndUnsafeActions(t *testing.T) {
	p := testProvisioner(t)
	for _, v := range []struct {
		method, path, token, body string
		want                      int
	}{{"POST", "/v1/stacks/" + fixtureID + "/deploy", "", "{}", 401}, {"POST", "/v1/stacks/" + fixtureID + "/destroy", p.token, "{}", 404}, {"POST", "/v1/stacks/invalid/deploy", p.token, "{}", 400}, {"POST", "/v1/stacks/" + fixtureID + "/deploy", p.token, `{"image":"evil"}`, 400}, {"POST", "/v1/stacks/" + fixtureID + "/deploy", p.token, `{} {}`, 400}, {"GET", "/v1/stacks/" + fixtureID + "/status", p.token, "", 404}} {
		req := httptest.NewRequest(v.method, v.path, strings.NewReader(v.body))
		req.Header.Set("X-Provisioner-Token", v.token)
		res := httptest.NewRecorder()
		p.handler().ServeHTTP(res, req)
		if res.Code != v.want {
			t.Fatalf("%s %s status %d expected %d", v.method, v.path, res.Code, v.want)
		}
	}
}
func TestStateReconciliation(t *testing.T) {
	if reconcileStatus("ready", []serviceState{{State: "exited", ExitCode: 1}}) != "failed" {
		t.Fatal("failed service reported ready")
	}
	if reconcileStatus("ready", nil) != "stopped" {
		t.Fatal("empty stack ready")
	}
	if reconcileStatus("ready", []serviceState{{State: "running", Health: "healthy"}}) != "degraded" {
		t.Fatal("partial stack ready")
	}
}

func TestInterruptedStateRecoveryAndStatusFailure(t *testing.T) {
	p := testProvisioner(t)
	dir := filepath.Join(p.root, fixtureID)
	os.Mkdir(dir, 0700)
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15433}); e != nil {
		t.Fatal(e)
	}
	before, _ := readEnv(dir)
	os.Remove(filepath.Join(dir, "state.json"))
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15433}); e != nil {
		t.Fatal(e)
	}
	after, _ := readEnv(dir)
	if before["POSTGRES_PASSWORD"] != after["POSTGRES_PASSWORD"] {
		t.Fatal("recovery rotated credentials")
	}
	state, _ := readState(dir)
	state.Status = "provisioning"
	saveState(dir, state)
	req := httptest.NewRequest("GET", "/v1/stacks/"+fixtureID+"/status", nil)
	req.Header.Set("X-Provisioner-Token", p.token)
	res := httptest.NewRecorder()
	p.handler().ServeHTTP(res, req)
	var out stackState
	json.Unmarshal(res.Body.Bytes(), &out)
	if out.Status != "failed" {
		t.Fatal("abandoned operation reported pending")
	}
	p.run = func(context.Context, string, ...string) ([]byte, error) { return nil, errors.New("daemon down") }
	res = httptest.NewRecorder()
	p.handler().ServeHTTP(res, req)
	if res.Code != 503 {
		t.Fatal("daemon failure reported ready")
	}
}
func TestCredentialsRequireExplicitReveal(t *testing.T) {
	p := testProvisioner(t)
	dir := filepath.Join(p.root, fixtureID)
	os.Mkdir(dir, 0700)
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15433}); e != nil {
		t.Fatal(e)
	}
	for _, test := range []struct {
		action, method, body string
		want                 int
	}{{"credentials", "POST", `{}`, 400}, {"credentials", "POST", `{"reveal":true}`, 200}, {"connection", "GET", "", 200}} {
		req := httptest.NewRequest(test.method, "/v1/stacks/"+fixtureID+"/"+test.action, strings.NewReader(test.body))
		req.Header.Set("X-Provisioner-Token", p.token)
		res := httptest.NewRecorder()
		p.handler().ServeHTTP(res, req)
		if res.Code != test.want {
			t.Fatalf("credential status %d", res.Code)
		}
		if test.action == "connection" && strings.Contains(res.Body.String(), "service_role") {
			t.Fatal("public connection leaked service role")
		}
	}
}

func TestSupabaseComposeConfig(t *testing.T) {
	if os.Getenv("NBASE_TEST_DOCKER") != "1" {
		t.Skip("set NBASE_TEST_DOCKER=1 for Docker Compose validation")
	}
	p := testProvisioner(t)
	p.run = runDocker
	dir := filepath.Join(p.root, fixtureID)
	os.Mkdir(dir, 0700)
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15433}); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if out, e := p.compose(ctx, dir, fixtureID, "config", "--quiet"); e != nil {
		t.Fatalf("generated Compose rejected: %s", out)
	}
	cfg, e := readCloudConfiguration(dir)
	if e != nil {
		t.Fatal(e)
	}
	cfg.FunctionSecrets = map[string]string{"MY_LITERAL_SECRET": "value-${HOME}-$VALUE"}
	rendered, e := renderStack(dir, fixtureID, mustEnv(t, dir))
	if e != nil {
		t.Fatal(e)
	}
	applyCloudConfiguration(rendered, cfg)
	if e := atomicJSON(filepath.Join(dir, "compose.json"), rendered); e != nil {
		t.Fatal(e)
	}
	raw, e := p.compose(ctx, dir, fixtureID, "config", "--format", "json")
	if e != nil {
		t.Fatal("configured Compose rejected")
	}
	var normalized map[string]any
	if json.Unmarshal(raw, &normalized) != nil {
		t.Fatal("invalid Compose normalization")
	}
	environment := normalized["services"].(map[string]any)["functions"].(map[string]any)["environment"].(map[string]any)
	if environment["MY_LITERAL_SECRET"] != composeLiteral("value-${HOME}-$VALUE") {
		t.Fatal("normalized Compose lost literal dollar escaping")
	}

}

func TestFailureDiagnosticsDoNotLeakCredentials(t *testing.T) {
	p := testProvisioner(t)
	dir := filepath.Join(p.root, fixtureID)
	os.Mkdir(dir, 0700)
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15433}); e != nil {
		t.Fatal(e)
	}
	env, _ := readEnv(dir)
	p.run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if args[len(args)-1] == "--quiet" {
			return nil, nil
		}
		return []byte("failed postgres://user:" + env["POSTGRES_PASSWORD"] + "@db token=" + env["SERVICE_ROLE_KEY"]), errors.New("failure")
	}
	state, _ := readState(dir)
	p.operate(context.Background(), dir, fixtureID, "deploy", state)
	state, _ = readState(dir)
	if strings.Contains(state.Message, env["POSTGRES_PASSWORD"]) || strings.Contains(state.Message, env["SERVICE_ROLE_KEY"]) {
		t.Fatal("credential leaked in diagnostic")
	}
	if state.Status != "failed" {
		t.Fatal("failed deploy reported ready")
	}
}

func TestDeploymentBusyAndNoSecretStatus(t *testing.T) {
	p := testProvisioner(t)
	lock, e := lockProject(p.root, fixtureID)
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Close()
	req := httptest.NewRequest("POST", "/v1/stacks/"+fixtureID+"/deploy", strings.NewReader(`{"http_port":15433}`))
	req.Header.Set("X-Provisioner-Token", p.token)
	res := httptest.NewRecorder()
	p.handler().ServeHTTP(res, req)
	if res.Code != 409 {
		t.Fatal("concurrent operation not rejected")
	}
	if len(p.slots) != 0 {
		t.Fatal("rejected request leaked deployment slot")
	}
	p.slots <- struct{}{}
	p.slots <- struct{}{}
	res = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/v1/stacks/"+fixtureOther+"/deploy", strings.NewReader(`{"http_port":15434}`))
	req.Header.Set("X-Provisioner-Token", p.token)
	p.handler().ServeHTTP(res, req)
	if res.Code != 429 {
		t.Fatal("unbounded concurrent deployment")
	}
}

func TestOfflineDependencyIntegrity(t *testing.T) {
	var manifest struct{ Files map[string]string }
	b, e := upstream.ReadFile("dependencies/manifest.json")
	if e != nil {
		t.Fatal(e)
	}
	if json.Unmarshal(b, &manifest) != nil {
		t.Fatal("invalid dependency manifest")
	}
	for name, want := range manifest.Files {
		raw, e := upstream.ReadFile("dependencies/" + name)
		if e != nil {
			t.Fatal(e)
		}
		sum := sha256.Sum256(raw)
		if fmt.Sprintf("%x", sum) != want {
			t.Fatal("offline dependency integrity mismatch:", name)
		}
	}
}

func TestMissingStackDiagnosticAndCredentialGuard(t *testing.T) {
	p := testProvisioner(t)
	request := func(method, action string, want int, code string) {
		req := httptest.NewRequest(method, "/v1/stacks/"+fixtureID+"/"+action, strings.NewReader(`{}`))
		req.Header.Set("X-Provisioner-Token", p.token)
		w := httptest.NewRecorder()
		p.handler().ServeHTTP(w, req)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != want || code != "" && out["code"] != code {
			t.Fatalf("%s: status %d code %v", action, w.Code, out["code"])
		}
	}
	request("GET", "status", 404, "not_deployed")
	p.run = func(context.Context, string, ...string) ([]byte, error) { return []byte(`"owned-volume"`), nil }
	request("GET", "status", 409, "state_missing")
	request("POST", "deploy", 409, "state_missing")
	dir := filepath.Join(p.root, fixtureID)
	if _, e := os.Stat(filepath.Join(dir, ".env")); !os.IsNotExist(e) {
		t.Fatal("missing mount rotated credentials")
	}
	p.run = func(context.Context, string, ...string) ([]byte, error) { return []byte(`[]`), nil }
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15431}); e != nil {
		t.Fatal(e)
	}
	before, _ := os.ReadFile(filepath.Join(dir, ".env"))
	os.Remove(filepath.Join(dir, "state.json"))
	request("GET", "status", 409, "metadata_repairable")
	if e := p.prepare(dir, fixtureID, stackInput{}); e != nil {
		t.Fatal(e)
	}
	after, _ := os.ReadFile(filepath.Join(dir, ".env"))
	if !bytes.Equal(before, after) {
		t.Fatal("metadata repair rotated credentials")
	}
	os.WriteFile(filepath.Join(dir, "state.json"), []byte("corrupt"), 0600)
	request("GET", "status", 503, "state_unreadable")
	os.Remove(filepath.Join(dir, ".env"))
	request("POST", "deploy", 409, "state_missing")
}
func TestIPRedeployPreservesExistingEndpoint(t *testing.T) {
	p := testProvisioner(t)
	dir := filepath.Join(p.root, fixtureID)
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15431, PublicURL: "https://old-api.example.test"}); e != nil {
		t.Fatal(e)
	}
	before, _ := os.ReadFile(filepath.Join(dir, ".env"))
	t.Setenv("NBASE_IP_ACCESS", "enabled")
	t.Setenv("NBASE_PUBLIC_ORIGIN", "http://192.0.2.10")
	if e := p.prepare(dir, fixtureID, stackInput{}); e != nil {
		t.Fatal(e)
	}
	after, _ := os.ReadFile(filepath.Join(dir, ".env"))
	if !bytes.Equal(before, after) {
		t.Fatal("redeploy changed existing endpoint/keys")
	}
	other := filepath.Join(p.root, fixtureOther)
	if e := p.prepare(other, fixtureOther, stackInput{HTTPPort: 15432}); e != nil {
		t.Fatal(e)
	}
	env, _ := readEnv(other)
	if env["SUPABASE_PUBLIC_URL"] != "http://192.0.2.10:8082/p/"+fixtureOther {
		t.Fatal("fresh IP deployment missing endpoint")
	}
}

func TestFailedValidationTerminatesDeployment(t *testing.T) {
	p := testProvisioner(t)
	dir := filepath.Join(p.root, fixtureID)
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15431}); e != nil {
		t.Fatal(e)
	}
	state, _ := readState(dir)
	state.OperationStatus = "running"
	p.run = func(context.Context, string, ...string) ([]byte, error) {
		return nil, errors.New("fixture compose validation failure")
	}
	p.operate(context.Background(), dir, fixtureID, "deploy", state)
	after, _ := readState(dir)
	if after.Status != "failed" || after.OperationStatus != "failed" {
		t.Fatal("failed deploy left the UI polling indefinitely")
	}
}
func TestMetadataRepairRejectsForeignOwnership(t *testing.T) {
	p := testProvisioner(t)
	dir := filepath.Join(p.root, fixtureID)
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15431}); e != nil {
		t.Fatal(e)
	}
	os.Remove(filepath.Join(dir, "state.json"))
	path := filepath.Join(dir, "compose.json")
	raw, _ := os.ReadFile(path)
	raw = bytes.ReplaceAll(raw, []byte(fixtureID), []byte(fixtureOther))
	os.WriteFile(path, raw, 0600)
	if e := p.prepare(dir, fixtureID, stackInput{}); e == nil {
		t.Fatal("repaired metadata from a different project")
	}
}

func TestCloudHandlersReachableThroughHTTPDispatcher(t *testing.T) {
	p := testProvisioner(t)
	dir := filepath.Join(p.root, fixtureID)
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15431}); e != nil {
		t.Fatal(e)
	}
	env, _ := readEnv(dir)
	for _, tc := range []struct {
		method, action, token string
		want                  int
	}{
		{"GET", "studio-credentials", p.token, 200}, {"GET", "studio-credentials", "", 401},
		{"POST", "studio-credentials", p.token, 405}, {"GET", "backups", p.token, 200},
		{"GET", "releases", p.token, 200}, {"POST", "domains", p.token, 409},
	} {
		t.Run(tc.method+tc.action+fmt.Sprint(tc.want), func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/v1/stacks/"+fixtureID+"/"+tc.action, strings.NewReader(`{"domains":[]}`))
			req.Header.Set("X-Provisioner-Token", tc.token)
			w := httptest.NewRecorder()
			p.handler().ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("handler returned %d want %d", w.Code, tc.want)
			}
			if tc.action == "studio-credentials" && w.Code == 200 {
				var out map[string]string
				json.Unmarshal(w.Body.Bytes(), &out)
				if out["username"] != env["DASHBOARD_USERNAME"] || out["password"] != env["DASHBOARD_PASSWORD"] {
					t.Fatal("wrong project credentials")
				}
			}
			if w.Code != 200 && strings.Contains(w.Body.String(), env["DASHBOARD_PASSWORD"]) {
				t.Fatal("credential leaked on rejected request")
			}
		})
	}
}

func TestRecoveredHealthSeparatesHistoricalOperationFailure(t *testing.T) {
	p := testProvisioner(t)
	dir := filepath.Join(p.root, fixtureID)
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15431}); e != nil {
		t.Fatal(e)
	}
	state, _ := readState(dir)
	state.Status = "failed"
	state.OperationStatus = "failed"
	state.Message = "compose operation failed: meta is unhealthy"
	saveState(dir, state)
	rows := []map[string]any{}
	for _, service := range []string{"studio", "api-gw", "auth", "rest", "realtime", "storage", "imgproxy", "meta", "functions", "db", "supavisor"} {
		rows = append(rows, map[string]any{"Service": service, "State": "running", "Health": "healthy", "ExitCode": 0})
	}
	p.run = func(context.Context, string, ...string) ([]byte, error) { return json.Marshal(rows) }
	t.Setenv("NBASE_IP_ACCESS", "disabled")
	req := httptest.NewRequest("GET", "/v1/stacks/"+fixtureID+"/status", nil)
	req.Header.Set("X-Provisioner-Token", p.token)
	w := httptest.NewRecorder()
	p.handler().ServeHTTP(w, req)
	var out stackState
	json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || out.Status != "ready" || out.Message != "" || out.LastOperationMessage != state.Message || out.OperationStatus != "failed" {
		t.Fatal("current health still reports an old operation failure")
	}
	stored, _ := readState(dir)
	if stored.Message != state.Message || stored.OperationStatus != "failed" {
		t.Fatal("historical failure was erased")
	}
	state.Status = "ready"
	state.OperationStatus = "succeeded"
	state.Message = "edge maintenance requires attention"
	saveState(dir, state)
	w = httptest.NewRecorder()
	p.handler().ServeHTTP(w, req)
	out = stackState{}
	json.Unmarshal(w.Body.Bytes(), &out)
	if out.Message != state.Message || out.LastOperationMessage != "" {
		t.Fatal("current warning was incorrectly moved to history")
	}
	state.OperationStatus = "failed"
	state.Message = "compose operation failed: meta is unhealthy"
	saveState(dir, state)
	rows[7]["Health"] = "starting"
	services := []serviceState{}
	for _, row := range rows {
		services = append(services, serviceState{Service: row["Service"].(string), State: "running", Health: row["Health"].(string)})
	}
	if reconcileStatus("ready", services) == "ready" {
		t.Fatal("starting meta healthcheck was called healthy")
	}
	rows[7]["Health"] = "unhealthy"
	w = httptest.NewRecorder()
	p.handler().ServeHTTP(w, req)
	json.Unmarshal(w.Body.Bytes(), &out)
	if out.Status != "failed" || out.Message == "" {
		t.Fatal("active failure was hidden")
	}
}
