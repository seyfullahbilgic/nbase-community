package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSupabaseRuntime(t *testing.T) {
	if os.Getenv("NBASE_TEST_SUPABASE") != "1" {
		t.Skip("set NBASE_TEST_SUPABASE=1 for isolated full upstream runtime validation")
	}
	// Runtime acceptance is isolated from operator edge and remote-backup settings.
	t.Setenv("NBASE_EDGE_ENABLED", "disabled")
	t.Setenv("NBASE_BACKUP_S3_ENDPOINT", "")
	backupKey, e := randomHex(32)
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("NBASE_BACKUP_KEY", backupKey)
	root := os.Getenv("NBASE_TEST_STACK_ROOT")
	if root == "" {
		if os.Getenv("NBASE_TEST_KEEP_STACK") == "1" {
			var e error
			root, e = os.MkdirTemp("", "nbase-supabase-runtime-")
			if e != nil {
				t.Fatal(e)
			}
		} else {
			root = filepath.Join(t.TempDir(), "state")
			if e := os.Mkdir(root, 0700); e != nil {
				t.Fatal(e)
			}
		}
	}
	if e := secureRoot(root); e != nil {
		t.Fatal(e)
	}
	random, e := randomHex(16)
	if e != nil {
		t.Fatal(e)
	}
	id := random[:8] + "-" + random[8:12] + "-" + random[12:16] + "-" + random[16:20] + "-" + random[20:]

	dir := filepath.Join(root, id)
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal("test project directory must be new:", e)
	}
	p := &provisioner{root: root, run: runDocker, slots: make(chan struct{}, 2)}
	if e = p.prepare(dir, id, stackInput{}); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if os.Getenv("NBASE_TEST_KEEP_STACK") == "1" {
			t.Log("retained isolated test stack directory:", dir)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if _, e := p.compose(ctx, dir, id, "down", "--volumes", "--remove-orphans"); e != nil {
			t.Error("test stack cleanup failed")
		}
		os.RemoveAll(dir)
	})
	state, _ := readState(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	p.operate(ctx, dir, id, "deploy", state)
	state, e = readState(dir)
	if e != nil {
		t.Fatal(e)
	}
	if state.Status != "ready" {
		logSupavisorStartup(t, p, dir, id)
		t.Fatalf("Supabase deployment status=%s: %s", state.Status, state.Message)
	}
	env, _ := readEnv(dir)
	base := env["SUPABASE_PUBLIC_URL"]
	request := func(path, key string, want int) {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, "GET", base+path, nil)
		if key != "" {
			req.Header.Set("apikey", key)
			req.Header.Set("Authorization", "Bearer "+key)
		}
		resp, e := (&http.Client{Timeout: 20 * time.Second}).Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s status %d expected %d", path, resp.StatusCode, want)
		}
	}
	request("/auth/v1/health", env["ANON_KEY"], 200)
	request("/rest/v1/", env["ANON_KEY"], 200)
	request("/storage/v1/status", env["SERVICE_ROLE_KEY"], 200)
	request("/functions/v1/nbase-health", env["ANON_KEY"], 200)
	request("/rest/v1/", "", 401)
	request("/", "", 401)
	studioReq, _ := http.NewRequestWithContext(ctx, "GET", base+"/", nil)
	studioReq.SetBasicAuth(env["DASHBOARD_USERNAME"], env["DASHBOARD_PASSWORD"])
	studioResp, e := (&http.Client{Timeout: 20 * time.Second}).Do(studioReq)
	if e != nil {
		t.Fatal(e)
	}
	studioResp.Body.Close()
	if studioResp.StatusCode != 200 {
		t.Fatalf("Studio authenticated status %d", studioResp.StatusCode)
	}
	sql := `CREATE TABLE public.nbase_sdk_notes(id uuid PRIMARY KEY DEFAULT gen_random_uuid(), owner_id uuid NOT NULL DEFAULT auth.uid(), title text NOT NULL); ALTER TABLE public.nbase_sdk_notes ENABLE ROW LEVEL SECURITY; ALTER TABLE public.nbase_sdk_notes FORCE ROW LEVEL SECURITY; GRANT SELECT,INSERT,UPDATE,DELETE ON public.nbase_sdk_notes TO authenticated; CREATE POLICY notes_owner ON public.nbase_sdk_notes TO authenticated USING(owner_id=auth.uid()) WITH CHECK(owner_id=auth.uid()); ALTER PUBLICATION supabase_realtime ADD TABLE public.nbase_sdk_notes; CREATE POLICY sdk_storage_owner ON storage.objects TO authenticated USING(bucket_id='nbase-sdk' AND owner_id=auth.uid()::text) WITH CHECK(bucket_id='nbase-sdk' AND owner_id=auth.uid()::text); NOTIFY pgrst, 'reload schema';`
	if out, e := p.compose(ctx, dir, id, "exec", "-T", "db", "psql", "-U", "postgres", "-d", "postgres", "-v", "ON_ERROR_STOP=1", "-c", sql); e != nil {
		t.Fatalf("SDK fixture failed: %s", out)
	}
	// PostgREST schema reload is asynchronous; wait for the current fixture schema.
	schemaReady := false
	for attempt := 0; attempt < 60; attempt++ {
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"/rest/v1/nbase_sdk_notes?select=id&limit=0", nil)
		req.Header.Set("apikey", env["SERVICE_ROLE_KEY"])
		req.Header.Set("Authorization", "Bearer "+env["SERVICE_ROLE_KEY"])
		resp, e := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if e == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				schemaReady = true
				break
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	if !schemaReady {
		t.Fatal("PostgREST fixture schema did not reload")
	}
	if out, e := p.compose(ctx, dir, id, "exec", "-T", "db", "psql", "-h", "supavisor", "-p", "6543", "-U", "postgres."+env["POOLER_TENANT_ID"], "-d", "postgres", "-v", "ON_ERROR_STOP=1", "-c", "SELECT 1"); e != nil {
		t.Fatalf("Supavisor SQL check failed: %s", out)
	}
	// A separate process runs the official supabase-js SDK without printing credentials.
	if target := os.Getenv("NBASE_TEST_SDK_CONNECTION"); target != "" {
		b, _ := json.Marshal(map[string]string{"url": base, "anon_key": env["ANON_KEY"], "service_role_key": env["SERVICE_ROLE_KEY"], "project_id": id, "state_dir": dir})
		if e = os.WriteFile(target, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	if script := os.Getenv("NBASE_TEST_SDK_SCRIPT"); script != "" {
		cmd := exec.CommandContext(ctx, "node", script)
		cmd.Env = append(os.Environ(), "NBASE_SDK_URL="+base, "NBASE_SDK_ANON_KEY="+env["ANON_KEY"], "NBASE_SDK_SERVICE_ROLE_KEY="+env["SERVICE_ROLE_KEY"])
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if e = cmd.Run(); e != nil {
			t.Fatal("Supabase SDK integration failed")
		}
	}
	// Stop/start must retain the exact database, API keys and storage volume.
	p.operate(ctx, dir, id, "stop", state)
	stopped, _ := readState(dir)
	if stopped.Status != "stopped" {
		t.Fatal("stop failed")
	}
	p.operate(ctx, dir, id, "start", stopped)
	started, _ := readState(dir)
	if started.Status != "ready" {
		t.Fatal("restart failed:", started.Message)
	}
	after, _ := readEnv(dir)
	if after["JWT_SECRET"] != env["JWT_SECRET"] {
		t.Fatal("restart rotated signing secret")
	}
	request("/auth/v1/health", env["ANON_KEY"], 200)
	if out, e := p.compose(ctx, dir, id, "exec", "-T", "db", "psql", "-U", "postgres", "-d", "postgres", "-v", "ON_ERROR_STOP=1", "-c", "SELECT count(*) FROM public.nbase_sdk_notes"); e != nil {
		t.Fatalf("database persistence check failed: %s", out)
	}

	// Exercise the real Docker-volume snapshot/restore path only in this disposable stack.
	probeSQL := func(query string) string {
		t.Helper()
		out, e := p.compose(ctx, dir, id, "exec", "-T", "db", "psql", "-U", "postgres", "-d", "postgres", "-At", "-v", "ON_ERROR_STOP=1", "-c", query)
		if e != nil {
			t.Fatal("backup probe SQL failed")
		}
		return strings.TrimSpace(string(out))
	}
	probeSQL("CREATE TABLE public.nbase_backup_probe(value text); INSERT INTO public.nbase_backup_probe VALUES('before-snapshot')")
	if _, e := p.compose(ctx, dir, id, "exec", "-T", "storage", "sh", "-ec", "printf before-snapshot > /var/lib/storage/nbase-backup-probe"); e != nil {
		t.Fatal("storage backup fixture failed")
	}
	snapshot, e := p.createBackup(ctx, dir, id, false)
	if e != nil {
		t.Fatal("physical snapshot failed:", e)
	}
	probeSQL("UPDATE public.nbase_backup_probe SET value='after-snapshot'")
	if _, e := p.compose(ctx, dir, id, "exec", "-T", "storage", "sh", "-ec", "printf after-snapshot > /var/lib/storage/nbase-backup-probe"); e != nil {
		t.Fatal("storage mutation failed")
	}
	restoreState, _ := readState(dir)
	restoreState.OperationID, _ = randomUUID()
	restoreState.OperationResult = map[string]any{}
	if e := p.restoreBackup(ctx, dir, id, snapshot.ID, &restoreState); e != nil {
		t.Fatal("physical restore failed:", e)
	}
	if probeSQL("SELECT value FROM public.nbase_backup_probe") != "before-snapshot" {
		t.Fatal("database snapshot content not restored")
	}
	storageOut, e := p.compose(ctx, dir, id, "exec", "-T", "storage", "cat", "/var/lib/storage/nbase-backup-probe")
	if e != nil || strings.TrimSpace(string(storageOut)) != "before-snapshot" {
		t.Fatal("storage snapshot content not restored")
	}
	request("/functions/v1/nbase-health", env["ANON_KEY"], 200)
	t.Log("Encrypted physical backup and restore recovered PostgreSQL and Storage probe data")

	// Exercise OSS extension contracts in this disposable project. Do not equate an
	// available extension with a verified managed Cloud feature until this test runs.
	probeSQL("CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA extensions; CREATE TABLE public.nbase_vector_probe(value extensions.vector(3)); INSERT INTO public.nbase_vector_probe VALUES('[1,2,3]')")
	if probeSQL("SELECT (value OPERATOR(extensions.<->) '[1,2,3]'::extensions.vector)=0 FROM public.nbase_vector_probe") != "t" {
		t.Fatal("Vector distance contract failed")
	}
	probeSQL("CREATE EXTENSION IF NOT EXISTS pg_cron")
	cronJob := probeSQL("SELECT cron.schedule('nbase-contract-job','0 0 1 1 *','SELECT 1')")
	if _, e := strconv.ParseInt(cronJob, 10, 64); e != nil {
		t.Fatal("Cron scheduling contract failed")
	}
	if probeSQL("SELECT cron.unschedule("+cronJob+")") != "t" {
		t.Fatal("Cron removal contract failed")
	}
	probeSQL(`CREATE EXTENSION IF NOT EXISTS pgmq; SELECT pgmq.create('nbase_contract_queue'); SELECT pgmq.send('nbase_contract_queue','{"value":"fixture-message"}'::jsonb)`)
	if probeSQL("SELECT message->>'value' FROM pgmq.read('nbase_contract_queue',30,1)") != "fixture-message" {
		t.Fatal("Queues delivery contract failed")
	}
	probeSQL("SELECT pgmq.drop_queue('nbase_contract_queue')")
	probeSQL("CREATE EXTENSION IF NOT EXISTS supabase_vault CASCADE; SELECT vault.create_secret('fixture-vault-value','nbase-contract-secret','Disposable test')")
	if probeSQL("SELECT decrypted_secret FROM vault.decrypted_secrets WHERE name='nbase-contract-secret'") != "fixture-vault-value" {
		t.Fatal("Vault encryption/decryption contract failed")
	}
	probeSQL("DELETE FROM vault.secrets WHERE name='nbase-contract-secret'")
	if probeSQL("SELECT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='net' AND p.proname='http_post')") != "t" {
		t.Fatal("Database webhook pg_net contract missing")
	}
	t.Log("Vector, Cron, Queues, Vault and pg_net OSS extension contracts verified")

	t.Log("Official Supabase stack: all 11 services healthy; Auth, PostgREST, Storage, Edge, gateway auth and persistence verified")
}

// Report fixed diagnostic categories so CI logs never need raw container output.
func logSupavisorStartup(t *testing.T, p *provisioner, dir, id string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	raw, err := p.compose(ctx, dir, id, "logs", "--no-color", "--tail", "100", "supavisor")
	if err != nil {
		t.Log("Supavisor startup logs unavailable")
		return
	}
	log := strings.ToLower(string(raw))
	for _, marker := range []string{
		"connection refused",
		"enotfound",
		"nodistribution",
		"can't set long node name",
		"epmd",
		"hostname:",
		"invalid emulator flag",
		"invalid option",
		"connection not available",
		"password authentication failed",
		"permission denied",
		"could not translate host name",
		"failed to create scheduler thread",
		"failed to create dirty",
		"out of memory",
		"no such file or directory",
		"migrations already up",
		"running supavisorweb.endpoint",
		"postgrex.error",
		"dbconnection.connectionerror",
		"matcherror",
		"argumenterror",
		"runtimeerror",
	} {
		if strings.Contains(log, marker) {
			t.Logf("Supavisor startup marker: %s", marker)
		}
	}
	raw, err = p.compose(ctx, dir, id, "ps", "-q", "supavisor")
	if err != nil || len(strings.TrimSpace(string(raw))) != 64 {
		return
	}
	raw, err = p.run(ctx, dir, "--host=unix:///var/run/docker.sock", "inspect", "--format",
		"{{.RestartCount}} {{.State.OOMKilled}} {{.State.ExitCode}}", strings.TrimSpace(string(raw)))
	if err != nil {
		return
	}
	var restarts, exitCode int
	var oomKilled bool
	if _, err = fmt.Sscan(string(raw), &restarts, &oomKilled, &exitCode); err == nil {
		t.Logf("Supavisor process: restarts=%d OOMKilled=%t exitCode=%d", restarts, oomKilled, exitCode)
	}
}
