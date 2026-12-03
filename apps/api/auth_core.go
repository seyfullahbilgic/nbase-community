package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type authClaims struct {
	Subject string `json:"sub"`
	Project string `json:"aud"`
	Issuer  string `json:"iss"`
	ID      string `json:"jti"`
	Expires int64  `json:"exp"`
	Issued  int64  `json:"iat"`
}

func coreKey() ([]byte, error) {
	k, e := hex.DecodeString(os.Getenv("NBASE_CORE_KEY"))
	if e != nil || len(k) != 32 {
		return nil, errors.New("NBASE_CORE_KEY must be 64 hex characters")
	}
	return k, nil
}
func signingKey(project string) ([]byte, error) {
	k, e := coreKey()
	if e != nil {
		return nil, e
	}
	m := hmac.New(sha256.New, k)
	m.Write([]byte("nbase-jwt:" + strings.ToLower(project)))
	return m.Sum(nil), nil
}
func signAuthToken(project, user string) (string, error) {
	k, e := signingKey(project)
	if e != nil {
		return "", e
	}
	id, e := randomAuthToken()
	if e != nil {
		return "", e
	}
	now := time.Now().Unix()
	c := authClaims{user, strings.ToLower(project), "nbase", id, now + 3600, now}
	b, e := json.Marshal(c)
	if e != nil {
		return "", e
	}
	p := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9." + base64.RawURLEncoding.EncodeToString(b)
	m := hmac.New(sha256.New, k)
	m.Write([]byte(p))
	return p + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil)), nil
}
func verifyAuthToken(token, project string) (authClaims, error) {
	var c authClaims
	invalid := errors.New("invalid token")
	if len(token) > 2048 {
		return c, invalid
	}
	p := strings.Split(token, ".")
	if len(p) != 3 || p[0] != "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9" {
		return c, invalid
	}
	k, e := signingKey(project)
	if e != nil {
		return c, e
	}
	sig, e := base64.RawURLEncoding.DecodeString(p[2])
	if e != nil {
		return c, invalid
	}
	m := hmac.New(sha256.New, k)
	m.Write([]byte(p[0] + "." + p[1]))
	if !hmac.Equal(sig, m.Sum(nil)) {
		return c, invalid
	}
	b, e := base64.RawURLEncoding.DecodeString(p[1])
	if e != nil || json.Unmarshal(b, &c) != nil {
		return c, invalid
	}
	now := time.Now().Unix()
	if c.Project != strings.ToLower(project) || c.Issuer != "nbase" || !uuidPattern.MatchString(c.Subject) || len(c.ID) != 64 || c.Expires <= now || c.Issued > now+30 || c.Expires-c.Issued != 3600 {
		return c, invalid
	}
	return c, nil
}
func sealCredential(project, value string) ([]byte, error) {
	k, e := coreKey()
	if e != nil {
		return nil, e
	}
	b, e := aes.NewCipher(k)
	if e != nil {
		return nil, e
	}
	g, e := cipher.NewGCM(b)
	if e != nil {
		return nil, e
	}
	n := make([]byte, g.NonceSize())
	if _, e = rand.Read(n); e != nil {
		return nil, e
	}
	return g.Seal(n, n, []byte(value), []byte(strings.ToLower(project))), nil
}
func openCredential(project string, b []byte) (string, error) {
	k, e := coreKey()
	if e != nil {
		return "", e
	}
	c, e := aes.NewCipher(k)
	if e != nil {
		return "", e
	}
	g, e := cipher.NewGCM(c)
	if e != nil {
		return "", e
	}
	if len(b) < g.NonceSize() {
		return "", errors.New("invalid credential")
	}
	v, e := g.Open(nil, b[:g.NonceSize()], b[g.NonceSize():], []byte(strings.ToLower(project)))
	return string(v), e
}
func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return ""
	}
	return strings.TrimPrefix(h, "Bearer ")
}
func (s *server) authenticate(ctx context.Context, project, token string) (authClaims, error) {
	c, e := verifyAuthToken(token, project)
	if e != nil {
		return c, e
	}
	h := sha256.Sum256([]byte(token))
	var ok bool
	e = s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM app_auth_sessions ss JOIN app_auth_users u ON u.id=ss.user_id JOIN projects p ON p.id=u.project_id WHERE ss.token_hash=$1 AND ss.expires_at>now() AND u.id=$2::uuid AND u.project_id=$3::uuid AND p.status='ready')`, h[:], c.Subject, project).Scan(&ok)
	if e == nil && !ok {
		e = errors.New("session revoked")
	}
	return c, e
}
func issueAuthPair(ctx context.Context, tx *sql.Tx, project, user string) (map[string]any, error) {
	access, e := signAuthToken(project, user)
	if e != nil {
		return nil, e
	}
	refresh, e := randomAuthToken()
	if e != nil {
		return nil, e
	}
	a := sha256.Sum256([]byte(access))
	b := sha256.Sum256([]byte(refresh))
	expires := time.Now().Add(time.Hour)
	if _, e = tx.ExecContext(ctx, `INSERT INTO app_auth_sessions(token_hash,user_id,expires_at) VALUES($1,$2::uuid,$3)`, a[:], user, expires); e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO app_auth_refresh_tokens(token_hash,user_id,expires_at,session_hash) VALUES($1,$2::uuid,now()+interval '30 days',$3)`, b[:], user, a[:]); e != nil {
		return nil, e
	}
	return map[string]any{"access_token": access, "refresh_token": refresh, "token_type": "Bearer", "expires_in": 3600, "expires_at": expires.UTC().Format(time.RFC3339), "user_id": user}, nil
}

// Bounded per-process login limiter; ignore spoofable forwarding headers.
var authLimits = struct {
	sync.Mutex
	nextSweep time.Time
	entries   map[string]struct {
		count int
		until time.Time
	}
}{entries: make(map[string]struct {
	count int
	until time.Time
})}

func authRateLimit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		key := host
		authLimits.Lock()
		now := time.Now()
		if !now.Before(authLimits.nextSweep) {
			for k, v := range authLimits.entries {
				if !now.Before(v.until) {
					delete(authLimits.entries, k)
				}
			}
			authLimits.nextSweep = now.Add(time.Minute)
		}
		v := authLimits.entries[key]
		if !now.Before(v.until) {
			v.count = 0
			v.until = now.Add(time.Minute)
		}
		v.count++
		blocked := v.count > 30
		if _, known := authLimits.entries[key]; !known && len(authLimits.entries) >= 10000 {
			blocked = true
		} else {
			authLimits.entries[key] = v
		}
		authLimits.Unlock()
		if blocked {
			w.Header().Set("Retry-After", "60")
			fail(w, 429, "authentication rate limit exceeded")
			return
		}
		next(w, r)
	}
}
