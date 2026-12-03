package main

import (
	"context"
	"crypto/sha256"
	"net/http"
	"strings"
	"time"
)

func (s *server) platformTokens(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	if a.Personal {
		fail(w, 403, "interactive login required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if r.Method == "GET" {
		rows, e := s.db.QueryContext(ctx, "SELECT id::text,organization_id::text,name,scope,expires_at,created_at FROM platform_tokens WHERE user_id=$1::uuid ORDER BY created_at DESC LIMIT 200", a.ID)
		if e != nil {
			fail(w, 503, "tokens unavailable")
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, org, name, scope string
			var expiry, created time.Time
			if rows.Scan(&id, &org, &name, &scope, &expiry, &created) != nil {
				fail(w, 503, "token scan failed")
				return
			}
			items = append(items, map[string]any{"id": id, "organization_id": org, "name": name, "scope": scope, "expires_at": expiry, "created_at": created})
		}
		if rows.Err() != nil {
			fail(w, 503, "tokens unavailable")
			return
		}
		respond(w, 200, items)
		return
	}
	if r.Method == "DELETE" {
		id := r.PathValue("token_id")
		if !uuidPattern.MatchString(id) {
			fail(w, 400, "invalid token UUID")
			return
		}
		result, e := s.db.ExecContext(ctx, "DELETE FROM platform_tokens WHERE id=$1::uuid AND user_id=$2::uuid", id, a.ID)
		if e != nil {
			fail(w, 503, "revocation unavailable")
			return
		}
		n, _ := result.RowsAffected()
		if n == 0 {
			fail(w, 404, "token not found")
			return
		}
		respond(w, 200, map[string]string{"status": "revoked"})
		return
	}
	var in struct {
		OrganizationID string `json:"organization_id"`
		Name           string `json:"name"`
		Scope          string `json:"scope"`
		Days           int    `json:"days"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Scope != "read" && in.Scope != "write" || in.Days < 1 || in.Days > 90 || len(in.Name) < 1 || len(in.Name) > 80 {
		fail(w, 400, "name, read/write scope and 1-90 days required")
		return
	}
	if !s.requireOrganization(w, r, in.OrganizationID, 1, true) {
		return
	}
	raw, e := randomAuthToken()
	if e != nil {
		fail(w, 503, "token unavailable")
		return
	}
	raw = "np_" + raw
	h := sha256.Sum256([]byte(raw))
	expires := time.Now().Add(time.Duration(in.Days) * 24 * time.Hour)
	var id string
	e = s.db.QueryRowContext(ctx, "INSERT INTO platform_tokens(token_hash,user_id,organization_id,name,scope,expires_at) VALUES($1,$2::uuid,$3::uuid,$4,$5,$6) RETURNING id::text", h[:], a.ID, in.OrganizationID, in.Name, in.Scope, expires).Scan(&id)
	if e != nil {
		fail(w, 503, "token persistence failed")
		return
	}
	respond(w, 201, map[string]any{"id": id, "token": raw, "expires_at": expires, "note": "Store securely; this token is shown once"})
}
