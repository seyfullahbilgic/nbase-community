package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

var domainLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func validDomain(host string) bool {
	if len(host) > 253 || !strings.Contains(host, ".") || net.ParseIP(host) != nil || strings.HasSuffix(host, ".") {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !domainLabel.MatchString(label) {
			return false
		}
	}
	return true
}
func rootDomain() string {
	u, e := url.Parse(os.Getenv("NBASE_PUBLIC_ORIGIN"))
	if e != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}
func generatedProjectDomains(id string) map[string]string {
	suffix := strings.ToLower(os.Getenv("NBASE_PROJECT_DOMAIN_SUFFIX"))
	if !validDomain(suffix) {
		return nil
	}
	ref := strings.ReplaceAll(strings.ToLower(id), "-", "")
	return map[string]string{"api": "p-" + ref + "." + suffix, "studio": "studio-" + ref + "." + suffix}
}
func (s *server) projectDomains(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if r.Method == "GET" {
		rows, e := s.db.QueryContext(ctx, "SELECT hostname,kind,verified,created_at FROM platform_domains WHERE project_id=$1::uuid ORDER BY hostname", id)
		if e != nil {
			fail(w, 503, "domains unavailable")
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var host, kind string
			var verified bool
			var created time.Time
			if rows.Scan(&host, &kind, &verified, &created) != nil {
				fail(w, 503, "domain scan failed")
				return
			}
			items = append(items, map[string]any{"hostname": host, "kind": kind, "verified": verified, "created_at": created})
		}
		if rows.Err() != nil {
			fail(w, 503, "domains unavailable")
			return
		}
		respond(w, 200, items)
		return
	}
	host := strings.ToLower(r.PathValue("hostname"))
	if r.Method == "DELETE" {
		if !validDomain(host) {
			fail(w, 400, "invalid hostname")
			return
		}

		tx, e := s.db.BeginTx(ctx, nil)
		if e != nil {
			fail(w, 503, "domain removal unavailable")
			return
		}
		defer tx.Rollback()
		var verified bool
		if tx.QueryRowContext(ctx, "DELETE FROM platform_domains WHERE project_id=$1::uuid AND hostname=$2 RETURNING verified", id, host).Scan(&verified) != nil {
			fail(w, 404, "domain not found")
			return
		}
		if verified {
			rows, e := tx.QueryContext(ctx, "SELECT hostname,kind FROM platform_domains WHERE project_id=$1::uuid AND verified ORDER BY hostname", id)
			if e != nil {
				fail(w, 503, "domain routing unavailable")
				return
			}
			domains := []map[string]string{}
			for rows.Next() {
				var name, kind string
				if rows.Scan(&name, &kind) != nil {
					rows.Close()
					fail(w, 503, "domain routing unavailable")
					return
				}
				domains = append(domains, map[string]string{"hostname": name, "kind": kind})
			}
			e = rows.Err()
			rows.Close()
			if e != nil {
				fail(w, 503, "domain routing unavailable")
				return
			}
			raw, _ := json.Marshal(map[string]any{"domains": domains})
			resp, e := s.cloudRequest(ctx, id, "POST", "domains", bytes.NewReader(raw))
			if e != nil {
				fail(w, 503, "edge must confirm domain removal before it can be released")
				return
			}
			io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			if resp.StatusCode >= 400 {
				fail(w, 503, "edge could not remove the active domain")
				return
			}
		}
		if tx.Commit() != nil {
			fail(w, 503, "domain removal persistence failed")
			return
		}

		respond(w, 200, map[string]string{"status": "removed"})
		return
	}
	var in struct {
		Hostname  string `json:"hostname"`
		Kind      string `json:"kind"`
		Challenge string `json:"challenge"`
	}
	if !decode(w, r, &in) {
		return
	}
	if host == "" {
		host = strings.ToLower(strings.TrimSpace(in.Hostname))
	}
	if !validDomain(host) || host == rootDomain() {
		fail(w, 400, "invalid or reserved hostname")
		return
	}
	if strings.HasSuffix(r.URL.Path, "/verify") {
		var expected []byte
		if s.db.QueryRowContext(ctx, "SELECT challenge_hash FROM platform_domains WHERE hostname=$1 AND project_id=$2::uuid AND NOT verified AND created_at>now()-interval '24 hours'", host, id).Scan(&expected) != nil {
			fail(w, 404, "pending domain challenge not found")
			return
		}
		if len(in.Challenge) != 64 {
			fail(w, 400, "original DNS challenge required")
			return
		}
		h := sha256.Sum256([]byte(in.Challenge))
		if subtle.ConstantTimeCompare(h[:], expected) != 1 {
			fail(w, 401, "invalid challenge")
			return
		}
		lookup := s.lookupTXT
		if lookup == nil {
			lookup = net.DefaultResolver.LookupTXT
		}
		values, e := lookup(ctx, "_nbase-challenge."+host)
		found := false
		for _, value := range values {
			if value == "nbase="+in.Challenge {
				found = true
			}
		}
		if e != nil || !found {
			fail(w, 409, "DNS TXT challenge not visible yet")
			return
		}
		if _, e = s.db.ExecContext(ctx, "UPDATE platform_domains SET verified=true,challenge_hash=NULL WHERE hostname=$1 AND project_id=$2::uuid", host, id); e != nil {
			fail(w, 503, "verification persistence failed")
			return
		}
		if e = s.syncProjectDomains(ctx, id); e != nil {
			respond(w, 202, map[string]string{"status": "verified_edge_sync_pending"})
			return
		}
		respond(w, 200, map[string]string{"status": "verified_edge_synced"})
		return
	}
	if in.Kind != "api" && in.Kind != "studio" {
		fail(w, 400, "kind must be api or studio")
		return
	}
	token, e := randomAuthToken()
	if e != nil {
		fail(w, 503, "challenge unavailable")
		return
	}
	h := sha256.Sum256([]byte(token))
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "domain persistence unavailable")
		return
	}
	defer tx.Rollback()
	var locked string
	if tx.QueryRowContext(ctx, "SELECT id::text FROM projects WHERE id=$1::uuid AND backend='supabase' FOR UPDATE", id).Scan(&locked) != nil {
		fail(w, 409, "Supabase project required")
		return
	}
	var count int
	if tx.QueryRowContext(ctx, "SELECT count(*) FROM platform_domains WHERE project_id=$1::uuid", id).Scan(&count) != nil || count >= 10 {
		fail(w, 409, "domain limit reached")
		return
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO platform_domains(hostname,project_id,kind,challenge_hash) VALUES($1,$2::uuid,$3,$4)", host, id, in.Kind, h[:]); e != nil {
		fail(w, 409, "hostname already reserved")
		return
	}
	if tx.Commit() != nil {
		fail(w, 503, "domain persistence failed")
		return
	}
	respond(w, 201, map[string]string{"hostname": host, "status": "pending_dns", "record_name": "_nbase-challenge." + host, "record_value": "nbase=" + token, "challenge": token})
}
func (s *server) syncProjectDomains(ctx context.Context, id string) error {
	rows, e := s.db.QueryContext(ctx, "SELECT hostname,kind FROM platform_domains WHERE project_id=$1::uuid AND verified ORDER BY hostname", id)
	if e != nil {
		return e
	}
	domains := []map[string]string{}
	for rows.Next() {
		var host, kind string
		if e = rows.Scan(&host, &kind); e != nil {
			rows.Close()
			return e
		}
		domains = append(domains, map[string]string{"hostname": host, "kind": kind})
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	var suspended bool
	if e := s.db.QueryRowContext(ctx, "SELECT o.suspended FROM projects p JOIN organizations o ON o.id=p.organization_id WHERE p.id=$1::uuid", id).Scan(&suspended); e != nil {
		return e
	}
	body, _ := json.Marshal(map[string]any{"domains": domains, "suspended": suspended})
	resp, e := s.cloudRequest(ctx, id, "POST", "domains", bytes.NewReader(body))
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("edge synchronization unavailable")
	}
	return nil
}
