package main

import (
	"archive/tar"
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (p *provisioner) importBackup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !projectID.MatchString(id) {
		fail(w, 400, "invalid project UUID")
		return
	}
	if r.Method != "POST" {
		fail(w, 405, "POST required")
		return
	}
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	default:
		fail(w, 429, "provisioner busy")
		return
	}
	lock, e := lockProject(p.root, id)
	if e != nil {
		fail(w, 409, "project busy")
		return
	}
	defer lock.Close()
	http.NewResponseController(w).SetReadDeadline(time.Time{})
	http.NewResponseController(w).SetWriteDeadline(time.Time{})
	dir := filepath.Join(p.root, id)
	root := filepath.Join(dir, "backups")
	if noSymlinks(root) != nil {
		fail(w, 409, "unsafe backup directory")
		return
	}
	if os.MkdirAll(root, 0700) != nil {
		fail(w, 503, "backup directory unavailable")
		return
	}
	pending, e := os.MkdirTemp(root, ".import-")
	if e != nil {
		fail(w, 503, "backup directory unavailable")
		return
	}
	defer os.RemoveAll(pending)
	r.Body = http.MaxBytesReader(w, r.Body, 501*1024*1024*1024)
	tarReader := tar.NewReader(r.Body)
	header, e := tarReader.Next()
	if e != nil || header.Name != "manifest.json" || header.Typeflag != tar.TypeReg || header.Size > 65536 || header.Size < 1 {
		fail(w, 400, "backup manifest must be the first regular file")
		return
	}
	raw, e := io.ReadAll(tarReader)
	if e != nil {
		fail(w, 400, "invalid backup manifest")
		return
	}
	var m backupManifest
	if json.Unmarshal(raw, &m) != nil || m.ProjectID != id || !projectID.MatchString(m.ID) || m.Format != "nbase-physical-v1" {
		fail(w, 400, "backup project binding mismatch")
		return
	}
	key, e := backupReadKey(m.KeyID)
	if e != nil || !hmac.Equal([]byte(m.Signature), []byte(signBackupManifest(m, key))) {
		fail(w, 401, "backup manifest authentication failed")
		return
	}
	if _, e = loadRelease(m.Upstream); e != nil {
		fail(w, 409, "backup release must be installed and trusted before import")
		return
	}
	if atomicJSON(filepath.Join(pending, "manifest.json"), m) != nil {
		fail(w, 503, "manifest persistence failed")
		return
	}
	seen := map[string]bool{}
	for {
		header, e = tarReader.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			fail(w, 400, "invalid backup archive")
			return
		}
		component := strings.TrimSuffix(header.Name, ".enc")
		part, ok := m.Parts[component]
		if !validBackupObject(header.Name) || header.Name == "manifest.json" || !ok || seen[component] || header.Name != component+".enc" || part.File != header.Name || header.Typeflag != tar.TypeReg || header.Size != part.Bytes || header.Size < 1 || header.Size > 100*1024*1024*1024 {
			fail(w, 400, "unexpected backup archive entry")
			return
		}
		seen[component] = true
		file, e := os.OpenFile(filepath.Join(pending, header.Name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			fail(w, 503, "backup persistence failed")
			return
		}
		_, e = io.Copy(file, tarReader)
		file.Close()
		if e != nil {
			fail(w, 400, "backup upload interrupted")
			return
		}
	}
	if len(seen) != len(backupComponents) {
		fail(w, 400, "backup components missing")
		return
	}
	final := filepath.Join(root, m.ID)
	if noSymlinks(final) != nil {
		fail(w, 409, "unsafe backup destination")
		return
	}
	if _, e = os.Stat(final); e == nil {
		fail(w, 409, "backup already exists")
		return
	}
	if os.Rename(pending, final) != nil {
		fail(w, 503, "backup persistence failed")
		return
	}
	loaded, key, e := readBackupManifest(dir, id, m.ID)
	if e != nil || validateBackup(dir, loaded, key) != nil {
		os.RemoveAll(final)
		fail(w, 400, "backup integrity verification failed")
		return
	}
	if _, e = readState(dir); os.IsNotExist(e) {
		if saveState(dir, stackState{ProjectID: id, Status: "recovery_required", Upstream: m.Upstream}) != nil {
			fail(w, 503, "recovery state persistence failed")
			return
		}
	}
	writeJSON(w, 201, map[string]string{"status": "imported", "backup_id": m.ID, "project_id": id})
}
func (p *provisioner) recoverBackup(ctx context.Context, dir, id, backupID string, state *stackState) error {
	if state.Status != "recovery_required" && state.Status != "provisioning" {
		return errors.New("fresh recovery requires imported backup state")
	}
	for _, kind := range []string{"container", "volume"} {
		args := []string{"--host=unix:///var/run/docker.sock", kind, "ls", "-q", "--filter", "label=com.docker.compose.project=" + stackName(id)}
		if kind == "container" {
			args = append(args, "--all")
		}
		raw, e := p.run(ctx, dir, args...)
		if e != nil || strings.TrimSpace(string(raw)) != "" {
			return errors.New("existing project resources require normal restore and a safety backup")
		}
	}
	m, key, e := readBackupManifest(dir, id, backupID)
	if e != nil {
		return e
	}
	if e = validateBackup(dir, m, key); e != nil {
		return e
	}
	source, e := openBackupPart(dir, id, backupID, "configuration", key)
	if e != nil {
		return e
	}
	var config backupConfiguration
	e = json.NewDecoder(io.LimitReader(source, 100<<20)).Decode(&config)
	source.Close()
	if e != nil {
		return e
	}
	state.Upstream = m.Upstream
	saveState(dir, *state)
	if e = extractReleaseAssets(dir, m.Upstream); e != nil {
		return e
	}
	if e = writeDotEnv(dir, config.Environment); e != nil {
		return e
	}
	if e = atomicJSON(filepath.Join(dir, "configuration.json"), config.Configuration); e != nil {
		return e
	}
	rendered, e := renderStackRelease(dir, id, config.Environment, m.Upstream)
	if e != nil {
		return e
	}
	applyCloudConfiguration(rendered, config.Configuration)
	if e = atomicJSON(filepath.Join(dir, "compose.json"), rendered); e != nil {
		return e
	}
	for _, name := range []string{"db-data", "db-config", "storage-data", "snippets"} {
		if _, e = p.run(ctx, dir, "--host=unix:///var/run/docker.sock", "volume", "create", "--label", "com.nbase.project="+id, "--label", "com.nbase.kind=supabase", "--label", "com.docker.compose.project="+stackName(id), stackName(id)+"_"+name); e != nil {
			return errors.New("recovery volume creation failed")
		}
	}
	state.OperationResult = map[string]any{"safety_backup_id": backupID, "recovery": "empty project only"}
	return p.restoreBackupMode(ctx, dir, id, backupID, state, false)
}
