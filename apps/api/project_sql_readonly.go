package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

// projectSQLReadOnly executes one SELECT statement for administrator diagnostics.
// It is not a general SQL editor. Transaction-level READ ONLY is enforced by
// PostgreSQL, not by string matching alone.
func (s *server) projectSQLReadOnly(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "invalid project id")
		return
	}
	var in struct {
		Query string `json:"query"`
	}
	if !decode(w, r, &in) {
		return
	}
	q := strings.TrimSpace(in.Query)
	if len(q) == 0 || len(q) > 4096 || !strings.HasPrefix(strings.ToUpper(q), "SELECT ") {
		fail(w, 400, "only a single SELECT query up to 4096 bytes is allowed")
		return
	}
	// The extended query protocol rejects multiple SQL commands in one statement.
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var name sql.NullString
	var status string
	err := s.db.QueryRowContext(ctx, "SELECT database_name,status FROM projects WHERE id=$1::uuid", id).Scan(&name, &status)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "project not found")
		return
	}
	if err != nil {
		fail(w, 500, "database error")
		return
	}
	if status != "ready" || !name.Valid || name.String != projectDatabaseName(id) || !dbNamePattern.MatchString(name.String) {
		fail(w, 409, "project database is not ready")
		return
	}
	db, err := s.projectDB(ctx, id, false)
	if err != nil {
		fail(w, 409, "initialize project core first")
		return
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelReadCommitted})
	if err != nil {
		fail(w, 502, "database unavailable")
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SET LOCAL statement_timeout = '3000ms'"); err != nil {
		fail(w, 502, "query setup failed")
		return
	}
	if _, err = tx.ExecContext(ctx, "SET LOCAL idle_in_transaction_session_timeout = '4000ms'"); err != nil {
		fail(w, 502, "query setup failed")
		return
	}
	rows, err := tx.QueryContext(ctx, q)
	if err != nil {
		fail(w, 400, "query rejected")
		return
	}
	columns, err := rows.Columns()
	if err != nil {
		rows.Close()
		fail(w, 502, "query result unavailable")
		return
	}
	if len(columns) > 64 {
		rows.Close()
		fail(w, 413, "too many result columns")
		return
	}
	results := make([]map[string]any, 0)
	total := 0
	for rows.Next() {
		if len(results) >= 100 {
			break
		}
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			rows.Close()
			fail(w, 502, "query scan failed")
			return
		}
		item := make(map[string]any, len(columns))
		for i, col := range columns {
			switch v := values[i].(type) {
			case []byte:
				if len(v) > 16384 {
					rows.Close()
					fail(w, 413, "value too large")
					return
				}
				item[col] = string(v)
				total += len(v)
			case string:
				if len(v) > 16384 {
					rows.Close()
					fail(w, 413, "value too large")
					return
				}
				item[col] = v
				total += len(v)
			default:
				item[col] = v
			}
		}
		if total > 262144 {
			rows.Close()
			fail(w, 413, "result too large")
			return
		}
		results = append(results, item)
	}
	readErr := rows.Err()
	rows.Close()
	if readErr != nil {
		fail(w, 502, "query interrupted")
		return
	}
	if err := tx.Commit(); err != nil {
		fail(w, 502, "query transaction failed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, 200, map[string]any{"project_id": id, "columns": columns, "rows": results, "limit": 100, "warning": "Restricted runtime role; RLS enforced, no end-user identity attached"})
}
