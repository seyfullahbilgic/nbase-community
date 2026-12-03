package main

import (
	"net/http"
	"os"
)

func (s *server) registerCoreRoutes(mux *http.ServeMux) {
	if os.Getenv("NBASE_CORE_BACKEND") != "enabled" && os.Getenv("NBASE_EXPERIMENTAL_APP_AUTH") != "enabled" {
		return
	}
	mux.HandleFunc("POST /v1/projects/{id}/auth/users", s.authorize(s.appAuthRegister))
	mux.HandleFunc("GET /v1/projects/{id}/auth/users", s.authorize(s.appAuthUsers))
	mux.HandleFunc("DELETE /v1/projects/{id}/auth/users/{user_id}", s.authorize(s.appAuthDeleteUser))
	mux.HandleFunc("GET /v1/projects/{id}/auth/users/{user_id}/sessions", s.authorize(s.appAuthSessions))
	mux.HandleFunc("POST /v1/projects/{id}/auth/users/{user_id}/revoke-sessions", s.authorize(s.appAuthRevokeUserSessions))
	mux.HandleFunc("POST /v1/projects/{id}/auth/token", authRateLimit(s.appAuthLogin))
	mux.HandleFunc("POST /v1/projects/{id}/auth/refresh", authRateLimit(s.appAuthRefresh))
	mux.HandleFunc("GET /v1/projects/{id}/auth/me", s.appAuthMe)
	mux.HandleFunc("POST /v1/projects/{id}/auth/logout", s.appAuthLogout)
	mux.HandleFunc("POST /v1/projects/{id}/auth/logout-all", s.appAuthLogoutAll)
	if os.Getenv("NBASE_CORE_BACKEND") != "enabled" {
		return
	}
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		mux.HandleFunc(method+" /v1/projects/{id}/relay", s.authorize(s.configureRelay))
	}
	mux.HandleFunc("POST /v1/projects/{id}/database/initialize", s.authorize(s.coreInitialize))
	mux.HandleFunc("POST /v1/projects/{id}/database/tables/{table}", s.authorize(s.manageTable))
	mux.HandleFunc("PUT /v1/projects/{id}/database/tables/{table}/policy", s.authorize(s.manageTable))
	mux.HandleFunc("PATCH /v1/projects/{id}/database/tables/{table}/columns", s.authorize(s.alterTable))
	if os.Getenv("NBASE_ENABLE_UNSAFE_SQL") == "enabled" {
		mux.HandleFunc("DELETE /v1/projects/{id}/database/tables/{table}", s.authorize(s.alterTable))
	}
	mux.HandleFunc("GET /v1/projects/{id}/database/migrations", s.authorize(s.tenantMigrations))
	if os.Getenv("NBASE_ENABLE_UNSAFE_SQL") == "enabled" {
		mux.HandleFunc("POST /v1/projects/{id}/database/migrations", s.authorize(s.tenantMigrations))
	}
	mux.HandleFunc("POST /v1/projects/{id}/database/sql/read-only", s.authorize(s.projectSQLReadOnly))
	for _, method := range []string{"GET", "POST", "PATCH", "DELETE"} {
		mux.HandleFunc(method+" /v1/projects/{id}/rest/v1/{table}", s.dataAPI)
		mux.HandleFunc(method+" /v1/projects/{id}/rest/v1/{table}/{row_id}", s.dataAPI)
		mux.HandleFunc(method+" /v1/projects/{id}/database/tables/{schema}/{table}/records", s.authorize(s.adminTableCRUD))
		mux.HandleFunc(method+" /v1/projects/{id}/database/tables/{schema}/{table}/records/{row_id}", s.authorize(s.adminTableCRUD))
	}
}
