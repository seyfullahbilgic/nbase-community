package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var identifierPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)

func dataRole(id string) string { return "nbase_d_" + strings.ReplaceAll(strings.ToLower(id), "-", "") }
func migrationRole(id string) string {
	return "nbase_m_" + strings.ReplaceAll(strings.ToLower(id), "-", "")
}
func quoted(s string) string { return pgx.Identifier{s}.Sanitize() }
func (s *server) projectDB(ctx context.Context, id string, admin bool) (*sql.DB, error) {
	if !uuidPattern.MatchString(id) {
		return nil, errors.New("invalid project")
	}
	var name, status string
	if e := s.db.QueryRowContext(ctx, "SELECT coalesce(database_name,''),status FROM projects WHERE id=$1::uuid AND backend='core'", id).Scan(&name, &status); e != nil {
		return nil, e
	}
	if status != "ready" || name != projectDatabaseName(id) {
		return nil, errors.New("project not ready")
	}
	cfg, e := pgx.ParseConfig(os.Getenv("PROJECT_POSTGRES_ADMIN_URL"))
	if e != nil || os.Getenv("PROJECT_POSTGRES_ADMIN_URL") == "" {
		return nil, errors.New("project database unavailable")
	}
	cfg.Database = name
	cfg.DefaultQueryExecMode = pgx.QueryExecModeExec
	if !admin {
		var encrypted []byte
		if e = s.db.QueryRowContext(ctx, "SELECT encrypted_password FROM project_data_credentials WHERE project_id=$1::uuid", id).Scan(&encrypted); e != nil {
			return nil, e
		}
		password, e := openCredential(id, encrypted)
		if e != nil {
			return nil, e
		}
		cfg.User = dataRole(id)
		cfg.Password = password
	}
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(2)
	db.SetConnMaxLifetime(time.Minute)
	return db, nil
}
func (s *server) migrationDB(ctx context.Context, id string) (*sql.DB, error) {
	db, e := s.projectDB(ctx, id, false)
	if e != nil {
		return nil, e
	}
	db.Close()
	var encrypted []byte
	if e = s.db.QueryRowContext(ctx, "SELECT encrypted_migration_password FROM project_data_credentials WHERE project_id=$1::uuid", id).Scan(&encrypted); e != nil {
		return nil, e
	}
	password, e := openCredential(id, encrypted)
	if e != nil {
		return nil, e
	}
	cfg, e := pgx.ParseConfig(os.Getenv("PROJECT_POSTGRES_ADMIN_URL"))
	if e != nil {
		return nil, e
	}
	cfg.Database = projectDatabaseName(id)
	cfg.User = migrationRole(id)
	cfg.Password = password
	cfg.DefaultQueryExecMode = pgx.QueryExecModeExec
	db = stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(1)
	return db, nil
}

// Explicit administrator initialization for new and pre-existing provisioned DBs.
func (s *server) coreInitialize(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "invalid project id")
		return
	}
	if _, e := coreKey(); e != nil {
		fail(w, 503, "core key unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	db, e := s.projectDB(ctx, id, true)
	if e != nil {
		fail(w, 409, "project database unavailable")
		return
	}
	defer db.Close()
	// Lock control-plane row before generating a role; repeated requests are safe.
	control, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "database unavailable")
		return
	}
	defer control.Rollback()
	var found string
	if control.QueryRowContext(ctx, "SELECT id::text FROM projects WHERE id=$1::uuid FOR UPDATE", id).Scan(&found) != nil {
		fail(w, 404, "project not found")
		return
	}
	var exists bool
	if control.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM project_data_credentials WHERE project_id=$1::uuid)", id).Scan(&exists) != nil {
		fail(w, 503, "database unavailable")
		return
	}
	if exists {
		respond(w, 200, map[string]string{"status": "initialized"})
		return
	}
	password, e := randomAuthToken()
	if e != nil {
		fail(w, 503, "credential unavailable")
		return
	}
	encrypted, e := sealCredential(id, password)
	if e != nil {
		fail(w, 503, "credential unavailable")
		return
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "database unavailable")
		return
	}
	defer tx.Rollback()
	migrationPassword, e := randomAuthToken()
	if e != nil {
		fail(w, 503, "credential unavailable")
		return
	}
	migrationEncrypted, e := sealCredential(id, migrationPassword)
	if e != nil {
		fail(w, 503, "credential unavailable")
		return
	}
	role := quoted(dataRole(id))
	dbName := quoted(projectDatabaseName(id))
	var roleExists bool
	if tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname=$1)", dataRole(id)).Scan(&roleExists) != nil {
		fail(w, 503, "role unavailable")
		return
	}
	// A previously committed project transaction can be recovered after metadata failure.
	statement := "CREATE ROLE " + role + " LOGIN"
	if roleExists {
		statement = "ALTER ROLE " + role + " LOGIN"
	}
	if _, e = tx.ExecContext(ctx, statement+" PASSWORD '"+password+"' NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS CONNECTION LIMIT 20"); e != nil {
		fail(w, 502, "role initialization failed")
		return
	}
	var migratorExists bool
	if tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname=$1)", migrationRole(id)).Scan(&migratorExists) != nil {
		fail(w, 503, "role unavailable")
		return
	}
	migratorStatement := "CREATE ROLE "
	if migratorExists {
		migratorStatement = "ALTER ROLE "
	}
	if _, e = tx.ExecContext(ctx, migratorStatement+quoted(migrationRole(id))+" LOGIN PASSWORD '"+migrationPassword+"' NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS CONNECTION LIMIT 5"); e != nil {
		fail(w, 502, "migration role initialization failed")
		return
	}
	for _, q := range []string{"REVOKE ALL ON DATABASE " + dbName + " FROM " + role, "GRANT CONNECT ON DATABASE " + dbName + " TO " + role, "REVOKE CREATE ON SCHEMA public FROM PUBLIC", "GRANT USAGE ON SCHEMA public TO " + role, "REVOKE EXECUTE ON ALL FUNCTIONS IN SCHEMA public FROM PUBLIC", "CREATE TABLE IF NOT EXISTS public.nbase_tenant_migrations(version bigint PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())", "GRANT CONNECT ON DATABASE " + dbName + " TO " + quoted(migrationRole(id)), "GRANT USAGE,CREATE ON SCHEMA public TO " + quoted(migrationRole(id)), "ALTER TABLE public.nbase_tenant_migrations OWNER TO " + quoted(migrationRole(id))} {
		if _, e = tx.ExecContext(ctx, q); e != nil {
			fail(w, 502, "database initialization failed")
			return
		}
	}
	if tx.Commit() != nil {
		fail(w, 502, "database initialization failed")
		return
	}
	if _, e = control.ExecContext(ctx, "INSERT INTO project_data_credentials(project_id,encrypted_password,encrypted_migration_password) VALUES($1::uuid,$2,$3)", id, encrypted, migrationEncrypted); e != nil {
		fail(w, 503, "credential persistence failed; retry initialization")
		return
	}
	if control.Commit() != nil {
		fail(w, 503, "credential persistence failed; retry initialization")
		return
	}
	respond(w, 200, map[string]string{"status": "initialized"})
}
func tablePolicySQL(table, role, mode string) string {
	predicate := "owner_id = nullif(current_setting('request.jwt.claim.sub',true),'')::uuid"
	if mode == "authenticated" {
		predicate = "nullif(current_setting('request.jwt.claim.sub',true),'') IS NOT NULL"
	}
	return "CREATE POLICY nbase_access ON public." + quoted(table) + " TO " + quoted(role) + " USING (" + predicate + ") WITH CHECK (" + predicate + ")"
}
func (s *server) manageTable(w http.ResponseWriter, r *http.Request) {
	id, table := r.PathValue("id"), r.PathValue("table")
	if !uuidPattern.MatchString(id) || !identifierPattern.MatchString(table) || strings.HasPrefix(table, "nbase_") {
		fail(w, 400, "invalid project or table")
		return
	}
	var in struct {
		Columns []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"columns"`
		Mode string `json:"mode"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Mode == "" {
		in.Mode = "owner"
	}
	if in.Mode != "owner" && in.Mode != "authenticated" {
		fail(w, 400, "policy mode must be owner or authenticated")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	db, e := s.projectDB(ctx, id, true)
	if e != nil {
		fail(w, 409, "project unavailable")
		return
	}
	defer db.Close()
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "database unavailable")
		return
	}
	defer tx.Rollback()
	var initialized bool
	if s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM project_data_credentials WHERE project_id=$1::uuid)", id).Scan(&initialized) != nil || !initialized {
		fail(w, 409, "initialize project core first")
		return
	}
	if _, e = tx.ExecContext(ctx, "SET LOCAL statement_timeout='5000ms'"); e != nil {
		fail(w, 503, "database unavailable")
		return
	}
	if strings.HasSuffix(r.URL.Path, "/policy") {
		var eligible bool
		e = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=$1 AND c.relkind='r' AND EXISTS(SELECT 1 FROM pg_attribute a WHERE a.attrelid=c.oid AND a.attname='owner_id' AND a.atttypid='uuid'::regtype AND NOT a.attisdropped))`, table).Scan(&eligible)
		if e != nil || !eligible {
			fail(w, 409, "policy requires an ordinary table with UUID owner_id")
			return
		}
		// Existing permissive policies must not silently weaken the requested policy.
		var other bool
		if tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_policies WHERE schemaname='public' AND tablename=$1 AND policyname<>'nbase_access')", table).Scan(&other) != nil || other {
			fail(w, 409, "remove other policies through reviewed migration first")
			return
		}
		if _, e = tx.ExecContext(ctx, "DROP POLICY IF EXISTS nbase_access ON public."+quoted(table)); e != nil {
			fail(w, 400, "policy update failed")
			return
		}
	} else {
		if len(in.Columns) > 30 {
			fail(w, 400, "at most 30 columns")
			return
		}
		cols := []string{"id uuid PRIMARY KEY DEFAULT gen_random_uuid()", "owner_id uuid NOT NULL", "created_at timestamptz NOT NULL DEFAULT now()"}
		seen := map[string]bool{"id": true, "owner_id": true, "created_at": true}
		for _, c := range in.Columns {
			if !identifierPattern.MatchString(c.Name) || seen[c.Name] {
				fail(w, 400, "invalid or duplicate column")
				return
			}
			seen[c.Name] = true
			switch c.Type {
			case "text", "integer", "bigint", "boolean", "uuid", "timestamptz", "jsonb", "numeric":
			default:
				fail(w, 400, "unsupported column type")
				return
			}
			cols = append(cols, quoted(c.Name)+" "+c.Type)
		}
		if _, e = tx.ExecContext(ctx, "CREATE TABLE public."+quoted(table)+" ("+strings.Join(cols, ",")+")"); e != nil {
			fail(w, 409, "table creation failed")
			return
		}
	}
	for _, q := range []string{"ALTER TABLE public." + quoted(table) + " OWNER TO " + quoted(migrationRole(id)), "ALTER TABLE public." + quoted(table) + " ENABLE ROW LEVEL SECURITY", "ALTER TABLE public." + quoted(table) + " FORCE ROW LEVEL SECURITY", "REVOKE ALL ON public." + quoted(table) + " FROM PUBLIC", "GRANT SELECT,INSERT,UPDATE,DELETE ON public." + quoted(table) + " TO " + quoted(dataRole(id)), tablePolicySQL(table, dataRole(id), in.Mode)} {
		if _, e = tx.ExecContext(ctx, q); e != nil {
			fail(w, 400, "table policy setup failed")
			return
		}
	}
	if tx.Commit() != nil {
		fail(w, 503, "table transaction failed")
		return
	}
	respond(w, 200, map[string]string{"table": table, "policy": in.Mode, "rls": "forced"})
}

// Parameters use the extended text protocol: JSON numbers retain their exact
// decimal spelling and nested objects are serialized for PostgreSQL's JSON parser.
func dataValue(v any) any {
	switch x := v.(type) {
	case json.Number:
		return x.String()
	case map[string]any, []any:
		raw, _ := json.Marshal(x)
		return string(raw)
	default:
		return v
	}
}
func dataQuery(method, table, rowID string, body map[string]any, limit int) (string, []any, error) {
	if !identifierPattern.MatchString(table) || strings.HasPrefix(table, "nbase_") {
		return "", nil, errors.New("invalid table")
	}
	if rowID != "" && !uuidPattern.MatchString(rowID) {
		return "", nil, errors.New("invalid row id")
	}
	name := "public." + quoted(table)
	args := []any{}
	keys := make([]string, 0, len(body))
	for k := range body {
		if !identifierPattern.MatchString(k) {
			return "", nil, errors.New("invalid column")
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	switch method {
	case "GET":
		q := "SELECT to_jsonb(t) FROM " + name + " t"
		if rowID != "" {
			args = append(args, rowID)
			q += " WHERE id=$1::uuid"
		}
		return q + " ORDER BY id LIMIT " + strconv.Itoa(limit), args, nil
	case "POST":
		if len(keys) == 0 {
			return "", nil, errors.New("empty row")
		}
		cols, values := []string{}, []string{}
		for _, k := range keys {
			cols = append(cols, quoted(k))
			args = append(args, dataValue(body[k]))
			values = append(values, fmt.Sprintf("$%d", len(args)))
		}
		return "INSERT INTO " + name + " AS t (" + strings.Join(cols, ",") + ") VALUES (" + strings.Join(values, ",") + ") RETURNING to_jsonb(t)", args, nil
	case "PATCH", "DELETE":
		if rowID == "" {
			return "", nil, errors.New("row id required")
		}
		if method == "DELETE" {
			return "DELETE FROM " + name + " AS t WHERE id=$1::uuid RETURNING to_jsonb(t)", []any{rowID}, nil
		}
		if len(keys) == 0 {
			return "", nil, errors.New("empty update")
		}
		sets := []string{}
		for _, k := range keys {
			if k == "id" || k == "owner_id" || k == "created_at" {
				return "", nil, errors.New("immutable column")
			}
			args = append(args, dataValue(body[k]))
			sets = append(sets, quoted(k)+fmt.Sprintf("=$%d", len(args)))
		}
		args = append(args, rowID)
		return "UPDATE " + name + " AS t SET " + strings.Join(sets, ",") + fmt.Sprintf(" WHERE id=$%d::uuid RETURNING to_jsonb(t)", len(args)), args, nil
	}
	return "", nil, errors.New("unsupported operation")
}
func (s *server) dataAPI(w http.ResponseWriter, r *http.Request)        { s.tableCRUD(w, r, false) }
func (s *server) adminTableCRUD(w http.ResponseWriter, r *http.Request) { s.tableCRUD(w, r, true) }
func (s *server) tableCRUD(w http.ResponseWriter, r *http.Request, admin bool) {
	id, table := r.PathValue("id"), r.PathValue("table")
	if !uuidPattern.MatchString(id) || !identifierPattern.MatchString(table) {
		fail(w, 400, "invalid project or table")
		return
	}
	if schema := r.PathValue("schema"); schema != "" && schema != "public" {
		fail(w, 400, "only public schema supported")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	var user string
	if !admin {
		c, e := s.authenticate(ctx, id, bearerToken(r))
		if e != nil {
			fail(w, 401, "unauthorized")
			return
		}
		user = c.Subject
	}
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 1 || n > 100 {
			fail(w, 400, "limit must be 1-100")
			return
		}
		limit = n
	}
	for k := range r.URL.Query() {
		if k != "limit" {
			fail(w, 400, "unsupported query parameter")
			return
		}
	}
	body := map[string]any{}
	if r.Method == "POST" || r.Method == "PATCH" {
		if !decode(w, r, &body) {
			return
		}
		if body == nil || len(body) > 32 {
			fail(w, 400, "expected row object with at most 32 fields")
			return
		}
		if !admin && r.Method == "POST" {
			if _, ok := body["owner_id"]; ok {
				fail(w, 400, "owner_id is assigned from the session")
				return
			}
			body["owner_id"] = user
		}
	}
	q, args, e := dataQuery(r.Method, table, r.PathValue("row_id"), body, limit)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	db, e := s.projectDB(ctx, id, admin)
	if e != nil {
		fail(w, 409, "project data access not initialized")
		return
	}
	defer db.Close()
	tx, e := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: r.Method == "GET"})
	if e != nil {
		fail(w, 503, "data unavailable")
		return
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "SET LOCAL statement_timeout='4000ms'"); e != nil {
		fail(w, 503, "data unavailable")
		return
	}
	if !admin {
		// Never trust config alone: fail closed if a DBA changed runtime privileges.
		var safe bool
		e = tx.QueryRowContext(ctx, `SELECT NOT r.rolsuper AND NOT r.rolbypassrls AND NOT r.rolcreaterole AND NOT r.rolcreatedb AND NOT pg_has_role(current_user,c.relowner,'USAGE') AND c.relrowsecurity AND c.relforcerowsecurity AND c.relkind='r' FROM pg_roles r,pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE r.rolname=current_user AND n.nspname='public' AND c.relname=$1`, table).Scan(&safe)
		if e != nil || !safe {
			fail(w, 403, "table must enforce RLS with a non-owner runtime role")
			return
		}
		if _, e = tx.ExecContext(ctx, "SELECT set_config('request.jwt.claim.sub',$1,true)", user); e != nil {
			fail(w, 503, "data context unavailable")
			return
		}
	}
	rows, e := tx.QueryContext(ctx, q, args...)
	if e != nil {
		fail(w, 400, "operation rejected by database or RLS policy")
		return
	}
	items := []json.RawMessage{}
	size := 0
	for rows.Next() {
		var b []byte
		if rows.Scan(&b) != nil {
			rows.Close()
			fail(w, 502, "invalid result")
			return
		}
		size += len(b)
		if size > 512*1024 {
			rows.Close()
			fail(w, 413, "result exceeds 512 KiB")
			return
		}
		items = append(items, json.RawMessage(b))
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		fail(w, 400, "operation failed")
		return
	}
	if (r.Method == "PATCH" || r.Method == "DELETE" || r.PathValue("row_id") != "") && len(items) == 0 {
		fail(w, 404, "row not found")
		return
	}
	if tx.Commit() != nil {
		fail(w, 503, "transaction failed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, 200, map[string]any{"rows": items, "limit": limit})
}

// Structured schema edits never interpolate SQL fragments or permit CASCADE.
func (s *server) alterTable(w http.ResponseWriter, r *http.Request) {
	id, table := r.PathValue("id"), r.PathValue("table")
	if !uuidPattern.MatchString(id) || !identifierPattern.MatchString(table) || strings.HasPrefix(table, "nbase_") {
		fail(w, 400, "invalid project or table")
		return
	}
	q := "DROP TABLE public." + quoted(table)
	if r.Method != "DELETE" {
		var in struct {
			Action string `json:"action"`
			Name   string `json:"name"`
			Type   string `json:"type"`
		}
		if !decode(w, r, &in) {
			return
		}
		if !identifierPattern.MatchString(in.Name) || in.Name == "id" || in.Name == "owner_id" || in.Name == "created_at" {
			fail(w, 400, "invalid or protected column")
			return
		}
		switch in.Action {
		case "add":
			switch in.Type {
			case "text", "integer", "bigint", "boolean", "uuid", "timestamptz", "jsonb", "numeric":
			default:
				fail(w, 400, "unsupported type")
				return
			}
			q = "ALTER TABLE public." + quoted(table) + " ADD COLUMN " + quoted(in.Name) + " " + in.Type
		case "drop":
			if os.Getenv("NBASE_ENABLE_UNSAFE_SQL") != "enabled" {
				fail(w, 403, "destructive schema edits disabled")
				return
			}
			q = "ALTER TABLE public." + quoted(table) + " DROP COLUMN " + quoted(in.Name)
		default:
			fail(w, 400, "action must be add or drop")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	db, e := s.migrationDB(ctx, id)
	if e != nil {
		fail(w, 409, "initialize project core first")
		return
	}
	defer db.Close()
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "schema unavailable")
		return
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "SET LOCAL lock_timeout='3000ms'"); e != nil {
		fail(w, 503, "schema unavailable")
		return
	}
	if _, e = tx.ExecContext(ctx, q); e != nil {
		fail(w, 409, "schema edit rejected")
		return
	}
	if tx.Commit() != nil {
		fail(w, 503, "schema edit failed")
		return
	}
	respond(w, 200, map[string]string{"status": "updated", "table": table})
}
