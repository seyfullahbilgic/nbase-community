package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func randomUUID() (string, error) {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	x := hex.EncodeToString(b)
	return x[:8] + "-" + x[8:12] + "-" + x[12:16] + "-" + x[16:20] + "-" + x[20:], nil
}
func decodeCloud(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(v) != nil {
		fail(w, 400, "invalid JSON payload")
		return false
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		fail(w, 400, "expected one JSON object")
		return false
	}
	return true
}
func (p *provisioner) queueCloudJob(w http.ResponseWriter, r *http.Request, id, kind string, work func(context.Context, string, *stackState) error) {
	select {
	case p.slots <- struct{}{}:
	default:
		fail(w, 429, "provisioner busy")
		return
	}
	lock, e := lockProject(p.root, id)
	if e != nil {
		<-p.slots
		fail(w, 409, "project busy or unsafe state")
		return
	}
	dir := filepath.Join(p.root, id)
	state, e := readState(dir)
	if e != nil {
		lock.Close()
		<-p.slots
		fail(w, 404, "stack not found")
		return
	}
	job, e := randomUUID()
	if e != nil {
		lock.Close()
		<-p.slots
		fail(w, 503, "job unavailable")
		return
	}
	state.OperationID = job
	state.OperationKind = kind
	state.OperationStatus = "running"
	state.OperationResult = nil
	state.Status = "provisioning"
	state.Message = ""
	if saveState(dir, state) != nil {
		lock.Close()
		<-p.slots
		fail(w, 503, "cannot persist job")
		return
	}
	go func() {
		defer lock.Close()
		defer func() { <-p.slots }()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		err := work(ctx, dir, &state)
		if err != nil {
			state.Status = "failed"
			state.OperationStatus = "failed"
			env, _ := readEnv(dir)
			if cfg, e := readCloudConfiguration(dir); e == nil {
				for k, v := range configurationSecrets(cfg) {
					env[k] = v
				}
			}
			state.Message = redactDiagnostic(err.Error(), env)
			if len(state.Message) > 2000 {
				state.Message = state.Message[:2000]
			}
		} else {
			state.OperationStatus = "succeeded"
			state.Message = ""
			if state.Status == "provisioning" {
				if services, e := p.inspect(ctx, dir, id); e == nil {
					state.Services = services
					state.Status = reconcileStatus("ready", services)
				} else {
					state.Status = "unknown"
				}
			}
		}
		saveState(dir, state)
	}()
	writeJSON(w, 202, map[string]string{"operation_id": job, "status": "running", "kind": kind, "project_id": id})
}
func writeDotEnv(dir string, env map[string]string) error {
	keys := []string{}
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		v := env[k]
		if strings.ContainsAny(v, "\r\n$") {
			return fmt.Errorf("unsafe dotenv value")
		}
		fmt.Fprintf(&b, "%s=%s\n", k, v)
	}
	path := filepath.Join(dir, ".env")
	if e := noSymlinks(path); e != nil {
		return e
	}
	temp, e := os.CreateTemp(dir, ".env-*")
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
	return os.Rename(temp.Name(), path)
}
func (p *provisioner) cloudAction(w http.ResponseWriter, r *http.Request, id, action string) bool {
	switch action {
	case "ip-access":
		if r.Method != "GET" || os.Getenv("NBASE_IP_ACCESS") != "enabled" {
			fail(w, 404, "IP access disabled")
			return true
		}
		state, e := readState(filepath.Join(p.root, id))
		allowed := e == nil && state.Status != "recovery_required" && state.OperationStatus != "running"
		path := filepath.Join(p.root, "edge", "maintenance-"+id+".json")
		if raw, e := os.ReadFile(path); e == nil {
			var maintenance bool
			if json.Unmarshal(raw, &maintenance) != nil || maintenance {
				allowed = false
			}
		} else if !os.IsNotExist(e) {
			allowed = false
		}
		writeJSON(w, 200, map[string]bool{"allowed": allowed})
		return true

	case "migrations":
		p.cloudMigrations(w, r, id)
		return true
	case "capabilities":
		_, _, e := backupCurrentKey()
		writeJSON(w, 200, map[string]any{"backups": e == nil, "restore": os.Getenv("NBASE_ENABLE_RESTORE") == "enabled", "egress": os.Getenv("NBASE_ALLOW_PROJECT_EGRESS") == "enabled"})
		return true
	case "jobs":
		if r.Method != "GET" {
			fail(w, 405, "GET required")
			return true
		}
		p.jobHistory(w, r, id)
		return true
	case "configure":
		if r.Method != "POST" {
			fail(w, 405, "POST required")
			return true
		}
		var cfg cloudConfiguration
		if !decodeCloud(w, r, &cfg, 2<<20) {
			return true
		}
		if e := validateCloudConfiguration(cfg); e != nil {
			fail(w, 400, e.Error())
			return true
		}
		p.queueCloudJob(w, r, id, "configure", func(ctx context.Context, dir string, state *stackState) error {
			old, e := readCloudConfiguration(dir)
			if e != nil {
				return e
			}
			if cfg.Revision < old.Revision {
				return fmt.Errorf("stale configuration revision")
			}
			env, e := readEnv(dir)
			if e != nil {
				return e
			}
			oldEnv := map[string]string{}
			for k, v := range env {
				oldEnv[k] = v
			}
			if old.Storage.Backend != cfg.Storage.Backend && old.Storage.Backend != "" {
				out, e := p.compose(ctx, dir, id, "exec", "-T", "db", "psql", "-U", "postgres", "-d", "postgres", "-At", "-c", "SELECT count(*) FROM storage.objects")
				if e != nil || strings.TrimSpace(string(out)) != "0" {
					return fmt.Errorf("storage backend changes require an empty bucket catalog; migrate objects first")
				}
			}
			configurationEnvironment(env, cfg)
			rendered, e := renderStack(dir, id, env)
			if e != nil {
				return e
			}
			applyCloudConfiguration(rendered, cfg)
			oldCompose, e := os.ReadFile(filepath.Join(dir, "compose.json"))
			if e != nil {
				return e
			}
			if e = writeDotEnv(dir, env); e != nil {
				return e
			}
			if e = atomicJSON(filepath.Join(dir, "configuration.json"), cfg); e != nil {
				return e
			}
			if e = atomicJSON(filepath.Join(dir, "compose.json"), rendered); e != nil {
				return e
			}
			if out, e := p.compose(ctx, dir, id, "up", "-d", "--wait", "--wait-timeout", "240"); e != nil {
				writeDotEnv(dir, oldEnv)
				atomicJSON(filepath.Join(dir, "configuration.json"), old)
				var previous any
				json.Unmarshal(oldCompose, &previous)
				atomicJSON(filepath.Join(dir, "compose.json"), previous)
				p.compose(ctx, dir, id, "up", "-d", "--wait", "--wait-timeout", "240")
				return fmt.Errorf("configuration apply failed and previous settings were restored: %s", out)
			}
			state.ConfigurationRevision = cfg.Revision
			state.Endpoint = env["SUPABASE_PUBLIC_URL"]
			return nil
		})
		return true
	case "log-batch":
		if r.Method != "GET" {
			fail(w, 405, "GET required")
			return true
		}
		p.cloudLogBatch(w, r, id)
		return true
	case "logs":
		if r.Method != "GET" {
			fail(w, 405, "GET required")
			return true
		}
		p.cloudLogs(w, r, id)
		return true
	case "metrics":
		if r.Method != "GET" {
			fail(w, 405, "GET required")
			return true
		}
		p.cloudMetrics(w, r, id)
		return true
	case "functions":
		if r.Method != "GET" {
			fail(w, 405, "GET required")
			return true
		}
		p.listFunctions(w, r, id)
		return true
	}
	return false
}
