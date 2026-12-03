package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"time"
)

func (s *server) tenantMigrations(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "invalid project id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	db, e := s.migrationDB(ctx, id)
	if e != nil {
		fail(w, 409, "project unavailable")
		return
	}
	defer db.Close()
	if r.Method == "GET" {
		rows, e := db.QueryContext(ctx, "SELECT version,checksum,applied_at FROM public.nbase_tenant_migrations ORDER BY version LIMIT 200")
		if e != nil {
			fail(w, 409, "initialize project core first")
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var version int64
			var checksum string
			var applied time.Time
			if rows.Scan(&version, &checksum, &applied) != nil {
				fail(w, 503, "migration history unavailable")
				return
			}
			items = append(items, map[string]any{"version": version, "checksum": checksum, "applied_at": applied})
		}
		if rows.Err() != nil {
			fail(w, 503, "migration history unavailable")
			return
		}
		respond(w, 200, map[string]any{"migrations": items})
		return
	}
	var in struct {
		Version int64  `json:"version"`
		SQL     string `json:"sql"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Version < 1 || len(in.SQL) < 1 || len(in.SQL) > 65536 {
		fail(w, 400, "positive version and SQL up to 64 KiB required")
		return
	}
	hash := sha256.Sum256([]byte(in.SQL))
	checksum := hex.EncodeToString(hash[:])
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "migration unavailable")
		return
	}
	defer tx.Rollback()
	for _, q := range []string{"SET LOCAL statement_timeout='10000ms'", "SET LOCAL lock_timeout='3000ms'", "SELECT pg_advisory_xact_lock(736242811)"} {
		if _, e = tx.ExecContext(ctx, q); e != nil {
			fail(w, 503, "migration setup failed")
			return
		}
	}
	var old string
	e = tx.QueryRowContext(ctx, "SELECT checksum FROM public.nbase_tenant_migrations WHERE version=$1", in.Version).Scan(&old)
	if e == nil {
		if old != checksum {
			fail(w, 409, "migration checksum mismatch")
			return
		}
		respond(w, 200, map[string]string{"status": "already_applied"})
		return
	}
	if !errors.Is(e, sql.ErrNoRows) {
		fail(w, 503, "migration history unavailable")
		return
	}
	// One extended-protocol statement, executed as this project's non-superuser login.
	stmt, prepareErr := tx.PrepareContext(ctx, in.SQL)
	if prepareErr != nil {
		fail(w, 400, "migration rejected (one SQL statement per version)")
		return
	}
	defer stmt.Close()
	if _, e = stmt.ExecContext(ctx); e != nil {
		fail(w, 400, "migration rejected")
		return
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO public.nbase_tenant_migrations(version,checksum) VALUES($1,$2)", in.Version, checksum); e != nil {
		fail(w, 409, "migration version conflict")
		return
	}
	if tx.Commit() != nil {
		fail(w, 503, "migration commit failed")
		return
	}
	respond(w, 200, map[string]string{"status": "applied", "checksum": checksum})
}
