package main

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"embed"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

//go:embed web/*
var webFiles embed.FS

type server struct {
	oidc              oidcCache
	db                *sql.DB
	key               string
	relayTransport    http.RoundTripper
	supabaseTransport http.RoundTripper
	stripeTransport   http.RoundTripper
	lookupTXT         func(context.Context, string) ([]string, error)
}
type organization struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	Role      string    `json:"role,omitempty"`
	Suspended bool      `json:"suspended"`
}
type project struct {
	Backend        string    `json:"backend"`
	Role           string    `json:"role,omitempty"`
	ID             string    `json:"id"`
	OrganizationID string    `json:"organization_id"`
	Name           string    `json:"name"`
	Runtime        string    `json:"runtime"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
}

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	d.UseNumber()
	if err := d.Decode(v); err != nil {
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
func (s *server) authorize(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		candidate := r.Header.Get("X-API-Key")
		if len(s.key) >= 32 && len(candidate) == len(s.key) && subtle.ConstantTimeCompare([]byte(candidate), []byte(s.key)) == 1 {
			s.audited(next, w, withActor(r, platformActor{Admin: true}))
			return
		}
		if !platformEnabled() {
			fail(w, 401, "unauthorized")
			return
		}
		a, e := s.platformIdentity(r)
		if e != nil {
			fail(w, 401, "platform login required")
			return
		}
		r = withActor(r, a)
		if !s.authorizePlatform(w, r, a) {
			return
		}
		s.audited(next, w, r)
	}
}

func (s *server) organizations(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if r.Method == http.MethodPost {
		var input struct {
			Name string `json:"name"`
		}
		if !decode(w, r, &input) {
			return
		}
		input.Name = strings.TrimSpace(input.Name)
		if len(input.Name) < 2 || len(input.Name) > 100 {
			fail(w, 400, "name must contain 2-100 characters")
			return
		}

		var o organization
		if !actor(r).Admin && actor(r).Personal {
			fail(w, 403, "interactive login required to create organizations")
			return
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			fail(w, 503, "database unavailable")
			return
		}
		defer tx.Rollback()
		if platformEnabled() {
			if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(736242821)"); err != nil {
				fail(w, 503, "permission lock unavailable")
				return
			}
		}
		if !actor(r).Admin {
			var locked string
			if tx.QueryRowContext(ctx, "SELECT id::text FROM platform_users WHERE id=$1::uuid FOR UPDATE", actor(r).ID).Scan(&locked) != nil {
				fail(w, 401, "unauthorized")
				return
			}
			var count int
			if tx.QueryRowContext(ctx, "SELECT count(*) FROM organization_members WHERE user_id=$1::uuid AND role='owner'", actor(r).ID).Scan(&count) != nil || count >= 10 {
				fail(w, 409, "organization ownership limit reached")
				return
			}
		}
		err = tx.QueryRowContext(ctx, "INSERT INTO organizations(name) VALUES($1) RETURNING id::text,name,created_at", input.Name).Scan(&o.ID, &o.Name, &o.CreatedAt)
		if err != nil {
			fail(w, 409, "organization could not be created")
			return
		}
		if actor(r).ID != "" {
			if _, err = tx.ExecContext(ctx, "INSERT INTO organization_members(organization_id,user_id,role) VALUES($1::uuid,$2::uuid,'owner')", o.ID, actor(r).ID); err != nil {
				fail(w, 503, "owner membership failed")
				return
			}
		}
		if tx.Commit() != nil {
			fail(w, 503, "organization persistence failed")
			return
		}

		respond(w, 201, o)
		return
	}
	query := "SELECT id::text,name,created_at,'owner',suspended FROM organizations ORDER BY created_at DESC LIMIT 100"
	args := []any{}
	if !actor(r).Admin {
		query = "SELECT o.id::text,o.name,o.created_at,m.role,o.suspended FROM organizations o JOIN organization_members m ON m.organization_id=o.id WHERE m.user_id=$1::uuid AND ($2='' OR o.id::text=$2) ORDER BY o.created_at DESC LIMIT 100"
		args = []any{actor(r).ID, actor(r).TokenOrg}
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		fail(w, 500, "database error")
		return
	}
	defer rows.Close()
	items := []organization{}
	for rows.Next() {
		var o organization
		if err := rows.Scan(&o.ID, &o.Name, &o.CreatedAt, &o.Role, &o.Suspended); err != nil {
			fail(w, 500, "database error")
			return
		}
		items = append(items, o)
	}
	if rows.Err() != nil {
		fail(w, 500, "database error")
		return
	}
	respond(w, 200, items)
}
func (s *server) projects(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if r.Method == http.MethodPost {
		var input struct {
			OrganizationID string `json:"organization_id"`
			Name           string `json:"name"`
			Runtime        string `json:"runtime"`
			Backend        string `json:"backend"`
		}
		if !decode(w, r, &input) {
			return
		}
		input.Name = strings.TrimSpace(input.Name)
		if len(input.Name) < 2 || len(input.Name) > 100 {
			fail(w, 400, "name must contain 2-100 characters")
			return
		}
		if input.Backend == "" {
			input.Backend = "core"
		}
		if input.Backend == "supabase" && os.Getenv("NBASE_SUPABASE_STACKS") != "enabled" {
			fail(w, 503, "Supabase stack provisioning is disabled")
			return
		}
		if input.Backend != "core" && input.Backend != "supabase" || input.Backend == "supabase" && input.Runtime != "docker" {
			fail(w, 400, "backend must be core or supabase (Docker only)")
			return
		}
		if input.Runtime != "docker" && input.Runtime != "kubernetes" {
			fail(w, 400, "runtime must be docker or kubernetes")
			return
		}

		if !s.requireOrganization(w, r, input.OrganizationID, 2, false) {
			return
		}
		var p project
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			fail(w, 503, "database unavailable")
			return
		}
		defer tx.Rollback()
		if platformEnabled() {
			var limit, count int
			var suspended bool
			err = tx.QueryRowContext(ctx, "SELECT p.project_limit,o.suspended FROM organizations o JOIN platform_plans p ON p.id=o.plan_id WHERE o.id=$1::uuid FOR UPDATE OF o", input.OrganizationID).Scan(&limit, &suspended)
			if err != nil {
				fail(w, 400, "invalid organization")
				return
			}
			if suspended {
				fail(w, 403, "organization suspended")
				return
			}
			if tx.QueryRowContext(ctx, "SELECT count(*) FROM projects WHERE organization_id=$1::uuid", input.OrganizationID).Scan(&count) != nil {
				fail(w, 503, "quota unavailable")
				return
			}
			if count >= limit {
				fail(w, 409, "project quota reached")
				return
			}
		}
		var creator any
		if actor(r).ID != "" {
			creator = actor(r).ID
		}
		err = tx.QueryRowContext(ctx, "INSERT INTO projects(organization_id,name,runtime,backend,created_by) VALUES($1::uuid,$2,$3,$4,$5::uuid) RETURNING id::text,organization_id::text,name,runtime,status,created_at,backend", input.OrganizationID, input.Name, input.Runtime, input.Backend, creator).Scan(&p.ID, &p.OrganizationID, &p.Name, &p.Runtime, &p.Status, &p.CreatedAt, &p.Backend)
		if err != nil {
			fail(w, 400, "invalid organization or duplicate project name")
			return
		}
		if input.Backend == "supabase" {
			for kind, hostname := range generatedProjectDomains(p.ID) {
				if hostname == rootDomain() {
					fail(w, 409, "generated hostname conflicts with platform domain")
					return
				}
				if _, err = tx.ExecContext(ctx, "INSERT INTO platform_domains(hostname,project_id,kind,verified) VALUES($1,$2::uuid,$3,true)", hostname, p.ID, kind); err != nil {
					fail(w, 409, "generated domain conflict")
					return
				}
			}
		}
		if tx.Commit() != nil {
			fail(w, 503, "project persistence failed")
			return
		}

		respond(w, 201, p)
		return
	}
	id := r.URL.Query().Get("organization_id")
	if id == "" {
		fail(w, 400, "organization_id query parameter is required")
		return
	}
	if !s.requireOrganization(w, r, id, 1, false) {
		return
	}
	role := "owner"
	query := "SELECT p.id::text,p.organization_id::text,p.name,p.runtime,p.status,p.created_at,p.backend,NULL::text FROM projects p WHERE p.organization_id=$1::uuid ORDER BY p.created_at DESC LIMIT 100"
	args := []any{id}
	if !actor(r).Admin {
		var err error
		role, err = s.organizationRole(ctx, actor(r), id)
		if err != nil {
			fail(w, 503, "project permissions unavailable")
			return
		}
		query = "SELECT p.id::text,p.organization_id::text,p.name,p.runtime,p.status,p.created_at,p.backend,g.role FROM projects p LEFT JOIN platform_project_grants g ON g.project_id=p.id AND g.user_id=$2::uuid WHERE p.organization_id=$1::uuid ORDER BY p.created_at DESC LIMIT 100"
		args = append(args, actor(r).ID)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		fail(w, 503, "project catalog unavailable")
		return
	}
	defer rows.Close()
	items := []project{}
	for rows.Next() {
		var p project
		var grant sql.NullString
		if err := rows.Scan(&p.ID, &p.OrganizationID, &p.Name, &p.Runtime, &p.Status, &p.CreatedAt, &p.Backend, &grant); err != nil {
			fail(w, 500, "database error")
			return
		}
		p.Role, err = applyProjectGrant(role, grant.String, nil)
		if err != nil {
			fail(w, 503, "project permissions unavailable")
			return
		}
		items = append(items, p)
	}
	if rows.Err() != nil {
		fail(w, 500, "database error")
		return
	}
	respond(w, 200, items)
}
func main() {
	if os.Getenv("NBASE_CORE_BACKEND") == "enabled" || os.Getenv("NBASE_EXPERIMENTAL_APP_AUTH") == "enabled" || platformEnabled() {
		if _, err := coreKey(); err != nil {
			log.Fatal(err)
		}
	}
	url := os.Getenv("DATABASE_URL")
	key := os.Getenv("NBASE_API_KEY")
	if url == "" || len(key) < 32 {
		log.Fatal("DATABASE_URL and NBASE_API_KEY (>=32 chars) are required")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err = db.PingContext(ctx); err != nil {
		log.Fatal(err)
	}
	if err = migrate(ctx, db); err != nil {
		log.Fatal(err)
	}
	s := &server{db: db, key: key}
	if platformEnabled() {
		go s.mailLoop()
		go s.platformMaintenance()
		go s.observeProjects()
	}
	if ipAccessOrigin("8081") != "" {
		for port, handler := range map[string]http.HandlerFunc{"8081": s.serveIPStudio, "8082": s.serveIPData} {
			go func(port string, handler http.HandlerFunc) {
				srv := &http.Server{Addr: ":" + port, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
				log.Printf("Temporary IP access listener :%s", port)
				log.Fatal(srv.ListenAndServe())
			}(port, handler)
		}
	}
	mux := consoleHandler(s.handler())
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	srv := &http.Server{Addr: ":" + port, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	log.Printf("nBase API listening on :%s", port)
	log.Fatal(srv.ListenAndServe())
}
func (s *server) handler() http.Handler {
	db := s.db
	mux := http.NewServeMux()
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		log.Fatal(err)
	}
	files := http.FileServer(http.FS(ui))
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.html" && consolePath() != "" {
			http.Redirect(w, r, consolePath()+"/", http.StatusPermanentRedirect)
			return
		}
		if r.URL.Path != "/" || consolePath() == "" {
			files.ServeHTTP(w, r)
			return
		}
		page, _ := webFiles.ReadFile("web/index.html")
		html := strings.ReplaceAll(string(page), `href="/`, `href="`+consolePath()+`/`)
		html = strings.ReplaceAll(html, `src="/`, `src="`+consolePath()+`/`)
		html = strings.Replace(html, "</head>", `<meta name="nbase-console-path" content="`+consolePath()+`"></head>`, 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, html)
	}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]string{"status": "ok", "service": "nbase-api"})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			fail(w, 503, "database unavailable")
			return
		}
		respond(w, 200, map[string]string{"status": "ready"})
	})
	mux.HandleFunc("GET /v1/organizations", s.authorize(s.organizations))
	mux.HandleFunc("POST /v1/organizations", s.authorize(s.organizations))
	mux.HandleFunc("POST /v1/projects/{id}/runtime/app/{action}", s.authorize(s.runtimeAction))
	mux.HandleFunc("GET /apps/{id}/", s.authorize(s.projectRoute))
	mux.HandleFunc("GET /v1/projects/{id}/route", s.authorize(s.routeInfo))
	mux.HandleFunc("GET /v1/projects/{id}/database/catalog", s.authorize(s.projectCatalog))
	mux.HandleFunc("GET /v1/projects/{id}/database/columns", s.authorize(s.projectColumns))
	mux.HandleFunc("GET /v1/projects/{id}/database/constraints", s.authorize(s.projectTableStructure))
	mux.HandleFunc("GET /v1/projects/{id}/database/rls", s.authorize(s.projectRLSStatus))
	mux.HandleFunc("GET /v1/projects/{id}/database/rls/policies", s.authorize(s.projectPolicyInventory))
	mux.HandleFunc("GET /v1/projects/{id}/database/extensions", s.authorize(s.projectDatabaseExtensions))

	s.registerCoreRoutes(mux)
	s.registerSupabaseRoutes(mux)
	s.registerPlatformRoutes(mux)
	mux.HandleFunc("GET /v1/projects/{id}/database/tables/{schema}/{table}/rows", s.authorize(s.projectTableRows))
	mux.HandleFunc("GET /v1/projects/{id}/gateway/network-readiness", s.authorize(s.gatewayNetworkReadiness))
	mux.HandleFunc("POST /v1/projects/{id}/gateway/create", s.authorize(s.dedicatedGateway))
	mux.HandleFunc("GET /v1/projects/{id}/gateway/status", s.authorize(s.dedicatedGateway))
	mux.HandleFunc("GET /v1/projects/{id}/gateway/network-probe", s.authorize(s.gatewayNetworkProbe))
	mux.HandleFunc("POST /v1/projects/{id}/proxy/deploy", s.authorize(s.reverseProxyDeploy))
	mux.HandleFunc("GET /v1/projects/{id}/proxy/preview", s.authorize(s.projectProxyPreview))
	mux.HandleFunc("GET /v1/projects/{id}/proxy/status", s.authorize(s.projectProxyStatus))
	mux.HandleFunc("GET /v1/projects/{id}/proxy/live-health", s.authorize(s.projectProxyLiveHealth))
	mux.HandleFunc("POST /v1/projects/{id}/proxy/{action}", s.authorize(s.projectProxyLifecycle))
	mux.HandleFunc("GET /v1/projects/{id}/proxy/diagnostics", s.authorize(s.projectProxyDiagnostics))
	mux.HandleFunc("POST /v1/projects/{id}/proxy/auto-recovery/{action}", s.authorize(s.projectProxyAutoRecovery))
	mux.HandleFunc("GET /v1/projects/{id}/proxy/audit", s.authorize(s.proxyAuditHistory))
	mux.HandleFunc("GET /v1/projects/{id}/proxy/metrics", s.authorize(s.projectProxyMetrics))
	mux.HandleFunc("GET /v1/projects/{id}/proxy/network-topology", s.authorize(s.projectProxyNetworkTopology))
	mux.HandleFunc("GET /v1/projects/{id}/runtime/app/preview", s.authorize(s.appPreview))
	mux.HandleFunc("GET /v1/projects/{id}/runtime/app/http-check", s.authorize(s.runtimeAction))
	mux.HandleFunc("GET /v1/projects/{id}/runtime/app/status", s.authorize(s.runtimeAction))
	mux.HandleFunc("POST /v1/projects/{id}/runtime/deploy", s.authorize(s.runtimeAction))
	mux.HandleFunc("POST /v1/projects/{id}/runtime/{action}", s.authorize(s.runtimeAction))
	mux.HandleFunc("GET /v1/projects/{id}/runtime/stats", s.authorize(s.runtimeAction))
	mux.HandleFunc("GET /v1/projects/{id}/runtime/logs", s.authorize(s.runtimeAction))
	mux.HandleFunc("GET /v1/projects/{id}/runtime/status", s.authorize(s.runtimeAction))
	mux.HandleFunc("POST /v1/projects/{id}/rotate-password", s.authorize(s.rotateProjectPassword))
	mux.HandleFunc("POST /v1/projects/{id}/provision", s.authorize(s.provisionProject))
	mux.HandleFunc("GET /v1/projects", s.authorize(s.projects))
	mux.HandleFunc("POST /v1/projects", s.authorize(s.projects))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		frameSources := "https:"
		if origin := ipAccessOrigin("8081"); origin != "" {
			frameSources += " " + origin
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-src "+frameSources+"; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		if platformEnabled() && s.db != nil && s.serveStudioHost(w, r) {
			return
		}
		mux.ServeHTTP(w, r)
	})
}
