package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var stripeObject = regexp.MustCompile(`^(?:cus|sub|evt|cs)_[A-Za-z0-9_]{1,200}$`)

func stripePrice(plan string) string {
	if plan == "pro" {
		return os.Getenv("NBASE_STRIPE_PRICE_PRO")
	}
	if plan == "business" {
		return os.Getenv("NBASE_STRIPE_PRICE_BUSINESS")
	}
	return ""
}
func (s *server) stripePost(ctx context.Context, path, idempotency string, values url.Values) (map[string]any, error) {
	key := os.Getenv("NBASE_STRIPE_SECRET_KEY")
	if key == "" {
		return nil, fmt.Errorf("billing provider is not configured")
	}
	req, e := http.NewRequestWithContext(ctx, "POST", "https://api.stripe.com/v1/"+path, strings.NewReader(values.Encode()))
	if e != nil {
		return nil, e
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if idempotency != "" {
		req.Header.Set("Idempotency-Key", idempotency)
	}
	transport := s.stripeTransport
	resp, e := (&http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if e != nil {
		return nil, fmt.Errorf("billing provider unavailable")
	}
	defer resp.Body.Close()
	var out map[string]any
	e = json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&out)
	if e != nil || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("billing provider rejected request")
	}
	return out, nil
}
func billingRedirect(raw, host string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Hostname() == host && u.User == nil
}
func (s *server) organizationBilling(w http.ResponseWriter, r *http.Request) {
	org := r.PathValue("organization_id")
	if !s.requireOrganization(w, r, org, 3, true) {
		return
	}
	origin := strings.TrimRight(os.Getenv("NBASE_PUBLIC_ORIGIN"), "/")
	u, e := url.Parse(origin)
	if e != nil || u.Host == "" || u.Scheme != "https" {
		fail(w, 503, "public HTTPS origin required for billing")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	action := r.PathValue("action")
	if action != "checkout" && action != "portal" {
		fail(w, 404, "unknown billing action")
		return
	}
	var in struct {
		Plan string `json:"plan"`
	}
	if !decode(w, r, &in) {
		return
	}
	if action == "checkout" && (in.Plan != "pro" && in.Plan != "business" || stripePrice(in.Plan) == "") {
		fail(w, 503, "selected billing plan is not configured")
		return
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "billing unavailable")
		return
	}
	defer tx.Rollback()
	var name string
	var customer, subscription sql.NullString
	if tx.QueryRowContext(ctx, "SELECT name,stripe_customer_id,stripe_subscription_id FROM organizations WHERE id=$1::uuid FOR UPDATE", org).Scan(&name, &customer, &subscription) != nil {
		fail(w, 404, "organization not found")
		return
	}
	if action == "checkout" && subscription.Valid && subscription.String != "" {
		fail(w, 409, "manage the existing subscription through the billing portal")
		return
	}
	if !customer.Valid || customer.String == "" {
		if action == "portal" {
			fail(w, 409, "no billing account yet")
			return
		}
		values := url.Values{"name": {name}, "metadata[organization_id]": {org}}
		if actor(r).Email != "" {
			values.Set("email", actor(r).Email)
		}
		out, e := s.stripePost(ctx, "customers", "nbase-customer-"+org, values)
		if e != nil {
			fail(w, 503, e.Error())
			return
		}
		id, _ := out["id"].(string)
		if !strings.HasPrefix(id, "cus_") || !stripeObject.MatchString(id) {
			fail(w, 502, "invalid billing customer response")
			return
		}
		customer = sql.NullString{String: id, Valid: true}
		if _, e = tx.ExecContext(ctx, "UPDATE organizations SET stripe_customer_id=$2 WHERE id=$1::uuid", org, id); e != nil {
			fail(w, 503, "billing customer persistence failed")
			return
		}
	}
	if tx.Commit() != nil {
		fail(w, 503, "billing persistence failed")
		return
	}
	endpoint := "billing_portal/sessions"
	values := url.Values{"customer": {customer.String}, "return_url": {consoleURL() + "/"}}
	expectedHost := "billing.stripe.com"
	idempotency := ""
	if action == "checkout" {
		endpoint = "checkout/sessions"
		expectedHost = "checkout.stripe.com"
		values = url.Values{"mode": {"subscription"}, "customer": {customer.String}, "client_reference_id": {org}, "line_items[0][price]": {stripePrice(in.Plan)}, "line_items[0][quantity]": {"1"}, "success_url": {consoleURL() + "/?billing=success"}, "cancel_url": {consoleURL() + "/?billing=cancelled"}, "subscription_data[metadata][organization_id]": {org}, "metadata[organization_id]": {org}}
		idempotency = "nbase-checkout-" + org + "-" + in.Plan + "-" + strconv.FormatInt(time.Now().Unix()/300, 10)
	}
	out, e := s.stripePost(ctx, endpoint, idempotency, values)
	if e != nil {
		fail(w, 503, e.Error())
		return
	}
	link, _ := out["url"].(string)
	if !billingRedirect(link, expectedHost) {
		fail(w, 502, "invalid billing redirect")
		return
	}
	respond(w, 200, map[string]string{"url": link})
}
func verifyStripeSignature(body []byte, header, secret string, now time.Time) bool {
	if secret == "" || len(header) > 4096 {
		return false
	}
	var stamp string
	signatures := []string{}
	for _, part := range strings.Split(header, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		if key == "t" {
			if stamp != "" {
				return false
			}
			stamp = value
		}
		if key == "v1" {
			signatures = append(signatures, value)
		}
	}
	seconds, e := strconv.ParseInt(stamp, 10, 64)
	if e != nil || seconds < now.Unix()-300 || seconds > now.Unix()+300 {
		return false
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(stamp + "."))
	m.Write(body)
	expected := m.Sum(nil)
	for _, candidate := range signatures {
		raw, e := hex.DecodeString(candidate)
		if e == nil && hmac.Equal(raw, expected) {
			return true
		}
	}
	return false
}
func (s *server) billingWebhook(w http.ResponseWriter, r *http.Request) {
	secret := os.Getenv("NBASE_STRIPE_WEBHOOK_SECRET")
	if secret == "" {
		fail(w, 503, "billing webhook not configured")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	body, e := io.ReadAll(r.Body)
	if e != nil {
		fail(w, 413, "webhook too large")
		return
	}
	if !verifyStripeSignature(body, r.Header.Get("Stripe-Signature"), secret, time.Now()) {
		fail(w, 401, "invalid webhook signature")
		return
	}
	var event struct {
		ID      string `json:"id"`
		Type    string `json:"type"`
		Created int64  `json:"created"`
		Data    struct {
			Object struct {
				ID       string `json:"id"`
				Customer string `json:"customer"`
				Status   string `json:"status"`
				Items    struct {
					Data []struct {
						Price struct {
							ID string `json:"id"`
						} `json:"price"`
					} `json:"data"`
				} `json:"items"`
			} `json:"object"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &event) != nil || event.Created <= 0 || event.Created > time.Now().Unix()+300 || !stripeObject.MatchString(event.ID) || !strings.HasPrefix(event.ID, "evt_") {
		fail(w, 400, "invalid billing event")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "billing unavailable")
		return
	}
	defer tx.Rollback()
	result, e := tx.ExecContext(ctx, "INSERT INTO billing_events(id,kind) VALUES($1,$2) ON CONFLICT DO NOTHING", event.ID, event.Type)
	if e != nil {
		fail(w, 503, "billing event persistence failed")
		return
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		respond(w, 200, map[string]bool{"received": true, "duplicate": true})
		return
	}
	if event.Type != "customer.subscription.created" && event.Type != "customer.subscription.updated" && event.Type != "customer.subscription.deleted" {
		if tx.Commit() != nil {
			fail(w, 503, "event persistence failed")
			return
		}
		respond(w, 200, map[string]bool{"received": true})
		return
	}
	object := event.Data.Object
	if !strings.HasPrefix(object.ID, "sub_") || !stripeObject.MatchString(object.ID) || !strings.HasPrefix(object.Customer, "cus_") || !stripeObject.MatchString(object.Customer) {
		fail(w, 400, "invalid subscription")
		return
	}
	plan := ""
	for _, item := range object.Items.Data {
		for _, candidate := range []string{"pro", "business"} {
			if expected := stripePrice(candidate); expected != "" && item.Price.ID == expected {
				if plan != "" && plan != candidate {
					fail(w, 400, "ambiguous subscription price")
					return
				}
				plan = candidate
			}
		}
	}
	if plan == "" && event.Type != "customer.subscription.deleted" {
		if tx.Commit() != nil {
			fail(w, 503, "event persistence failed")
			return
		}
		respond(w, 200, map[string]bool{"received": true, "ignored": true})
		return
	}
	var org string
	var current sql.NullString
	var last int64
	if tx.QueryRowContext(ctx, "SELECT id::text,stripe_subscription_id,stripe_event_created FROM organizations WHERE stripe_customer_id=$1 FOR UPDATE", object.Customer).Scan(&org, &current, &last) != nil {
		fail(w, 503, "billing customer mapping not available yet")
		return
	}
	var terminal bool
	var previous int64
	e = tx.QueryRowContext(ctx, "SELECT terminal,event_created FROM billing_subscriptions WHERE id=$1", object.ID).Scan(&terminal, &previous)
	if e != nil && e != sql.ErrNoRows {
		fail(w, 503, "subscription state unavailable")
		return
	}
	if terminal || event.Created < last || event.Created < previous || current.Valid && current.String != "" && current.String != object.ID {
		if tx.Commit() != nil {
			fail(w, 503, "event persistence failed")
			return
		}
		respond(w, 200, map[string]bool{"received": true, "ignored": true})
		return
	}
	deleted := event.Type == "customer.subscription.deleted"
	suspended := object.Status != "active" && object.Status != "trialing" && !deleted
	if deleted {
		plan = "free"
		suspended = false
	}
	var subscription any = object.ID
	if deleted {
		subscription = nil
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO billing_subscriptions(id,organization_id,terminal,event_created) VALUES($1,$2::uuid,$3,$4) ON CONFLICT(id) DO UPDATE SET terminal=excluded.terminal,event_created=excluded.event_created", object.ID, org, deleted, event.Created); e != nil {
		fail(w, 503, "subscription persistence failed")
		return
	}
	if _, e = tx.ExecContext(ctx, "UPDATE organizations SET plan_id=$2,suspended=$3,stripe_subscription_id=$4,stripe_event_created=$5 WHERE id=$1::uuid", org, plan, suspended, subscription, event.Created); e != nil {
		fail(w, 503, "billing entitlement update failed")
		return
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO platform_audit(organization_id,action,status,actor_kind) VALUES($1::uuid,$2,200,'billing_webhook')", org, event.Type); e != nil {
		fail(w, 503, "billing audit failed")
		return
	}
	if tx.Commit() != nil {
		fail(w, 503, "billing event persistence failed")
		return
	}
	respond(w, 200, map[string]bool{"received": true})
}
