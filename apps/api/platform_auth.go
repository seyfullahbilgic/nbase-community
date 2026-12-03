package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"strings"
	"time"
)

type actorKey struct{}
type platformActor struct {
	ID, Email, Name, TokenOrg, Scope string
	Admin, Personal, MFAEnabled      bool
	SessionHash                      []byte
	CSRF                             string
}

func actor(r *http.Request) platformActor {
	a, _ := r.Context().Value(actorKey{}).(platformActor)
	return a
}
func withActor(r *http.Request, a platformActor) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), actorKey{}, a))
}
func platformEnabled() bool { return os.Getenv("NBASE_PLATFORM_ENABLED") == "enabled" }
func csrfToken(raw string) string {
	k, e := coreKey()
	if e != nil {
		return ""
	}
	m := hmac.New(sha256.New, k)
	m.Write([]byte("platform-csrf:" + raw))
	return hex.EncodeToString(m.Sum(nil))
}
func platformEmail(email string) (string, bool) {
	email = strings.ToLower(strings.TrimSpace(email))
	if strings.ContainsAny(email, "\r\n") {
		return "", false
	}
	a, e := mail.ParseAddress(email)
	return email, e == nil && a.Address == email && len(email) <= 254
}
func validPassword(password string) bool { return len(password) >= 12 && len(password) <= 72 }
func safePlatformOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	expected := strings.TrimRight(os.Getenv("NBASE_PUBLIC_ORIGIN"), "/")
	if expected == "" {
		scheme := "https"
		if r.TLS == nil {
			scheme = "http"
		}
		expected = scheme + "://" + r.Host
	}
	parsed, e := url.Parse(origin)
	return e == nil && parsed.User == nil && origin == expected
}
func (s *server) platformIdentity(r *http.Request) (platformActor, error) {
	a := platformActor{}
	raw := ""
	if h := bearerToken(r); strings.HasPrefix(h, "np_") {
		raw = h
		a.Personal = true
	} else if c, e := r.Cookie("nbase_session"); e == nil {
		raw = c.Value
	}
	if len(raw) != 64 && !(a.Personal && len(raw) == 67) {
		return a, errors.New("unauthorized")
	}
	digest := sha256.Sum256([]byte(raw))
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var e error
	if a.Personal {
		e = s.db.QueryRowContext(ctx, `SELECT u.id::text,u.email,u.display_name,u.site_admin,t.organization_id::text,t.scope FROM platform_tokens t JOIN platform_users u ON u.id=t.user_id WHERE t.token_hash=$1 AND t.expires_at>now() AND u.active`, digest[:]).Scan(&a.ID, &a.Email, &a.Name, &a.Admin, &a.TokenOrg, &a.Scope)
		a.Admin = false
	} else {
		e = s.db.QueryRowContext(ctx, `SELECT u.id::text,u.email,u.display_name,u.site_admin,u.mfa_secret IS NOT NULL FROM platform_sessions ss JOIN platform_users u ON u.id=ss.user_id WHERE ss.token_hash=$1 AND ss.expires_at>now() AND u.active AND (u.mfa_secret IS NULL OR ss.mfa_verified)`, digest[:]).Scan(&a.ID, &a.Email, &a.Name, &a.Admin, &a.MFAEnabled)
		a.SessionHash = digest[:]
		a.CSRF = csrfToken(raw)
	}
	if e != nil {
		return a, errors.New("unauthorized")
	}
	return a, nil
}
func platformCSRF(r *http.Request, a platformActor) bool {
	if r.Method == "GET" || r.Method == "HEAD" || a.Personal {
		return true
	}
	supplied := r.Header.Get("X-CSRF-Token")
	return safePlatformOrigin(r) && len(a.CSRF) == 64 && len(supplied) == 64 && subtle.ConstantTimeCompare([]byte(supplied), []byte(a.CSRF)) == 1
}
func (s *server) platformSelf(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a, e := s.platformIdentity(r)
		if e != nil {
			fail(w, 401, "platform login required")
			return
		}
		if !platformCSRF(r, a) {
			fail(w, 403, "invalid CSRF token or origin")
			return
		}
		next(w, withActor(r, a))
	}
}
func (s *server) platformBootstrap(w http.ResponseWriter, r *http.Request) {
	candidate := r.Header.Get("X-API-Key")
	if len(s.key) < 32 || len(candidate) != len(s.key) || subtle.ConstantTimeCompare([]byte(candidate), []byte(s.key)) != 1 {
		fail(w, 401, "administrator key required")
		return
	}
	s.createPlatformUser(w, r, true, true)
}
func (s *server) createPlatformUser(w http.ResponseWriter, r *http.Request, admin, bootstrap bool) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Name     string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	email, ok := platformEmail(in.Email)
	if !ok || !validPassword(in.Password) || len(in.Name) > 100 {
		fail(w, 400, "valid email, 12-72 byte password and name up to 100 bytes required")
		return
	}
	hash, e := bcrypt.GenerateFromPassword([]byte(in.Password), 12)
	if e != nil {
		fail(w, 503, "password hashing unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "database unavailable")
		return
	}
	defer tx.Rollback()
	if bootstrap {
		if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(736242820)"); e != nil {
			fail(w, 503, "bootstrap unavailable")
			return
		}
		var exists bool
		if tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM platform_users WHERE site_admin)").Scan(&exists) != nil || exists {
			fail(w, 409, "bootstrap already completed")
			return
		}
	}
	var id string
	e = tx.QueryRowContext(ctx, "INSERT INTO platform_users(email,display_name,password_hash,site_admin,email_verified) VALUES($1,$2,$3,$4,$5) RETURNING id::text", email, strings.TrimSpace(in.Name), hash, admin, bootstrap || actor(r).Admin).Scan(&id)
	if e != nil {
		fail(w, 409, "account could not be created")
		return
	}
	if !bootstrap && !actor(r).Admin {
		if e = issueVerificationEmail(ctx, tx, id, email); e != nil {
			fail(w, 503, "verification email queue failed")
			return
		}
	}
	if tx.Commit() != nil {
		fail(w, 503, "account persistence failed")
		return
	}
	respond(w, 201, map[string]any{"id": id, "email": email, "site_admin": admin})
}
func (s *server) platformSignup(w http.ResponseWriter, r *http.Request) {
	if os.Getenv("NBASE_PLATFORM_SIGNUP") != "enabled" || !mailConfigured() {
		fail(w, 403, "public platform signup disabled; use an invitation")
		return
	}
	if !safePlatformOrigin(r) {
		fail(w, 403, "invalid origin")
		return
	}
	s.createPlatformUser(w, r, false, false)
}
func (s *server) platformLogin(w http.ResponseWriter, r *http.Request) {
	if !safePlatformOrigin(r) {
		fail(w, 403, "invalid origin")
		return
	}
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !decode(w, r, &in) {
		return
	}
	email, ok := platformEmail(in.Email)
	if !ok || !validPassword(in.Password) {
		fail(w, 401, "invalid credentials")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "login unavailable")
		return
	}
	defer tx.Rollback()
	var id, name string
	var hash, mfa []byte
	var admin bool
	e = tx.QueryRowContext(ctx, "SELECT id::text,display_name,password_hash,mfa_secret,site_admin FROM platform_users WHERE email=$1 AND active AND email_verified FOR UPDATE", email).Scan(&id, &name, &hash, &mfa, &admin)
	if e != nil {
		bcrypt.CompareHashAndPassword([]byte("$2a$12$WqDMuM5l3MMaM1tztGBvQuh3kXzOzsKlK.eYOG4wZ/C2PfLt6HRLm"), []byte(in.Password))
		fail(w, 401, "invalid credentials")
		return
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(in.Password)) != nil {
		fail(w, 401, "invalid credentials")
		return
	}
	if len(mfa) > 0 && in.Code == "" {
		ticket, err := randomAuthToken()
		if err != nil {
			fail(w, 503, "MFA unavailable")
			return
		}
		digest := sha256.Sum256([]byte(ticket))
		if previous, e := r.Cookie("nbase_login_pending"); e == nil {
			old := sha256.Sum256([]byte(previous.Value))
			if _, err = tx.ExecContext(ctx, "DELETE FROM platform_login_challenges WHERE token_hash=$1", old[:]); err != nil {
				fail(w, 503, "MFA unavailable")
				return
			}
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO platform_login_challenges(token_hash,user_id,credential_binding,expires_at) VALUES($1,$2::uuid,$3,now()+interval '5 minutes')", digest[:], id, loginCredentialBinding(hash, mfa)); err != nil {
			fail(w, 503, "MFA unavailable")
			return
		}
		if tx.Commit() != nil {
			fail(w, 503, "MFA unavailable")
			return
		}
		http.SetCookie(w, loginChallengeCookie(ticket, 300))
		respond(w, 202, map[string]any{"mfa_required": true, "ticket": ticket, "expires_in": 300})
		return
	}
	verified := false
	if len(mfa) > 0 {
		secret, e := openCredential("platform-mfa:"+id, mfa)
		if e != nil {
			fail(w, 503, "MFA unavailable")
			return
		}
		verified = consumePlatformTOTP(ctx, tx, id, secret, in.Code, time.Now())
		if !verified {
			d := sha256.Sum256([]byte(in.Code))
			result, e := tx.ExecContext(ctx, "DELETE FROM platform_recovery_codes WHERE user_id=$1::uuid AND code_hash=$2", id, d[:])
			if e == nil {
				n, _ := result.RowsAffected()
				verified = n == 1
			}
		}
		if !verified {
			fail(w, 401, "invalid credentials or MFA code")
			return
		}
	}
	raw, e := randomAuthToken()
	if e != nil {
		fail(w, 503, "session unavailable")
		return
	}
	digest := sha256.Sum256([]byte(raw))
	expires := time.Now().Add(8 * time.Hour)
	if _, e = tx.ExecContext(ctx, "INSERT INTO platform_sessions(token_hash,user_id,mfa_verified,expires_at) VALUES($1,$2::uuid,$3,$4)", digest[:], id, verified, expires); e != nil {
		fail(w, 503, "session unavailable")
		return
	}
	if tx.Commit() != nil {
		fail(w, 503, "login unavailable")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "nbase_session", Value: raw, Path: "/", HttpOnly: true, Secure: os.Getenv("NBASE_INSECURE_HTTP") != "enabled", SameSite: http.SameSiteStrictMode, MaxAge: 8 * 3600, Expires: expires})
	respond(w, 200, map[string]any{"id": id, "email": email, "name": name, "site_admin": admin, "csrf_token": csrfToken(raw), "expires_at": expires, "mfa_enabled": len(mfa) > 0})
}
func (s *server) platformMe(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	respond(w, 200, map[string]any{"id": a.ID, "email": a.Email, "name": a.Name, "site_admin": a.Admin, "csrf_token": a.CSRF, "personal_token": a.Personal, "mfa_enabled": a.MFAEnabled})
}
func (s *server) platformLogout(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	if a.Personal {
		fail(w, 400, "use token revocation for personal tokens")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if _, e := s.db.ExecContext(ctx, "DELETE FROM platform_sessions WHERE token_hash=$1", a.SessionHash); e != nil {
		fail(w, 503, "logout unavailable")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "nbase_session", Value: "", Path: "/", HttpOnly: true, Secure: os.Getenv("NBASE_INSECURE_HTTP") != "enabled", SameSite: http.SameSiteStrictMode, MaxAge: -1})
	respond(w, 200, map[string]string{"status": "signed_out"})
}
func (s *server) platformPassword(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	if a.Personal {
		fail(w, 403, "interactive login required")
		return
	}
	var in struct {
		Current  string `json:"current_password"`
		Password string `json:"new_password"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !validPassword(in.Password) {
		fail(w, 400, "password must be 12-72 bytes")
		return
	}
	// Expensive password work must not consume a DB transaction timeout or hold
	// the user row lock. Recheck the hash under lock before committing the change.
	lookup, lookupCancel := context.WithTimeout(r.Context(), 8*time.Second)
	var old []byte
	lookupErr := s.db.QueryRowContext(lookup, "SELECT password_hash FROM platform_users WHERE id=$1::uuid AND active", a.ID).Scan(&old)
	lookupCancel()
	if lookupErr != nil || bcrypt.CompareHashAndPassword(old, []byte(in.Current)) != nil {
		fail(w, 401, "invalid current password")
		return
	}
	hash, e := bcrypt.GenerateFromPassword([]byte(in.Password), 12)
	if e != nil {
		fail(w, 503, "password hashing unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "database unavailable")
		return
	}
	defer tx.Rollback()
	var current []byte
	if tx.QueryRowContext(ctx, "SELECT password_hash FROM platform_users WHERE id=$1::uuid AND active FOR UPDATE", a.ID).Scan(&current) != nil || subtle.ConstantTimeCompare(current, old) != 1 {
		fail(w, 409, "account credentials changed; login and retry")
		return
	}
	if _, e = tx.ExecContext(ctx, "UPDATE platform_users SET password_hash=$2 WHERE id=$1::uuid", a.ID, hash); e != nil {
		fail(w, 503, "password update failed")
		return
	}
	for _, table := range []string{"platform_sessions", "platform_tokens"} {
		if _, e = tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE user_id=$1::uuid", a.ID); e != nil {
			fail(w, 503, "session revocation failed")
			return
		}
	}
	if tx.Commit() != nil {
		fail(w, 503, "password update failed")
		return
	}
	respond(w, 200, map[string]string{"status": "password_changed_login_required"})
}
