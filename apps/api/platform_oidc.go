package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
)

type oidcRuntime struct {
	provider *oidc.Provider
	config   oauth2.Config
	client   *http.Client
	issuer   string
}
type oidcCache struct {
	mu      sync.Mutex
	runtime *oidcRuntime
}

func oidcConfigured() bool {
	return os.Getenv("NBASE_OIDC_ISSUER") != "" && os.Getenv("NBASE_OIDC_CLIENT_ID") != "" && os.Getenv("NBASE_PUBLIC_ORIGIN") != ""
}
func oidcOrigin(raw string, issuer bool) bool {
	u, e := url.Parse(raw)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(raw, "\r\n") {
		return false
	}
	if !issuer && u.Path != "" && u.Path != "/" {
		return false
	}
	return u.Scheme == "https" || os.Getenv("NBASE_INSECURE_HTTP") == "enabled" && u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")
}
func (s *server) oidcRuntime(ctx context.Context) (*oidcRuntime, error) {
	s.oidc.mu.Lock()
	defer s.oidc.mu.Unlock()
	if s.oidc.runtime != nil {
		return s.oidc.runtime, nil
	}
	issuer := os.Getenv("NBASE_OIDC_ISSUER")
	origin := strings.TrimRight(os.Getenv("NBASE_PUBLIC_ORIGIN"), "/")
	if !oidcConfigured() || !oidcOrigin(issuer, true) || !oidcOrigin(origin, false) {
		return nil, errors.New("OIDC is not configured with secure origins")
	}
	client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	provider, e := oidc.NewProvider(oidc.ClientContext(ctx, client), issuer)
	if e != nil {
		return nil, errors.New("OIDC discovery unavailable")
	}
	var metadata struct {
		JWKSURI string `json:"jwks_uri"`
	}
	if provider.Claims(&metadata) != nil || !oidcOrigin(metadata.JWKSURI, true) {
		return nil, errors.New("OIDC key endpoint must use HTTPS")
	}
	endpoint := provider.Endpoint()
	for _, raw := range []string{endpoint.AuthURL, endpoint.TokenURL} {
		if !oidcOrigin(raw, true) {
			return nil, errors.New("OIDC endpoints must use HTTPS")
		}
	}
	runtime := &oidcRuntime{provider: provider, client: client, issuer: issuer, config: oauth2.Config{ClientID: os.Getenv("NBASE_OIDC_CLIENT_ID"), ClientSecret: os.Getenv("NBASE_OIDC_CLIENT_SECRET"), RedirectURL: origin + consolePath() + "/v1/platform/sso/callback", Endpoint: endpoint, Scopes: []string{oidc.ScopeOpenID, "email", "profile"}}}
	s.oidc.runtime = runtime
	return runtime, nil
}
func oidcCookie(name, value string, age int, lax bool) *http.Cookie {
	same := http.SameSiteStrictMode
	if lax {
		same = http.SameSiteLaxMode
	}
	return &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: age, HttpOnly: true, Secure: os.Getenv("NBASE_INSECURE_HTTP") != "enabled", SameSite: same}
}
func (s *server) platformOIDCStart(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	runtime, e := s.oidcRuntime(ctx)
	if e != nil {
		fail(w, 503, "enterprise sign-in is not available")
		return
	}
	var link, parent any
	if r.URL.Query().Get("link") == "1" {
		a, e := s.platformIdentity(r)
		if e != nil || a.Personal {
			fail(w, 401, "interactive login required to link an identity")
			return
		}
		link = a.ID
		parent = a.SessionHash
	}
	raw, e := randomAuthToken()
	if e != nil {
		fail(w, 503, "OIDC unavailable")
		return
	}
	nonce, e := randomAuthToken()
	if e != nil {
		fail(w, 503, "OIDC unavailable")
		return
	}
	digest := sha256.Sum256([]byte(raw))
	verifier := oauth2.GenerateVerifier()
	sealed, e := sealCredential("oidc-verifier:"+hex.EncodeToString(digest[:]), verifier)
	if e != nil {
		fail(w, 503, "OIDC unavailable")
		return
	}
	if _, e = s.db.ExecContext(ctx, "INSERT INTO platform_oidc_states(token_hash,nonce,verifier_ciphertext,link_user,parent_session,expires_at) VALUES($1,$2,$3,$4::uuid,$5,now()+interval '5 minutes')", digest[:], nonce, sealed, link, parent); e != nil {
		fail(w, 503, "OIDC state unavailable")
		return
	}
	http.SetCookie(w, oidcCookie("nbase_oidc_state", raw, 300, true))
	http.Redirect(w, r, runtime.config.AuthCodeURL(raw, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), http.StatusFound)
}
func (s *server) platformOIDCCallback(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	raw := r.URL.Query().Get("state")
	cookie, e := r.Cookie("nbase_oidc_state")
	if e != nil || len(raw) != 64 || len(cookie.Value) != 64 || subtle.ConstantTimeCompare([]byte(raw), []byte(cookie.Value)) != 1 {
		fail(w, 401, "invalid OIDC browser state")
		return
	}
	http.SetCookie(w, oidcCookie("nbase_oidc_state", "", -1, true))
	digest := sha256.Sum256([]byte(raw))
	var nonce string
	var sealed, parent []byte
	var link sql.NullString
	e = s.db.QueryRowContext(ctx, "DELETE FROM platform_oidc_states WHERE token_hash=$1 AND expires_at>now() RETURNING nonce,verifier_ciphertext,link_user::text,parent_session", digest[:]).Scan(&nonce, &sealed, &link, &parent)
	if e != nil {
		fail(w, 401, "expired or used OIDC state")
		return
	}
	if r.URL.Query().Get("error") != "" || r.URL.Query().Get("code") == "" {
		fail(w, 401, "identity provider did not authorize sign-in")
		return
	}
	runtime, e := s.oidcRuntime(ctx)
	if e != nil {
		fail(w, 503, "OIDC provider unavailable")
		return
	}
	verifier, e := openCredential("oidc-verifier:"+hex.EncodeToString(digest[:]), sealed)
	if e != nil {
		fail(w, 503, "OIDC state unavailable")
		return
	}
	token, e := runtime.config.Exchange(oidc.ClientContext(ctx, runtime.client), r.URL.Query().Get("code"), oauth2.VerifierOption(verifier))
	if e != nil {
		fail(w, 401, "OIDC code exchange failed")
		return
	}
	encoded, ok := token.Extra("id_token").(string)
	if !ok {
		fail(w, 401, "OIDC identity token required")
		return
	}
	identity, e := runtime.provider.Verifier(&oidc.Config{ClientID: runtime.config.ClientID}).Verify(oidc.ClientContext(ctx, runtime.client), encoded)
	if e != nil || len(identity.Subject) < 1 || len(identity.Subject) > 512 || len(identity.Nonce) != len(nonce) || subtle.ConstantTimeCompare([]byte(identity.Nonce), []byte(nonce)) != 1 {
		fail(w, 401, "invalid OIDC identity or nonce")
		return
	}
	var claims struct {
		Email    string `json:"email"`
		Verified bool   `json:"email_verified"`
		Name     string `json:"name"`
	}
	if identity.Claims(&claims) != nil || !claims.Verified {
		fail(w, 401, "verified identity-provider email required")
		return
	}
	email, ok := platformEmail(claims.Email)
	if !ok {
		fail(w, 401, "verified identity-provider email required")
		return
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "OIDC login unavailable")
		return
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(736242826)"); e != nil {
		fail(w, 503, "OIDC login unavailable")
		return
	}
	var uid string
	e = tx.QueryRowContext(ctx, "SELECT user_id::text FROM platform_oidc_identities WHERE issuer=$1 AND subject=$2", runtime.issuer, identity.Subject).Scan(&uid)
	if e != nil && e != sql.ErrNoRows {
		fail(w, 503, "OIDC identity unavailable")
		return
	}
	if link.Valid {
		var linkedEmail string
		var active bool
		if tx.QueryRowContext(ctx, `SELECT u.email,u.active FROM platform_users u JOIN platform_sessions ss ON ss.user_id=u.id WHERE u.id=$1::uuid AND ss.token_hash=$2 AND ss.expires_at>now() AND (u.mfa_secret IS NULL OR ss.mfa_verified) FOR UPDATE OF u`, link.String, parent).Scan(&linkedEmail, &active) != nil || !active || linkedEmail != email || uid != "" && uid != link.String {
			fail(w, 403, "identity cannot be linked to this account")
			return
		}
		uid = link.String
	} else if uid == "" {
		if os.Getenv("NBASE_OIDC_AUTO_LINK") == "enabled" {
			e = tx.QueryRowContext(ctx, "SELECT id::text FROM platform_users WHERE email=$1 AND active AND email_verified FOR UPDATE", email).Scan(&uid)
			if e != nil && e != sql.ErrNoRows {
				fail(w, 503, "OIDC user lookup failed")
				return
			}
		}
		if uid == "" {
			if os.Getenv("NBASE_PLATFORM_SIGNUP") != "enabled" {
				fail(w, 403, "sign in with your existing account and link enterprise SSO first")
				return
			}
			password, e := randomAuthToken()
			if e != nil {
				fail(w, 503, "account unavailable")
				return
			}
			hash, e := bcrypt.GenerateFromPassword([]byte(password), 12)
			if e != nil {
				fail(w, 503, "account unavailable")
				return
			}
			name := claims.Name
			if len(name) > 100 {
				name = email
			}
			if tx.QueryRowContext(ctx, "INSERT INTO platform_users(email,display_name,password_hash,email_verified) VALUES($1,$2,$3,true) RETURNING id::text", email, name, hash).Scan(&uid) != nil {
				fail(w, 409, "account exists; link enterprise SSO after signing in")
				return
			}
		}
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO platform_oidc_identities(issuer,subject,user_id) VALUES($1,$2,$3::uuid) ON CONFLICT DO NOTHING", runtime.issuer, identity.Subject, uid); e != nil {
		fail(w, 503, "OIDC identity persistence failed")
		return
	}
	var active bool
	var mfa []byte
	if tx.QueryRowContext(ctx, "SELECT active,mfa_secret FROM platform_users WHERE id=$1::uuid FOR UPDATE", uid).Scan(&active, &mfa) != nil || !active {
		fail(w, 403, "account is disabled")
		return
	}
	origin := strings.TrimRight(os.Getenv("NBASE_PUBLIC_ORIGIN"), "/")
	if link.Valid {
		if tx.Commit() != nil {
			fail(w, 503, "identity linking failed")
			return
		}
		http.Redirect(w, r, origin+consolePath()+"/#sso_linked=1", http.StatusFound)
		return
	}
	if len(mfa) > 0 {
		ticket, e := randomAuthToken()
		if e != nil {
			fail(w, 503, "MFA challenge unavailable")
			return
		}
		hash := sha256.Sum256([]byte(ticket))
		if _, e = tx.ExecContext(ctx, "INSERT INTO platform_oidc_pending(token_hash,user_id,expires_at) VALUES($1,$2::uuid,now()+interval '5 minutes')", hash[:], uid); e != nil || tx.Commit() != nil {
			fail(w, 503, "MFA challenge unavailable")
			return
		}
		http.SetCookie(w, oidcCookie("nbase_oidc_pending", ticket, 300, false))
		http.Redirect(w, r, origin+consolePath()+"/#sso_mfa="+ticket, http.StatusFound)
		return
	}
	session, e := newOIDCSession(ctx, tx, uid, false)
	if e != nil || tx.Commit() != nil {
		fail(w, 503, "OIDC session unavailable")
		return
	}
	http.SetCookie(w, oidcCookie("nbase_session", session, 8*3600, false))
	http.Redirect(w, r, consoleURL()+"/", http.StatusFound)
}
func newOIDCSession(ctx context.Context, tx *sql.Tx, uid string, mfa bool) (string, error) {
	raw, e := randomAuthToken()
	if e != nil {
		return "", e
	}
	digest := sha256.Sum256([]byte(raw))
	_, e = tx.ExecContext(ctx, "INSERT INTO platform_sessions(token_hash,user_id,mfa_verified,expires_at) VALUES($1,$2::uuid,$3,now()+interval '8 hours')", digest[:], uid, mfa)
	return raw, e
}
func (s *server) platformOIDCFinish(w http.ResponseWriter, r *http.Request) {
	if !safePlatformOrigin(r) {
		fail(w, 403, "invalid origin")
		return
	}
	var in struct {
		Ticket string `json:"ticket"`
		Code   string `json:"code"`
	}
	if !decode(w, r, &in) {
		return
	}
	cookie, e := r.Cookie("nbase_oidc_pending")
	if e != nil || len(in.Ticket) != 64 || len(cookie.Value) != 64 || subtle.ConstantTimeCompare([]byte(in.Ticket), []byte(cookie.Value)) != 1 {
		fail(w, 401, "invalid browser MFA challenge")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "MFA unavailable")
		return
	}
	defer tx.Rollback()
	hash := sha256.Sum256([]byte(in.Ticket))
	var uid string
	var encrypted []byte
	e = tx.QueryRowContext(ctx, `SELECT u.id::text,u.mfa_secret FROM platform_oidc_pending p JOIN platform_users u ON u.id=p.user_id WHERE p.token_hash=$1 AND p.expires_at>now() AND u.active FOR UPDATE OF p,u`, hash[:]).Scan(&uid, &encrypted)
	if e != nil {
		fail(w, 401, "expired MFA challenge")
		return
	}
	secret, e := openCredential("platform-mfa:"+uid, encrypted)
	if e != nil {
		fail(w, 401, "MFA challenge is no longer valid")
		return
	}
	valid := consumePlatformTOTP(ctx, tx, uid, secret, in.Code, time.Now())
	if !valid {
		code := sha256.Sum256([]byte(in.Code))
		result, e := tx.ExecContext(ctx, "DELETE FROM platform_recovery_codes WHERE user_id=$1::uuid AND code_hash=$2", uid, code[:])
		if e == nil {
			n, _ := result.RowsAffected()
			valid = n == 1
		}
	}
	if !valid {
		fail(w, 401, "invalid MFA code")
		return
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM platform_oidc_pending WHERE token_hash=$1", hash[:]); e != nil {
		fail(w, 503, "MFA unavailable")
		return
	}
	raw, e := newOIDCSession(ctx, tx, uid, true)
	if e != nil || tx.Commit() != nil {
		fail(w, 503, "session unavailable")
		return
	}
	http.SetCookie(w, oidcCookie("nbase_session", raw, 8*3600, false))
	http.SetCookie(w, oidcCookie("nbase_oidc_pending", "", -1, false))
	respond(w, 200, map[string]string{"status": "signed_in", "csrf_token": csrfToken(raw)})
}
