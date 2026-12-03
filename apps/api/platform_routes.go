package main

import (
	"net/http"
	"os"
)

func (s *server) registerPlatformRoutes(mux *http.ServeMux) {
	if !platformEnabled() {
		return
	}
	mux.HandleFunc("GET /v1/platform/config", func(w http.ResponseWriter, r *http.Request) {
		var exists bool
		if s.db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM platform_users WHERE site_admin)").Scan(&exists) != nil {
			fail(w, 503, "platform unavailable")
			return
		}
		respond(w, 200, map[string]any{"sso": oidcConfigured(), "enabled": true, "bootstrap_required": !exists, "signup": os.Getenv("NBASE_PLATFORM_SIGNUP") == "enabled" && mailConfigured(), "email": mailConfigured(), "billing": os.Getenv("NBASE_STRIPE_SECRET_KEY") != "", "public_origin": os.Getenv("NBASE_PUBLIC_ORIGIN")})
	})
	mux.HandleFunc("GET /v1/projects/{id}/overview", s.authorize(s.projectOverview))
	mux.HandleFunc("GET /v1/projects/{id}/metrics/history", s.authorize(s.projectMetricHistory))
	mux.HandleFunc("GET /v1/projects/{id}/logs/search", s.authorize(s.projectLogSearch))
	mux.HandleFunc("GET /v1/projects/{id}/alerts", s.authorize(s.projectAlerts))
	mux.HandleFunc("POST /v1/projects/{id}/alerts/{alert_id}/acknowledge", s.authorize(s.projectAlerts))
	mux.HandleFunc("GET /v1/projects/{id}/alert-rules", s.authorize(s.projectAlertRules))
	mux.HandleFunc("POST /v1/projects/{id}/alert-rules", s.authorize(s.projectAlertRules))
	mux.HandleFunc("DELETE /v1/projects/{id}/alert-rules/{rule_id}", s.authorize(s.projectAlertRules))
	mux.HandleFunc("GET /v1/platform/sso/start", authRateLimit(s.platformOIDCStart))
	mux.HandleFunc("GET /v1/platform/sso/callback", authRateLimit(s.platformOIDCCallback))
	mux.HandleFunc("POST /v1/platform/sso/finish", authRateLimit(s.platformOIDCFinish))
	mux.HandleFunc("POST /v1/platform/bootstrap", authRateLimit(s.platformBootstrap))
	mux.HandleFunc("POST /v1/platform/signup", authRateLimit(s.platformSignup))
	mux.HandleFunc("POST /v1/platform/email/verify-email", authRateLimit(s.platformEmailVerification))
	mux.HandleFunc("POST /v1/platform/login", authRateLimit(s.platformLogin))
	mux.HandleFunc("POST /v1/platform/login/mfa", authRateLimit(s.platformLoginMFA))
	mux.HandleFunc("GET /v1/platform/me", s.platformSelf(s.platformMe))
	mux.HandleFunc("POST /v1/platform/logout", s.platformSelf(s.platformLogout))
	mux.HandleFunc("POST /v1/platform/password", s.platformSelf(s.platformPassword))
	mux.HandleFunc("GET /v1/platform/mfa", s.platformSelf(s.platformMFA))
	mux.HandleFunc("POST /v1/platform/mfa", s.platformSelf(s.platformMFA))
	mux.HandleFunc("GET /v1/platform/tokens", s.platformSelf(s.platformTokens))
	mux.HandleFunc("POST /v1/platform/tokens", s.platformSelf(s.platformTokens))
	mux.HandleFunc("DELETE /v1/platform/tokens/{token_id}", s.platformSelf(s.platformTokens))
	for _, method := range []string{"GET", "POST"} {
		mux.HandleFunc(method+" /v1/organizations/{organization_id}/members", s.authorize(s.organizationMembers))
	}
	for _, method := range []string{"PATCH", "DELETE"} {
		mux.HandleFunc(method+" /v1/organizations/{organization_id}/members/{user_id}", s.authorize(s.organizationMembers))
	}
	mux.HandleFunc("GET /v1/organizations/{organization_id}/plan", s.authorize(s.organizationPlan))
	mux.HandleFunc("GET /v1/organizations/{organization_id}/usage", s.authorize(s.organizationUsage))
	mux.HandleFunc("GET /v1/organizations/{organization_id}/audit", s.authorize(s.platformAudit))
	mux.HandleFunc("PUT /v1/admin/organizations/{organization_id}/plan", s.authorize(s.adminOrganizationPlan))
	mux.HandleFunc("GET /v1/projects/{id}/secrets", s.authorize(s.platformSecrets))
	for _, method := range []string{"PUT", "DELETE"} {
		mux.HandleFunc(method+" /v1/projects/{id}/secrets/{name}", s.authorize(s.platformSecrets))
		mux.HandleFunc(method+" /v1/projects/{id}/members/{user_id}", s.authorize(s.projectGrants))
	}

	for _, method := range []string{"GET", "PATCH"} {
		mux.HandleFunc(method+" /v1/projects/{id}/settings", s.authorize(s.projectSettings))
	}
	mux.HandleFunc("POST /v1/projects/{id}/supabase/configure", s.authorize(s.projectCloudOperation))
	for _, path := range []string{"logs", "metrics", "functions", "jobs", "backups", "releases", "migrations"} {
		mux.HandleFunc("GET /v1/projects/{id}/supabase/"+path, s.authorize(s.projectCloudOperation))
	}
	for _, method := range []string{"GET", "PUT", "POST", "DELETE"} {
		mux.HandleFunc(method+" /v1/projects/{id}/supabase/functions/{name}", s.authorize(s.projectCloudOperation))
	}

	for _, path := range []string{"backups", "restore", "upgrade", "rollback", "fetch-backup", "recover", "migrations"} {
		mux.HandleFunc("POST /v1/projects/{id}/supabase/"+path, s.authorize(s.projectCloudOperation))
	}
	mux.HandleFunc("GET /v1/projects/{id}/supabase/backups/{backup_id}/download", s.authorize(s.projectBackupDownload))
	for _, method := range []string{"GET", "PUT"} {
		mux.HandleFunc(method+" /v1/projects/{id}/backups/schedule", s.authorize(s.backupSchedule))
	}

	for _, method := range []string{"GET", "POST"} {
		mux.HandleFunc(method+" /v1/projects/{id}/domains", s.authorize(s.projectDomains))
	}
	mux.HandleFunc("DELETE /v1/projects/{id}/domains/{hostname}", s.authorize(s.projectDomains))
	mux.HandleFunc("POST /v1/projects/{id}/domains/{hostname}/verify", s.authorize(s.projectDomains))
	mux.HandleFunc("POST /v1/projects/{id}/studio/session", s.authorize(s.studioTicket))

	for _, method := range []string{"GET", "POST"} {
		mux.HandleFunc(method+" /v1/admin/users", s.authorize(s.platformUsers))
	}
	mux.HandleFunc("PATCH /v1/admin/users/{user_id}", s.authorize(s.platformUsers))

	mux.HandleFunc("POST /v1/organizations/{organization_id}/billing/{action}", s.authorize(s.organizationBilling))
	mux.HandleFunc("POST /v1/billing/webhook", s.billingWebhook)

	for _, method := range []string{"GET", "POST"} {
		mux.HandleFunc(method+" /v1/projects/{id}/supabase/sso/providers", s.authorize(s.projectCloudOperation))
	}
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		mux.HandleFunc(method+" /v1/projects/{id}/supabase/sso/providers/{provider_id}", s.authorize(s.projectCloudOperation))
	}
	mux.HandleFunc("POST /v1/projects/{id}/supabase/backups/import", s.authorize(s.projectBackupImport))

}
