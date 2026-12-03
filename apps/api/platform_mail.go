package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type platformMail struct {
	To      string `json:"to"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

func mailConfigured() bool {
	return os.Getenv("NBASE_SMTP_HOST") != "" && os.Getenv("NBASE_SMTP_FROM") != "" && os.Getenv("NBASE_PUBLIC_ORIGIN") != ""
}
func queueMailTx(ctx context.Context, tx *sql.Tx, to, subject, body string) error {
	payload, e := json.Marshal(platformMail{to, subject, body})
	if e != nil {
		return e
	}
	encrypted, e := sealCredential("platform-mail", string(payload))
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, "INSERT INTO platform_mail_outbox(payload) VALUES($1)", encrypted)
	return e
}
func issueVerificationEmail(ctx context.Context, tx *sql.Tx, id, email string) error {
	const kind = "verify"
	raw, e := randomAuthToken()
	if e != nil {
		return e
	}
	h := sha256.Sum256([]byte(raw))
	if _, e = tx.ExecContext(ctx, "DELETE FROM platform_email_tokens WHERE user_id=$1::uuid AND kind=$2", id, kind); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO platform_email_tokens(token_hash,user_id,kind,expires_at) VALUES($1,$2::uuid,$3,now()+interval '20 minutes')", h[:], id, kind); e != nil {
		return e
	}
	origin := strings.TrimRight(os.Getenv("NBASE_PUBLIC_ORIGIN"), "/")
	u, e := url.Parse(origin)
	if e != nil || u.Host == "" || u.Scheme != "https" && os.Getenv("NBASE_INSECURE_HTTP") != "enabled" {
		return fmt.Errorf("public HTTPS origin required")
	}
	subject := "Verify your nBase email"
	return queueMailTx(ctx, tx, email, subject, "Use this one-time link within 20 minutes:\r\n"+origin+consolePath()+"/#"+kind+"="+raw+"\r\nIf you did not request this, ignore this email.")
}
func sendPlatformMail(mail platformMail) error {
	host := os.Getenv("NBASE_SMTP_HOST")
	port := os.Getenv("NBASE_SMTP_PORT")
	if port == "" {
		port = "587"
	}
	number, e := strconv.Atoi(port)
	if e != nil || number < 1 || number > 65535 {
		return fmt.Errorf("invalid SMTP port")
	}
	from, ok := platformEmail(os.Getenv("NBASE_SMTP_FROM"))
	if !ok {
		return fmt.Errorf("invalid sender")
	}
	to, ok := platformEmail(mail.To)
	if !ok {
		return fmt.Errorf("invalid recipient")
	}
	if strings.ContainsAny(mail.Subject, "\r\n") {
		return fmt.Errorf("invalid subject")
	}
	address := net.JoinHostPort(host, port)
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	var conn net.Conn
	if port == "465" {
		conn, e = tls.DialWithDialer(dialer, "tcp", address, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	} else {
		conn, e = dialer.Dial("tcp", address)
	}
	if e != nil {
		return fmt.Errorf("SMTP connection failed")
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	client, e := smtp.NewClient(conn, host)
	if e != nil {
		return fmt.Errorf("SMTP greeting failed")
	}
	defer client.Close()
	if port != "465" {
		if supported, _ := client.Extension("STARTTLS"); supported {
			if e = client.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); e != nil {
				return fmt.Errorf("SMTP TLS failed")
			}
		} else if os.Getenv("NBASE_SMTP_INSECURE") != "enabled" {
			return fmt.Errorf("SMTP server must support TLS")
		}
	}
	if user := os.Getenv("NBASE_SMTP_USERNAME"); user != "" {
		if e = client.Auth(smtp.PlainAuth("", user, os.Getenv("NBASE_SMTP_PASSWORD"), host)); e != nil {
			return fmt.Errorf("SMTP authentication failed")
		}
	}
	if e = client.Mail(from); e != nil {
		return fmt.Errorf("SMTP sender rejected")
	}
	if e = client.Rcpt(to); e != nil {
		return fmt.Errorf("SMTP recipient rejected")
	}
	writer, e := client.Data()
	if e != nil {
		return fmt.Errorf("SMTP DATA rejected")
	}
	message := "From: " + from + "\r\nTo: " + to + "\r\nSubject: " + mail.Subject + "\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n" + mail.Body + "\r\n"
	if _, e = writer.Write([]byte(message)); e != nil {
		return fmt.Errorf("SMTP write failed")
	}
	if e = writer.Close(); e != nil {
		return fmt.Errorf("SMTP delivery failed")
	}
	return client.Quit()
}
func (s *server) deliverMail() {
	if !mailConfigured() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return
	}
	defer tx.Rollback()
	var id int64
	var payload []byte
	var attempts int
	e = tx.QueryRowContext(ctx, "SELECT id,payload,attempts FROM platform_mail_outbox WHERE sent_at IS NULL AND attempts<8 AND next_attempt<=now() ORDER BY id FOR UPDATE SKIP LOCKED LIMIT 1").Scan(&id, &payload, &attempts)
	if e != nil {
		return
	}
	plain, e := openCredential("platform-mail", payload)
	var mail platformMail
	if e == nil {
		e = json.Unmarshal([]byte(plain), &mail)
	}
	if e == nil && (mail.Subject == "Your nBase invitation" || mail.Subject == "Reset your nBase password") {
		if _, e = tx.ExecContext(ctx, "DELETE FROM platform_mail_outbox WHERE id=$1", id); e == nil {
			tx.Commit()
		}
		return
	}
	if e == nil {
		e = sendPlatformMail(mail)
	}
	if e == nil {
		_, e = tx.ExecContext(ctx, "UPDATE platform_mail_outbox SET sent_at=now(),payload=''::bytea WHERE id=$1", id)
	} else {
		delay := time.Duration(1<<uint(attempts)) * time.Minute
		_, e = tx.ExecContext(ctx, "UPDATE platform_mail_outbox SET attempts=attempts+1,next_attempt=$2 WHERE id=$1", id, time.Now().Add(delay))
	}
	if e == nil {
		tx.Commit()
	}
}
func (s *server) mailLoop() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		s.deliverMail()
	}
}
func (s *server) platformEmailVerification(w http.ResponseWriter, r *http.Request) {
	if !safePlatformOrigin(r) {
		fail(w, 403, "invalid origin")
		return
	}
	var in struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.Token) != 64 {
		fail(w, 401, "invalid email token")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(w, 503, "email action unavailable")
		return
	}
	defer tx.Rollback()
	h := sha256.Sum256([]byte(in.Token))
	var id string
	e = tx.QueryRowContext(ctx, "DELETE FROM platform_email_tokens WHERE token_hash=$1 AND kind='verify' AND expires_at>now() RETURNING user_id::text", h[:]).Scan(&id)
	if e != nil {
		fail(w, 401, "invalid or expired email token")
		return
	}
	if _, e = tx.ExecContext(ctx, "UPDATE platform_users SET email_verified=true WHERE id=$1::uuid AND active", id); e != nil {
		fail(w, 503, "email action persistence failed")
		return
	}
	if tx.Commit() != nil {
		fail(w, 503, "email action persistence failed")
		return
	}
	respond(w, 200, map[string]string{"status": "completed_login_required"})
}
