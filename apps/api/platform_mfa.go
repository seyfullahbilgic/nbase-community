package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	qrcode "github.com/skip2/go-qrcode"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func totp(secret string, counter int64) (string, error) {
	if counter < 0 {
		return "", fmt.Errorf("invalid TOTP counter")
	}
	key, e := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(secret))
	if e != nil {
		return "", e
	}
	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, uint64(counter))
	h := hmac.New(sha1.New, key)
	h.Write(buf)
	sum := h.Sum(nil)
	offset := sum[len(sum)-1] & 15
	code := (binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff) % 1000000
	return fmt.Sprintf("%06d", code), nil
}
func validTOTP(secret, code string, now time.Time) bool {
	if len(code) != 6 {
		return false
	}
	valid := 0
	for offset := -1; offset <= 1; offset++ {
		expected, e := totp(secret, now.Unix()/30+int64(offset))
		if e == nil {
			valid |= subtle.ConstantTimeCompare([]byte(expected), []byte(code))
		}
	}
	return valid == 1
}

// Atomically consume a TOTP counter while holding the user row lock. Codes cannot be replayed.
func consumePlatformTOTP(ctx context.Context, tx *sql.Tx, id, secret, code string, now time.Time) bool {
	if len(code) != 6 {
		return false
	}
	for offset := int64(-1); offset <= 1; offset++ {
		counter := now.Unix()/30 + offset
		expected, e := totp(secret, counter)
		if e != nil || subtle.ConstantTimeCompare([]byte(expected), []byte(code)) != 1 {
			continue
		}
		result, e := tx.ExecContext(ctx, "UPDATE platform_users SET mfa_last_counter=$2 WHERE id=$1::uuid AND mfa_last_counter<$2", id, counter)
		if e != nil {
			return false
		}
		n, _ := result.RowsAffected()
		return n == 1
	}
	return false
}
func (s *server) platformMFA(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	if a.Personal {
		fail(w, 403, "interactive login required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if r.Method == "GET" {
		var enabled bool
		if s.db.QueryRowContext(ctx, "SELECT mfa_secret IS NOT NULL FROM platform_users WHERE id=$1::uuid", a.ID).Scan(&enabled) != nil {
			fail(w, 503, "MFA unavailable")
			return
		}
		respond(w, 200, map[string]bool{"enabled": enabled})
		return
	}
	var in struct {
		Action   string `json:"action"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !decode(w, r, &in) {
		return
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "MFA unavailable")
		return
	}
	defer tx.Rollback()
	var hash, active, pending []byte
	if tx.QueryRowContext(ctx, "SELECT password_hash,mfa_secret,mfa_pending FROM platform_users WHERE id=$1::uuid FOR UPDATE", a.ID).Scan(&hash, &active, &pending) != nil {
		fail(w, 401, "unauthorized")
		return
	}
	if in.Action == "setup" {
		if len(active) > 0 {
			fail(w, 409, "MFA already enabled; disable it first")
			return
		}
		if bcrypt.CompareHashAndPassword(hash, []byte(in.Password)) != nil {
			fail(w, 401, "invalid password")
			return
		}
		random := make([]byte, 20)
		if _, e = rand.Read(random); e != nil {
			fail(w, 503, "MFA unavailable")
			return
		}
		secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(random)
		encrypted, e := sealCredential("platform-mfa:"+a.ID, secret)
		if e != nil {
			fail(w, 503, "encryption unavailable")
			return
		}
		if _, e = tx.ExecContext(ctx, "UPDATE platform_users SET mfa_pending=$2 WHERE id=$1::uuid", a.ID, encrypted); e != nil {
			fail(w, 503, "MFA persistence failed")
			return
		}
		if tx.Commit() != nil {
			fail(w, 503, "MFA persistence failed")
			return
		}
		uri := "otpauth://totp/" + url.PathEscape("nBase:"+a.Email) + "?secret=" + secret + "&issuer=nBase&algorithm=SHA1&digits=6&period=30"
		png, err := qrcode.Encode(uri, qrcode.Medium, 320)
		if err != nil {
			fail(w, 503, "QR code unavailable; start setup again")
			return
		}
		respond(w, 200, map[string]string{"secret": secret, "otpauth_uri": uri, "qr_code": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)})
		return
	}
	if in.Action == "confirm" {
		secret, e := openCredential("platform-mfa:"+a.ID, pending)
		if e != nil || !consumePlatformTOTP(ctx, tx, a.ID, secret, in.Code, time.Now()) {
			fail(w, 401, "invalid MFA code")
			return
		}
		codes := []string{}
		for i := 0; i < 8; i++ {
			code, e := randomAuthToken()
			if e != nil {
				fail(w, 503, "recovery codes unavailable")
				return
			}
			code = code[:32]
			h := sha256.Sum256([]byte(code))
			if _, e = tx.ExecContext(ctx, "INSERT INTO platform_recovery_codes(user_id,code_hash) VALUES($1::uuid,$2)", a.ID, h[:]); e != nil {
				fail(w, 503, "recovery codes unavailable")
				return
			}
			codes = append(codes, code)
		}
		for _, q := range []string{"UPDATE platform_users SET mfa_secret=mfa_pending,mfa_pending=NULL WHERE id=$1::uuid", "DELETE FROM platform_tokens WHERE user_id=$1::uuid"} {
			if _, e = tx.ExecContext(ctx, q, a.ID); e != nil {
				fail(w, 503, "MFA persistence failed")
				return
			}
		}
		if _, e = tx.ExecContext(ctx, "DELETE FROM platform_sessions WHERE user_id=$1::uuid AND token_hash<>$2", a.ID, a.SessionHash); e != nil {
			fail(w, 503, "session revocation failed")
			return
		}
		if _, e = tx.ExecContext(ctx, "UPDATE platform_sessions SET mfa_verified=true WHERE token_hash=$1", a.SessionHash); e != nil {
			fail(w, 503, "session update failed")
			return
		}
		if tx.Commit() != nil {
			fail(w, 503, "MFA persistence failed")
			return
		}
		respond(w, 200, map[string]any{"enabled": true, "recovery_codes": codes})
		return
	}
	if in.Action == "disable" {
		secret, e := openCredential("platform-mfa:"+a.ID, active)
		if e != nil || !consumePlatformTOTP(ctx, tx, a.ID, secret, in.Code, time.Now()) || bcrypt.CompareHashAndPassword(hash, []byte(in.Password)) != nil {
			fail(w, 401, "password and current MFA code required")
			return
		}
		if _, e = tx.ExecContext(ctx, "UPDATE platform_users SET mfa_secret=NULL,mfa_pending=NULL,mfa_last_counter=-1 WHERE id=$1::uuid", a.ID); e != nil {
			fail(w, 503, "MFA persistence failed")
			return
		}
		for _, q := range []string{"DELETE FROM platform_recovery_codes WHERE user_id=$1::uuid", "DELETE FROM platform_tokens WHERE user_id=$1::uuid", "DELETE FROM platform_sessions WHERE user_id=$1::uuid AND token_hash<>$2"} {
			if strings.Contains(q, "$2") {
				_, e = tx.ExecContext(ctx, q, a.ID, a.SessionHash)
			} else {
				_, e = tx.ExecContext(ctx, q, a.ID)
			}
			if e != nil {
				fail(w, 503, "MFA revocation failed")
				return
			}
		}
		if tx.Commit() != nil {
			fail(w, 503, "MFA persistence failed")
			return
		}
		respond(w, 200, map[string]bool{"enabled": false})
		return
	}
	fail(w, 400, "action must be setup, confirm or disable")
}
