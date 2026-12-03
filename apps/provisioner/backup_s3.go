package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"time"
)

type backupS3 struct {
	Endpoint                              *url.URL
	Bucket, Region, Access, Secret, Token string
	Client                                *http.Client
}

func backupRemote() (*backupS3, error) {
	raw := os.Getenv("NBASE_BACKUP_S3_ENDPOINT")
	if raw == "" {
		return nil, nil
	}
	u, e := url.Parse(raw)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid backup S3 endpoint")
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "http" || os.Getenv("NBASE_BACKUP_S3_INSECURE") != "enabled" || !(u.Hostname() == "localhost" || ip != nil && (ip.IsLoopback() || ip.IsPrivate())) {
			return nil, errors.New("backup S3 requires HTTPS")
		}
	}
	bucket := os.Getenv("NBASE_BACKUP_S3_BUCKET")
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`).MatchString(bucket) {
		return nil, errors.New("invalid backup S3 bucket")
	}
	region := os.Getenv("NBASE_BACKUP_S3_REGION")
	if region == "" {
		region = "us-east-1"
	}
	access, secret := os.Getenv("NBASE_BACKUP_S3_ACCESS_KEY"), os.Getenv("NBASE_BACKUP_S3_SECRET_KEY")
	if access == "" || secret == "" {
		return nil, errors.New("backup S3 credentials missing")
	}
	return &backupS3{u, bucket, region, access, secret, os.Getenv("NBASE_BACKUP_S3_SESSION_TOKEN"), &http.Client{Timeout: 0, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func awsMAC(key []byte, text string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(text))
	return m.Sum(nil)
}
func signBackupS3(req *http.Request, remote *backupS3, payloadHash string, now time.Time) {
	stamp := now.UTC().Format("20060102T150405Z")
	day := now.UTC().Format("20060102")
	req.Header.Set("X-Amz-Date", stamp)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	headers := "host:" + req.URL.Host + "\n" + "x-amz-content-sha256:" + payloadHash + "\n" + "x-amz-date:" + stamp + "\n"
	signed := "host;x-amz-content-sha256;x-amz-date"
	if remote.Token != "" {
		req.Header.Set("X-Amz-Security-Token", remote.Token)
		headers += "x-amz-security-token:" + remote.Token + "\n"
		signed += ";x-amz-security-token"
	}
	canonical := req.Method + "\n" + req.URL.EscapedPath() + "\n" + req.URL.Query().Encode() + "\n" + headers + "\n" + signed + "\n" + payloadHash
	hash := sha256.Sum256([]byte(canonical))
	scope := day + "/" + remote.Region + "/s3/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hex.EncodeToString(hash[:])
	key := awsMAC(awsMAC(awsMAC(awsMAC([]byte("AWS4"+remote.Secret), day), remote.Region), "s3"), "aws4_request")
	signature := hex.EncodeToString(awsMAC(key, toSign))
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+remote.Access+"/"+scope+", SignedHeaders="+signed+", Signature="+signature)
}
func (s *backupS3) request(ctx context.Context, method, project, id, name string, body io.Reader, size int64, digest string) (*http.Response, error) {
	if !projectID.MatchString(project) || !projectID.MatchString(id) || !validBackupObject(name) {
		return nil, errors.New("invalid backup object path")
	}
	u := *s.Endpoint
	u.Path = path.Join(u.Path, s.Bucket, project, id, name)
	req, e := http.NewRequestWithContext(ctx, method, u.String(), body)
	if e != nil {
		return nil, e
	}
	req.ContentLength = size
	signBackupS3(req, s, digest, time.Now())
	resp, e := s.Client.Do(req)
	if e != nil {
		return nil, errors.New("backup object storage unavailable")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, fmt.Errorf("backup object storage returned %d", resp.StatusCode)
	}
	return resp, nil
}
func (p *provisioner) mirrorBackup(ctx context.Context, dir string, m backupManifest) error {
	remote, e := backupRemote()
	if e != nil {
		return e
	}
	if remote == nil {
		return nil
	}
	names := []string{}
	for _, part := range backupComponents {
		names = append(names, part+".enc")
	}
	names = append(names, "manifest.json")
	for _, name := range names {
		filename := filepath.Join(dir, "backups", m.ID, name)
		file, e := os.Open(filename)
		if e != nil {
			return e
		}
		h := sha256.New()
		size, e := io.Copy(h, file)
		if e != nil {
			file.Close()
			return e
		}
		file.Seek(0, io.SeekStart)
		resp, e := remote.request(ctx, "PUT", m.ProjectID, m.ID, name, file, size, hex.EncodeToString(h.Sum(nil)))
		file.Close()
		if e != nil {
			return errors.New("encrypted backup exists locally but remote replication failed")
		}
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
	}
	return atomicJSON(filepath.Join(dir, "backups", m.ID, "remote.json"), map[string]any{"replicated": true, "at": time.Now().UTC()})
}
func (p *provisioner) fetchRemoteBackup(ctx context.Context, dir, project, id string) error {
	remote, e := backupRemote()
	if e != nil {
		return e
	}
	if remote == nil {
		return errors.New("backup S3 is not configured")
	}
	empty := sha256.Sum256(nil)
	resp, e := remote.request(ctx, "GET", project, id, "manifest.json", nil, 0, hex.EncodeToString(empty[:]))
	if e != nil {
		return e
	}
	raw, e := io.ReadAll(io.LimitReader(resp.Body, 65537))
	resp.Body.Close()
	if e != nil || len(raw) > 65536 {
		return errors.New("invalid remote backup manifest")
	}
	var m backupManifest
	if json.Unmarshal(raw, &m) != nil || m.ID != id || m.ProjectID != project {
		return errors.New("remote backup binding mismatch")
	}
	key, e := backupReadKey(m.KeyID)
	if e != nil || !hmac.Equal([]byte(m.Signature), []byte(signBackupManifest(m, key))) {
		return errors.New("remote manifest authentication failed")
	}
	root := filepath.Join(dir, "backups")
	if e = noSymlinks(root); e != nil {
		return e
	}
	if e = os.MkdirAll(root, 0700); e != nil {
		return e
	}
	pending, e := os.MkdirTemp(root, ".remote-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(pending)
	if e = atomicJSON(filepath.Join(pending, "manifest.json"), m); e != nil {
		return e
	}
	for _, component := range backupComponents {
		part, ok := m.Parts[component]
		if !ok || part.File != component+".enc" || part.Bytes < 1 || part.Bytes > 100*1024*1024*1024 {
			return errors.New("invalid remote component")
		}
		resp, e := remote.request(ctx, "GET", project, id, part.File, nil, 0, hex.EncodeToString(empty[:]))
		if e != nil {
			return e
		}
		file, e := os.OpenFile(filepath.Join(pending, part.File), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			resp.Body.Close()
			return e
		}
		n, e := io.Copy(file, io.LimitReader(resp.Body, part.Bytes+1))
		file.Close()
		resp.Body.Close()
		if e != nil || n != part.Bytes {
			return errors.New("remote backup transfer size mismatch")
		}
	}
	final := filepath.Join(root, id)
	if _, e = os.Stat(final); e == nil {
		return errors.New("backup already exists locally")
	}
	if e = os.Rename(pending, final); e != nil {
		return e
	}
	loaded, key, e := readBackupManifest(dir, project, id)
	if e != nil {
		os.RemoveAll(final)
		return e
	}
	if e = validateBackup(dir, loaded, key); e != nil {
		os.RemoveAll(final)
		return e
	}
	return nil
}

func validBackupObject(name string) bool {
	if name == "manifest.json" {
		return true
	}
	for _, component := range backupComponents {
		if name == component+".enc" {
			return true
		}
	}
	return false
}
