package main

import (
 "context"
 "database/sql"
 "embed"
 "fmt"
 "io/fs"
 "sort"
 "strconv"
 "strings"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// migrate applies pending migrations in a transaction, guarded by a PostgreSQL
// advisory transaction lock so concurrent API replicas cannot race.
func migrate(ctx context.Context, db *sql.DB) error {
 tx, err := db.BeginTx(ctx, nil)
 if err != nil { return err }
 defer tx.Rollback()
 if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(736242810)"); err != nil { return err }
 if _, err = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (version bigint PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())"); err != nil { return err }
 entries, err := fs.ReadDir(migrationFiles, "migrations")
 if err != nil { return err }
 names := make([]string, 0, len(entries))
 for _, e := range entries { if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") { names = append(names, e.Name()) } }
 sort.Strings(names)
 for _, name := range names {
  prefix, _, ok := strings.Cut(name, "_")
  if !ok { return fmt.Errorf("invalid migration name: %s", name) }
  version, err := strconv.ParseInt(prefix, 10, 64)
  if err != nil { return fmt.Errorf("invalid migration version: %s: %w", name, err) }
  var exists bool
  if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)", version).Scan(&exists); err != nil { return err }
  if exists { continue }
  script, err := migrationFiles.ReadFile("migrations/"+name)
  if err != nil { return err }
  if _, err := tx.ExecContext(ctx, string(script)); err != nil { return fmt.Errorf("migration %s failed: %w", name, err) }
  if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations(version) VALUES($1)", version); err != nil { return err }
 }
 return tx.Commit()
}
