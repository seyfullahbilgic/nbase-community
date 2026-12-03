package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"time"
)

func loginCredentialBinding(passwordHash, mfa []byte) []byte {
	h := sha256.New()
	h.Write(passwordHash)
	h.Write(mfa)
	return h.Sum(nil)
}
func loginChallengeCookie(token string, age int) *http.Cookie {
	cookie := oidcCookie("nbase_login_pending", token, age, false)
	cookie.Path = consolePath() + "/v1/platform/login"
	return cookie
}
func loginChallengeExpired(w http.ResponseWriter) {
	http.SetCookie(w, loginChallengeCookie("", -1))
	respond(w, 401, map[string]string{"error": "Doğrulama oturumu sona erdi. E-posta ve parolanızla yeniden giriş yapın.", "code": "mfa_challenge_expired"})
}
func (s *server) platformLoginMFA(w http.ResponseWriter, r *http.Request) {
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
	cookie, err := r.Cookie("nbase_login_pending")
	if err != nil || len(in.Ticket) != 64 || len(cookie.Value) != 64 || subtle.ConstantTimeCompare([]byte(in.Ticket), []byte(cookie.Value)) != 1 {
		loginChallengeExpired(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		fail(w, 503, "MFA unavailable")
		return
	}
	defer tx.Rollback()
	digest := sha256.Sum256([]byte(in.Ticket))
	var uid string
	var passwordHash, mfa, binding []byte
	var attempts int
	err = tx.QueryRowContext(ctx, `SELECT u.id::text,u.password_hash,u.mfa_secret,c.credential_binding,c.attempts FROM platform_login_challenges c JOIN platform_users u ON u.id=c.user_id WHERE c.token_hash=$1 AND c.expires_at>now() AND c.attempts<5 AND u.active AND u.email_verified FOR UPDATE OF c,u`, digest[:]).Scan(&uid, &passwordHash, &mfa, &binding, &attempts)
	if err != nil || len(mfa) == 0 || subtle.ConstantTimeCompare(binding, loginCredentialBinding(passwordHash, mfa)) != 1 {
		loginChallengeExpired(w)
		return
	}
	secret, err := openCredential("platform-mfa:"+uid, mfa)
	if err != nil {
		fail(w, 503, "MFA unavailable")
		return
	}
	valid := consumePlatformTOTP(ctx, tx, uid, secret, in.Code, time.Now())
	if !valid && len(in.Code) == 32 {
		code := sha256.Sum256([]byte(in.Code))
		result, e := tx.ExecContext(ctx, "DELETE FROM platform_recovery_codes WHERE user_id=$1::uuid AND code_hash=$2", uid, code[:])
		if e == nil {
			n, _ := result.RowsAffected()
			valid = n == 1
		}
	}
	if !valid {
		attempts++
		if attempts >= 5 {
			_, err = tx.ExecContext(ctx, "DELETE FROM platform_login_challenges WHERE token_hash=$1", digest[:])
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE platform_login_challenges SET attempts=$2 WHERE token_hash=$1", digest[:], attempts)
		}
		if err != nil || tx.Commit() != nil {
			fail(w, 503, "MFA unavailable")
			return
		}
		if attempts >= 5 {
			loginChallengeExpired(w)
		} else {
			fail(w, 401, "Doğrulama kodu geçersiz. Tekrar deneyin.")
		}
		return
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM platform_login_challenges WHERE token_hash=$1", digest[:]); err != nil {
		fail(w, 503, "MFA unavailable")
		return
	}
	raw, err := newOIDCSession(ctx, tx, uid, true)
	if err != nil || tx.Commit() != nil {
		fail(w, 503, "session unavailable")
		return
	}
	http.SetCookie(w, oidcCookie("nbase_session", raw, 8*3600, false))
	http.SetCookie(w, loginChallengeCookie("", -1))
	respond(w, 200, map[string]string{"status": "signed_in", "csrf_token": csrfToken(raw)})
}
