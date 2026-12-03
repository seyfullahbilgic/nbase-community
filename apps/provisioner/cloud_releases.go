package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type releaseManifest struct {
	Repository string            `json:"repository"`
	Commit     string            `json:"commit"`
	Files      map[string]string `json:"files"`
}
type trustedRelease struct {
	Manifest releaseManifest
	FS       fs.FS
}

var releaseID = regexp.MustCompile(`^[0-9a-f]{40}$`)

func loadRelease(id string) (trustedRelease, error) {
	var out trustedRelease
	if !releaseID.MatchString(id) {
		return out, errors.New("invalid release commit")
	}
	if id == upstreamCommit {
		raw, e := upstream.ReadFile("upstream/manifest.json")
		if e != nil {
			return out, e
		}
		if json.Unmarshal(raw, &out.Manifest) != nil {
			return out, errors.New("invalid embedded release")
		}
		sub, e := fs.Sub(upstream, "upstream")
		out.FS = sub
		return out, e
	}
	root := os.Getenv("NBASE_RELEASES_ROOT")
	if !filepath.IsAbs(root) {
		return out, errors.New("release bundle directory not configured")
	}
	path := filepath.Join(root, id)
	if e := noSymlinks(path); e != nil {
		return out, e
	}
	raw, e := os.ReadFile(filepath.Join(path, "manifest.json"))
	if e != nil {
		return out, errors.New("release bundle not installed")
	}
	var allowed map[string]string
	if json.Unmarshal([]byte(os.Getenv("NBASE_RELEASE_MANIFESTS")), &allowed) != nil {
		return out, errors.New("release manifest allowlist not configured")
	}
	sum := sha256.Sum256(raw)
	if allowed[id] != hex.EncodeToString(sum[:]) {
		return out, errors.New("release manifest is not pinned by the host operator")
	}
	if json.Unmarshal(raw, &out.Manifest) != nil || out.Manifest.Commit != id || out.Manifest.Repository != "https://github.com/supabase/supabase" {
		return out, errors.New("invalid release provenance")
	}
	var total int64
	for name, want := range out.Manifest.Files {
		if !fs.ValidPath(name) || strings.Contains(name, "\\") {
			return out, errors.New("invalid release file path")
		}
		filename := filepath.Join(path, filepath.FromSlash(name))
		if e = noSymlinks(filename); e != nil {
			return out, e
		}
		info, e := os.Stat(filename)
		if e != nil || !info.Mode().IsRegular() || info.Size() > 5<<20 {
			return out, errors.New("invalid release asset")
		}
		total += info.Size()
		if total > 50<<20 {
			return out, errors.New("release bundle too large")
		}
		b, e := os.ReadFile(filename)
		if e != nil {
			return out, e
		}
		hash := sha256.Sum256(b)
		if hex.EncodeToString(hash[:]) != want {
			return out, errors.New("release asset checksum mismatch")
		}
	}
	out.FS = os.DirFS(path)
	return out, nil
}
func releaseCompose(id string) (map[string]any, error) {
	release, e := loadRelease(id)
	if e != nil {
		return nil, e
	}
	raw, e := fs.ReadFile(release.FS, "compose.json")
	if e != nil {
		return nil, e
	}
	var config map[string]any
	if json.Unmarshal(raw, &config) != nil {
		return nil, errors.New("invalid release Compose")
	}
	services, ok := config["services"].(map[string]any)
	if !ok || len(services) != len(cloudServices) {
		return nil, errors.New("release service topology requires a controller update")
	}
	for name, value := range services {
		if !cloudServices[name] {
			return nil, errors.New("unsupported release service")
		}
		service, ok := value.(map[string]any)
		if !ok {
			return nil, errors.New("invalid service")
		}
		image, ok := service["image"].(string)
		if !ok || strings.Contains(image, "${") || !strings.Contains(image, ":") || strings.HasSuffix(image, ":latest") {
			return nil, errors.New("release images must be version pinned")
		}
		if mounts, ok := service["volumes"].([]any); ok {
			for _, v := range mounts {
				mount, ok := v.(string)
				if !ok {
					return nil, errors.New("unsupported release mount format")
				}
				source, _, _ := strings.Cut(mount, ":")
				if !strings.HasPrefix(source, "./volumes/") && source != "db-config" && source != "deno-cache" {
					return nil, errors.New("release contains a prohibited mount")
				}
			}
		}
	}
	return config, nil
}
func postgresMajor(config map[string]any) (int, error) {
	services := config["services"].(map[string]any)
	image, _ := services["db"].(map[string]any)["image"].(string)
	parts := regexp.MustCompile(`^supabase/postgres:([0-9]+)\.`).FindStringSubmatch(image)
	if len(parts) != 2 {
		return 0, errors.New("unrecognized Supabase Postgres release")
	}
	return strconv.Atoi(parts[1])
}
func extractReleaseAssets(dir, id string) error {
	release, e := loadRelease(id)
	if e != nil {
		return e
	}
	_, existing := readState(dir)
	initial := existing != nil
	e = fs.WalkDir(release.FS, "volumes", func(name string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		target := filepath.Join(dir, "assets", filepath.FromSlash(name))
		if e = noSymlinks(target); e != nil {
			return e
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if !initial && strings.HasPrefix(name, "volumes/functions/") && !strings.HasPrefix(name, "volumes/functions/main/") && name != "volumes/functions/deno.jsonc" {
			return nil
		}
		raw, e := fs.ReadFile(release.FS, name)
		if e != nil {
			return e
		}
		if name == "volumes/functions/main/index.ts" {
			raw = []byte(strings.ReplaceAll(string(raw), "'jsr:@panva/jose@6'", "'../dependencies/jose/index.js'"))
		}
		return os.WriteFile(target, raw, 0644)
	})
	if e != nil {
		return e
	}
	return installRuntimeDependencies(dir)
}
func (p *provisioner) releaseAction(w http.ResponseWriter, r *http.Request, id, action string) bool {
	if action == "releases" && r.Method == "GET" {
		ids := []string{upstreamCommit}
		var allowed map[string]string
		json.Unmarshal([]byte(os.Getenv("NBASE_RELEASE_MANIFESTS")), &allowed)
		for id := range allowed {
			if id != upstreamCommit {
				if _, e := loadRelease(id); e == nil {
					ids = append(ids, id)
				}
			}
		}
		sort.Strings(ids)
		writeJSON(w, 200, map[string]any{"releases": ids, "postgres_major_upgrades": "manual migration required"})
		return true
	}
	if action != "upgrade" && action != "rollback" {
		return false
	}
	if r.Method != "POST" {
		fail(w, 405, "POST required")
		return true
	}
	var in struct {
		Release  string `json:"release"`
		BackupID string `json:"backup_id"`
		Confirm  string `json:"confirm_project_id"`
	}
	if !decodeCloud(w, r, &in, 4096) {
		return true
	}
	if in.Confirm != id {
		fail(w, 400, "exact project UUID confirmation required")
		return true
	}
	if _, _, e := backupCurrentKey(); e != nil {
		fail(w, 503, "upgrades require configured encrypted backups")
		return true
	}
	if action == "rollback" {
		if os.Getenv("NBASE_ENABLE_RESTORE") != "enabled" || !projectID.MatchString(in.BackupID) {
			fail(w, 403, "rollback requires enabled restore and backup UUID")
			return true
		}
		dir := filepath.Join(p.root, id)
		m, _, e := readBackupManifest(dir, id, in.BackupID)
		if e != nil {
			fail(w, 404, "rollback backup unavailable")
			return true
		}
		in.Release = m.Upstream
	}
	target, e := releaseCompose(in.Release)
	if e != nil {
		fail(w, 400, e.Error())
		return true
	}
	p.queueCloudJob(w, r, id, action, func(ctx context.Context, dir string, state *stackState) error {
		oldVersion := state.Upstream
		if in.Release == oldVersion && action == "upgrade" {
			state.OperationResult = map[string]any{"status": "already_current", "release": oldVersion}
			return nil
		}
		old, e := releaseCompose(oldVersion)
		if e != nil {
			return e
		}
		from, e := postgresMajor(old)
		if e != nil {
			return e
		}
		to, e := postgresMajor(target)
		if e != nil || from != to {
			return errors.New("PostgreSQL major changes require a separate tested migration")
		}
		safety, e := p.createBackupMode(ctx, dir, id, true, false)
		if e != nil {
			return errors.New("upgrade safety backup failed")
		}
		state.OperationResult = map[string]any{"safety_backup_id": safety.ID, "previous_release": oldVersion, "release": in.Release}
		if e = extractReleaseAssets(dir, in.Release); e != nil {
			return e
		}
		env, e := readEnv(dir)
		if e != nil {
			return e
		}
		cfg, e := readCloudConfiguration(dir)
		if e != nil {
			return e
		}
		rendered, e := renderStackRelease(dir, id, env, in.Release)
		if e != nil {
			return e
		}
		applyCloudConfiguration(rendered, cfg)
		if e = atomicJSON(filepath.Join(dir, "compose.json"), rendered); e != nil {
			return e
		}
		state.Upstream = in.Release
		saveState(dir, *state)
		if action == "rollback" {
			if e = p.restoreBackupMode(ctx, dir, id, in.BackupID, state, false); e != nil {
				return fmt.Errorf("rollback restore failed; safety backup %s retained", safety.ID)
			}
			state.OperationResult["rollback_backup_id"] = in.BackupID
			return nil
		}
		if out, e := p.compose(ctx, dir, id, "up", "-d", "--wait", "--wait-timeout", "300", "--pull", "missing"); e != nil {
			if failed, e := p.createBackupMode(ctx, dir, id, true, false); e == nil {
				state.OperationResult["failed_upgrade_snapshot"] = failed.ID
			}
			state.Upstream = oldVersion
			extractReleaseAssets(dir, oldVersion)
			saveState(dir, *state)
			if restoreErr := p.restoreBackupMode(ctx, dir, id, safety.ID, state, false); restoreErr != nil {
				return fmt.Errorf("upgrade failed; automatic restore failed; use safety backup %s", safety.ID)
			}
			return fmt.Errorf("upgrade failed and the previous release was restored: %s", out)
		}
		if e = p.edgeMaintenance(ctx, id, false); e != nil {
			return errors.New("release healthy but edge maintenance could not be cleared")
		}
		return nil
	})
	return true
}
