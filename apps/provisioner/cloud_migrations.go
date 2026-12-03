package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type projectMigration struct {
	Version string `json:"version"`
	Name    string `json:"name"`
	SQL     string `json:"sql"`
}

var migrationVersion = regexp.MustCompile(`^[0-9]{1,20}$`)

func migrationBatchSQL(items []projectMigration) (string, error) {
	if len(items) == 0 || len(items) > 100 {
		return "", fmt.Errorf("1-100 migration files required")
	}
	items = append([]projectMigration(nil), items...)
	sort.Slice(items, func(i, j int) bool { return versionBefore(items[i].Version, items[j].Version) })
	seen := map[string]bool{}
	total := 0
	var b strings.Builder
	b.WriteString("BEGIN; SET LOCAL statement_timeout='60s'; SET LOCAL lock_timeout='5s'; SELECT pg_advisory_xact_lock(736242825); CREATE SCHEMA IF NOT EXISTS nbase_migrations; REVOKE ALL ON SCHEMA nbase_migrations FROM PUBLIC; CREATE TABLE IF NOT EXISTS nbase_migrations.history(version text PRIMARY KEY,name text NOT NULL,checksum text NOT NULL,applied_at timestamptz NOT NULL DEFAULT now());\n")
	for _, item := range items {
		total += len(item.SQL)
		if !migrationVersion.MatchString(item.Version) || seen[item.Version] || len(item.Name) < 1 || len(item.Name) > 120 || strings.TrimSpace(item.SQL) == "" || len(item.SQL) > 256<<10 || total > 1<<20 {
			return "", fmt.Errorf("invalid migration version, name or size")
		}
		seen[item.Version] = true
		sum := sha256.Sum256([]byte(item.SQL))
		checksum := hex.EncodeToString(sum[:])
		sql := base64.StdEncoding.EncodeToString([]byte(item.SQL))
		name := base64.StdEncoding.EncodeToString([]byte(item.Name))
		// User SQL is data in a dollar-quoted DO block, never psql input. A surrounding
		// transaction rejects transaction-control/COPY STDIN and rolls back the entire batch.
		fmt.Fprintf(&b, `DO $nbase_migration$ DECLARE previous text; BEGIN
 SELECT checksum INTO previous FROM nbase_migrations.history WHERE version='%s';
 IF previous IS NOT NULL AND previous<>'%s' THEN RAISE EXCEPTION 'migration checksum mismatch'; END IF;
 IF previous IS NULL THEN
 EXECUTE convert_from(decode('%s','base64'),'UTF8');
 INSERT INTO nbase_migrations.history(version,name,checksum) VALUES('%s',convert_from(decode('%s','base64'),'UTF8'),'%s');
 END IF; END $nbase_migration$;
`, item.Version, checksum, sql, item.Version, name, checksum)
	}
	b.WriteString("NOTIFY pgrst,'reload schema'; COMMIT;")
	return b.String(), nil
}
func (p *provisioner) cloudMigrations(w http.ResponseWriter, r *http.Request, id string) {
	dir := filepath.Join(p.root, id)
	if r.Method == "GET" {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		out, e := p.compose(ctx, dir, id, "exec", "-T", "db", "psql", "-U", "postgres", "-d", "postgres", "-At", "-v", "ON_ERROR_STOP=1", "-c", `SELECT CASE WHEN to_regclass('nbase_migrations.history') IS NULL THEN '[]' ELSE NULL END`)
		if e != nil {
			fail(w, 503, "migration history unavailable")
			return
		}
		if strings.TrimSpace(string(out)) == "[]" {
			writeJSON(w, 200, []any{})
			return
		}
		out, e = p.compose(ctx, dir, id, "exec", "-T", "db", "psql", "-U", "postgres", "-d", "postgres", "-At", "-v", "ON_ERROR_STOP=1", "-c", `SELECT coalesce(json_agg(t ORDER BY version),'[]'::json) FROM (SELECT version,name,checksum,applied_at FROM nbase_migrations.history ORDER BY version LIMIT 1000) t`)
		if e != nil || !json.Valid([]byte(strings.TrimSpace(string(out)))) {
			fail(w, 503, "migration history unavailable")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(strings.TrimSpace(string(out))))
		return
	}
	if r.Method != "POST" {
		fail(w, 405, "GET or POST required")
		return
	}
	if os.Getenv("NBASE_ENABLE_PROJECT_MIGRATIONS") != "enabled" {
		fail(w, 403, "project migrations are disabled by the host operator")
		return
	}
	var in struct {
		Migrations []projectMigration `json:"migrations"`
	}
	if !decodeCloud(w, r, &in, 2<<20) {
		return
	}
	script, e := migrationBatchSQL(in.Migrations)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	p.queueCloudJob(w, r, id, "migrations", func(ctx context.Context, dir string, state *stackState) error {
		// Never include SQL in argv, error messages, job results or the API audit log.
		if e := p.streamCompose(ctx, dir, id, []string{"exec", "-T", "db", "psql", "-U", "postgres", "-d", "postgres", "-v", "ON_ERROR_STOP=1"}, strings.NewReader(script), discardMigrationOutput{}); e != nil {
			return fmt.Errorf("migration batch failed and its transaction was rolled back; review the migration SQL")
		}
		state.OperationResult = map[string]any{"files": len(in.Migrations), "status": "applied_or_already_current"}
		return nil
	})
}

type discardMigrationOutput struct{}

func (discardMigrationOutput) Write(p []byte) (int, error) { return len(p), nil }

func versionBefore(a, b string) bool {
	a = strings.TrimLeft(a, "0")
	b = strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}
