package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var projectID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

const upstreamCommit = "0bd4b8db484b1dc0b76428e569fe4ccd1f10ef15"

type provisioner struct {
	root, token string
	slots       chan struct{}
	run         commandRunner
	stream      streamRunner
}
type stackInput struct {
	HTTPPort      int    `json:"http_port"`
	MemoryMB      int    `json:"memory_mb"`
	CPUMillicores int    `json:"cpu_millicores"`
	PublicURL     string `json:"public_url"`
	SiteURL       string `json:"site_url"`
}
type stackState struct {
	LastBackup            time.Time      `json:"last_backup_at,omitempty"`
	OperationResult       map[string]any `json:"operation_result,omitempty"`
	ProjectID             string         `json:"project_id"`
	Status                string         `json:"status"`
	Upstream              string         `json:"upstream_commit"`
	Endpoint              string         `json:"endpoint,omitempty"`
	Message               string         `json:"message,omitempty"`
	LastOperationMessage  string         `json:"last_operation_message,omitempty"`
	Updated               time.Time      `json:"updated_at"`
	Services              []serviceState `json:"services,omitempty"`
	OperationID           string         `json:"operation_id,omitempty"`
	OperationKind         string         `json:"operation_kind,omitempty"`
	OperationStatus       string         `json:"operation_status,omitempty"`
	ConfigurationRevision int64          `json:"configuration_revision"`
}
type serviceState struct {
	Service  string `json:"service"`
	State    string `json:"state"`
	Health   string `json:"health,omitempty"`
	ExitCode int    `json:"exit_code"`
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(value)
}
func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
func (p *provisioner) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok", "upstream_commit": upstreamCommit})
	})
	mux.HandleFunc("/v1/stacks/{id}/{action}", p.stackAction)
	mux.HandleFunc("/v1/stacks/{id}/functions/{name}", p.functionAction)
	mux.HandleFunc("/v1/stacks/{id}/sso/providers", p.ssoProviders)
	mux.HandleFunc("/v1/stacks/{id}/sso/providers/{provider_id}", p.ssoProviders)
	mux.HandleFunc("GET /v1/stacks/{id}/backups/{backup_id}/download", p.backupDownload)
	mux.HandleFunc("POST /v1/stacks/{id}/backups/import", p.importBackup)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			candidate := r.Header.Get("X-Provisioner-Token")
			if len(p.token) < 32 || len(candidate) != len(p.token) || subtle.ConstantTimeCompare([]byte(candidate), []byte(p.token)) != 1 {
				fail(w, 401, "unauthorized")
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}
func (p *provisioner) stackAction(w http.ResponseWriter, r *http.Request) {
	id, action := r.PathValue("id"), r.PathValue("action")
	if !projectID.MatchString(id) {
		fail(w, 400, "invalid project UUID")
		return
	}
	dir := filepath.Join(p.root, id)
	if p.edgeAction(w, r, id, action) || p.backupAction(w, r, id, action) || p.releaseAction(w, r, id, action) || p.cloudAction(w, r, id, action) {
		return
	}
	if action == "status" && r.Method == "GET" {
		state, e := readState(dir)
		if e != nil {
			p.missingStack(w, r, id, e)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		services, e := p.inspect(ctx, dir, id)
		if e != nil {
			fail(w, 503, "Docker status unavailable")
			return
		}
		if os.Getenv("NBASE_IP_ACCESS") == "enabled" && len(services) > 0 {
			if e = p.connectIngress(ctx, dir, id); e != nil {
				fail(w, 503, "IP ingress attachment failed")
				return
			}
		}
		state.Services = services
		state.Status = reconcileStatus(state.Status, services)
		if state.Status == "provisioning" || state.OperationStatus == "running" {
			if lock, e := lockProject(p.root, id); e == nil {
				if state.Status == "provisioning" {
					state.Status = "failed"
				}
				if state.Message == "" {
					state.Message = "previous operation interrupted; retry deploy or start"
				}
				state.OperationStatus = "failed"
				saveState(dir, state)
				lock.Close()
			}
		}
		// Message belongs to the stored operation, not necessarily current health.
		// Keep the failed operation/history intact; separate it in the live response.
		if state.Status == "ready" && state.OperationStatus == "failed" && state.Message != "" {
			state.LastOperationMessage = state.Message
			state.Message = ""
		}
		writeJSON(w, 200, state)
		return
	}
	if action == "connection" && r.Method == "GET" {
		env, e := readEnv(dir)
		if e != nil {
			fail(w, 404, "stack not found")
			return
		}
		state, e := readState(dir)
		if e != nil {
			fail(w, 404, "stack not found")
			return
		}
		writeJSON(w, 200, map[string]string{"project_id": id, "url": state.Endpoint, "anon_key": env["ANON_KEY"], "auth": "Supabase Auth /auth/v1; legacy nBase JWTs are not interchangeable"})
		return
	}
	if action == "credentials" && r.Method == "POST" {
		var in struct {
			Reveal bool `json:"reveal"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		if d.Decode(&in) != nil || !in.Reveal {
			fail(w, 400, "explicit reveal:true required")
			return
		}
		var extra any
		if d.Decode(&extra) != io.EOF {
			fail(w, 400, "expected one JSON object")
			return
		}
		env, e := readEnv(dir)
		if e != nil {
			fail(w, 404, "stack not found")
			return
		}
		writeJSON(w, 200, map[string]string{"url": env["SUPABASE_PUBLIC_URL"], "anon_key": env["ANON_KEY"], "service_role_key": env["SERVICE_ROLE_KEY"], "database_password": env["POSTGRES_PASSWORD"], "dashboard_username": env["DASHBOARD_USERNAME"], "dashboard_password": env["DASHBOARD_PASSWORD"]})
		return
	}

	if action != "deploy" && action != "start" && action != "stop" && action != "restart" {
		fail(w, 404, "unknown stack action")
		return
	}
	if r.Method != "POST" {
		fail(w, 405, "POST required")
		return
	}
	input := stackInput{}
	if action == "deploy" {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if e := decoder.Decode(&input); e != nil {
			fail(w, 400, "invalid deployment JSON")
			return
		}
		var extra any
		if decoder.Decode(&extra) != io.EOF {
			fail(w, 400, "expected one JSON object")
			return
		}
		if e := validateInput(input); e != nil {
			fail(w, 400, e.Error())
			return
		}
	}
	select {
	case p.slots <- struct{}{}:
	default:
		fail(w, 429, "provisioner busy; retry later")
		return
	}
	lock, e := lockProject(p.root, id)
	if e != nil {
		<-p.slots
		fail(w, 409, "project is busy or state directory is unsafe")
		return
	}
	if action == "deploy" {
		if _, readErr := readEnv(dir); os.IsNotExist(readErr) {
			for _, name := range []string{"state.json", "compose.json"} {
				if _, fileErr := os.Lstat(filepath.Join(dir, name)); fileErr == nil || !os.IsNotExist(fileErr) {
					lock.Close()
					<-p.slots
					stackProblem(w, 409, "state_missing", "Projenin metadata dosyaları var fakat anahtar dosyası erişilemiyor. Eski state/anahtar yedeğini geri bağlayın; yeni anahtar oluşturulmadı.")
					return
				}
			}

			ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
			owned, inspectErr := p.ownedResources(ctx, id)
			cancel()
			if inspectErr != nil || owned {
				lock.Close()
				<-p.slots
				if owned {
					stackProblem(w, 409, "state_missing", "Mevcut Docker kaynaklarının state/anahtar dosyaları kayıp. Eski state mount'unu geri bağlayın; güvenlik için yeni anahtar oluşturulmadı.")
				} else {
					stackProblem(w, 503, "inventory_unavailable", "Docker envanteri doğrulanamadı; yeni anahtar oluşturulmadı.")
				}
				return
			}
		}
		if e = p.prepare(dir, id, input); e != nil {
			lock.Close()
			<-p.slots
			fail(w, 409, e.Error())
			return
		}
	} else if _, e = readState(dir); e != nil {
		lock.Close()
		<-p.slots
		fail(w, 404, "stack not found")
		return
	}
	state, _ := readState(dir)
	state.OperationID, _ = randomUUID()
	state.OperationKind = action
	state.OperationStatus = "running"
	state.OperationResult = nil
	state.Status = "provisioning"
	state.Message = ""
	state.Updated = time.Now().UTC()
	if e = saveState(dir, state); e != nil {
		lock.Close()
		<-p.slots
		fail(w, 503, "cannot persist operation")
		return
	}
	go func() {
		defer lock.Close()
		defer func() { <-p.slots }()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		p.operate(ctx, dir, id, action, state)
	}()
	writeJSON(w, 202, map[string]string{"project_id": id, "status": "provisioning", "action": action, "operation_id": state.OperationID})
}
func main() {
	root := os.Getenv("NBASE_STACK_STATE_ROOT")
	token := os.Getenv("NBASE_PROVISIONER_TOKEN")
	if !filepath.IsAbs(root) || len(token) < 32 {
		log.Fatal("absolute NBASE_STACK_STATE_ROOT and NBASE_PROVISIONER_TOKEN (32+ characters) required")
	}
	if e := secureRoot(root); e != nil {
		log.Fatal("unsafe state root: ", e)
	}
	p := &provisioner{root: root, token: token, slots: make(chan struct{}, 2), run: runDocker}
	srv := &http.Server{Addr: ":8092", Handler: p.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	log.Printf("nBase Supabase provisioner: upstream %s", upstreamCommit)
	if e := srv.ListenAndServe(); !errors.Is(e, http.ErrServerClosed) {
		log.Fatal(e)
	}
}
