package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var dbNamePattern = regexp.MustCompile(`^nbase_p_[0-9a-f]{32}$`)
var roleNamePattern = regexp.MustCompile(`^nbase_u_[0-9a-f]{32}$`)

func projectDatabaseName(id string) string {
	return "nbase_p_" + strings.ReplaceAll(strings.ToLower(id), "-", "")
}
func projectRoleName(id string) string {
	return "nbase_u_" + strings.ReplaceAll(strings.ToLower(id), "-", "")
}

func (s *server) provisionProject(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		fail(w, 400, "invalid project id")
		return
	}
	adminURL := os.Getenv("PROJECT_POSTGRES_ADMIN_URL")
	if adminURL == "" {
		fail(w, 503, "project database provisioning is disabled")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var runtime string
	err := s.db.QueryRowContext(ctx, "UPDATE projects SET status='provisioning' WHERE id=$1::uuid AND status='pending' AND backend='core' RETURNING runtime", id).Scan(&runtime)
	if err == sql.ErrNoRows {
		var status string
		err = s.db.QueryRowContext(ctx, "SELECT status FROM projects WHERE id=$1::uuid", id).Scan(&status)
		if err == sql.ErrNoRows {
			fail(w, 404, "project not found")
			return
		}
		if err != nil {
			fail(w, 500, "database error")
			return
		}
		fail(w, 409, "project cannot be provisioned from status "+status)
		return
	}
	if err != nil {
		log.Printf("claim project: %v", err)
		fail(w, 500, "database error")
		return
	}
	if runtime != "docker" {
		_, _ = s.db.ExecContext(context.Background(), "UPDATE projects SET status='pending' WHERE id=$1::uuid AND status='provisioning'", id)
		fail(w, 422, "only docker runtime is supported")
		return
	}
	name, role := projectDatabaseName(id), projectRoleName(id)
	password, err := createProjectDatabaseAndRole(ctx, adminURL, name, role)
	if err != nil {
		log.Printf("provision project %s: %v", id, err)
		_, _ = s.db.ExecContext(context.Background(), "UPDATE projects SET status='failed' WHERE id=$1::uuid AND status='provisioning'", id)
		fail(w, 502, "provisioning failed; inspect API logs")
		return
	}
	_, err = s.db.ExecContext(ctx, "UPDATE projects SET status='ready',database_name=$2,provisioned_at=now() WHERE id=$1::uuid AND status='provisioning'", id, name)
	if err != nil {
		log.Printf("persist provisioning: %v", err)
		fail(w, 500, "database created but metadata update failed; credentials cannot be recovered")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, 200, map[string]string{"id": id, "status": "ready", "database_name": name, "database_user": role, "database_password": password, "note": "Save this password now; it is returned once and is not stored by nBase."})
}

// createProjectDatabaseAndRole provisions NEW projects only. Existing Phase 5
// projects are not changed. No credentials are persisted or logged.
func createProjectDatabaseAndRole(ctx context.Context, adminURL, name, role string) (string, error) {
	if !dbNamePattern.MatchString(name) || !roleNamePattern.MatchString(role) {
		return "", fmt.Errorf("invalid generated database or role name")
	}
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	password := hex.EncodeToString(random)
	db, err := sql.Open("pgx", adminURL)
	if err != nil {
		return "", err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err = db.PingContext(ctx); err != nil {
		return "", err
	}
	var exists bool
	if err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)", name).Scan(&exists); err != nil {
		return "", err
	}
	if exists {
		return "", fmt.Errorf("database already exists; refusing to overwrite credentials")
	}
	if err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname=$1)", role).Scan(&exists); err != nil {
		return "", err
	}
	if exists {
		return "", fmt.Errorf("role already exists; refusing to rotate unknown credentials")
	}
	// Generated role name and password have strictly validated ASCII character sets.
	if _, err = db.ExecContext(ctx, "CREATE ROLE "+role+" LOGIN PASSWORD '"+password+"' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION"); err != nil {
		return "", err
	}
	if _, err = db.ExecContext(ctx, "CREATE DATABASE "+name+" OWNER "+role); err != nil {
		return "", err
	}
	if _, err = db.ExecContext(ctx, "REVOKE CONNECT ON DATABASE "+name+" FROM PUBLIC"); err != nil {
		return "", err
	}
	return password, nil
}
