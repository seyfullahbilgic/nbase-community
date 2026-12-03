package main

import (
	"archive/tar"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type backupPart struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}
type backupManifest struct {
	Format    string                `json:"format"`
	ID        string                `json:"id"`
	ProjectID string                `json:"project_id"`
	Upstream  string                `json:"upstream"`
	KeyID     string                `json:"key_id"`
	Created   time.Time             `json:"created_at"`
	Protected bool                  `json:"protected"`
	Parts     map[string]backupPart `json:"parts"`
	Signature string                `json:"signature"`
}
type backupConfiguration struct {
	Environment   map[string]string  `json:"environment"`
	Configuration cloudConfiguration `json:"configuration"`
	Functions     map[string][]byte  `json:"functions"`
}

var backupComponents = []string{"database", "storage", "dbconfig", "snippets", "configuration"}

func backupAAD(project, id, component string) string {
	return project + "\x00" + id + "\x00" + component
}
func signBackupManifest(m backupManifest, key []byte) string {
	m.Signature = ""
	raw, _ := json.Marshal(m)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("nbase-backup-manifest:"))
	mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil))
}
func readBackupManifest(dir, project, id string) (backupManifest, []byte, error) {
	var m backupManifest
	if !projectID.MatchString(id) {
		return m, nil, errors.New("invalid backup UUID")
	}
	filename := filepath.Join(dir, "backups", id, "manifest.json")
	if e := noSymlinks(filename); e != nil {
		return m, nil, e
	}
	raw, e := os.ReadFile(filename)
	if e != nil {
		return m, nil, e
	}
	if json.Unmarshal(raw, &m) != nil || m.ID != id || m.ProjectID != project || m.Format != "nbase-physical-v1" {
		return m, nil, errors.New("backup project binding mismatch")
	}
	key, e := backupReadKey(m.KeyID)
	if e != nil {
		return m, nil, e
	}
	expected := signBackupManifest(m, key)
	if !hmac.Equal([]byte(expected), []byte(m.Signature)) {
		return m, nil, errors.New("backup manifest authentication failed")
	}
	if len(m.Parts) != len(backupComponents) {
		return m, nil, errors.New("incomplete backup manifest")
	}
	for _, component := range backupComponents {
		part, ok := m.Parts[component]
		if !ok || part.File != component+".enc" || part.Bytes < 1 || part.Bytes > 100*1024*1024*1024 {
			return m, nil, errors.New("invalid backup component")
		}
	}
	return m, key, nil
}

type backupLimitWriter struct {
	writer         io.Writer
	written, limit int64
}

func (w *backupLimitWriter) Write(b []byte) (int, error) {
	if w.written+int64(len(b)) > w.limit {
		return 0, errors.New("backup component size limit reached")
	}
	n, e := w.writer.Write(b)
	w.written += int64(n)
	return n, e
}
func writeBackupPart(dir, project, id, component string, key []byte, write func(io.Writer) error) (backupPart, error) {
	part := backupPart{File: component + ".enc"}
	filename := filepath.Join(dir, part.File)
	f, e := os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return part, e
	}
	defer f.Close()
	digest := sha256.New()
	limited := &backupLimitWriter{writer: io.MultiWriter(f, digest), limit: 100 * 1024 * 1024 * 1024}
	encrypted, e := newBackupEncryptWriter(limited, key, backupAAD(project, id, component))
	if e != nil {
		return part, e
	}
	if e = write(encrypted); e != nil {
		return part, e
	}
	if e = encrypted.Close(); e != nil {
		return part, e
	}
	if e = f.Sync(); e != nil {
		return part, e
	}
	part.Bytes = limited.written
	part.SHA256 = hex.EncodeToString(digest.Sum(nil))
	return part, nil
}
func openBackupPart(dir, project, id, component string, key []byte) (io.ReadCloser, error) {
	filename := filepath.Join(dir, "backups", id, component+".enc")
	if e := noSymlinks(filename); e != nil {
		return nil, e
	}
	f, e := os.Open(filename)
	if e != nil {
		return nil, e
	}
	reader, e := newBackupDecryptReader(f, key, backupAAD(project, id, component))
	if e != nil {
		f.Close()
		return nil, e
	}
	return &backupReadCloser{Reader: reader, Closer: f}, nil
}

type backupReadCloser struct {
	io.Reader
	io.Closer
}

func validateBackup(dir string, m backupManifest, key []byte) error {
	for _, component := range backupComponents {
		part := m.Parts[component]
		filename := filepath.Join(dir, "backups", m.ID, part.File)
		if e := noSymlinks(filename); e != nil {
			return e
		}
		f, e := os.Open(filename)
		if e != nil {
			return e
		}
		digest := sha256.New()
		size, e := io.Copy(digest, f)
		f.Close()
		if e != nil || size != part.Bytes || hex.EncodeToString(digest.Sum(nil)) != part.SHA256 {
			return errors.New("backup component checksum mismatch")
		}
		plain, e := openBackupPart(dir, m.ProjectID, m.ID, component, key)
		if e != nil {
			return e
		}
		_, e = io.Copy(io.Discard, plain)
		plain.Close()
		if e != nil {
			return e
		}
	}
	return nil
}
func (p *provisioner) pauseProject(ctx context.Context, dir, id string) (func() error, error) {
	services, e := p.inspect(ctx, dir, id)
	if e != nil {
		return nil, e
	}

	resume := false
	for _, service := range services {
		if service.State == "running" {
			resume = true
		}
	}
	if e = p.edgeMaintenance(ctx, id, true); e != nil {
		return nil, e
	}
	names := []string{}
	for name := range cloudServices {
		names = append(names, name)
	}
	sort.Strings(names)
	recovered := false
	recoverProject := func() error {
		if recovered || !resume {
			return nil
		}
		recovery, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if _, err := p.compose(recovery, dir, id, "up", "-d", "--wait", "--wait-timeout", "240"); err != nil {
			return errors.New("project restart after backup failed")
		}
		if err := p.edgeMaintenance(recovery, id, false); err != nil {
			return errors.New("cannot clear project maintenance after backup")
		}
		recovered = true
		return nil
	}
	args := append([]string{"stop", "--timeout", "60"}, names...)
	if _, e = p.compose(ctx, dir, id, args...); e != nil {
		if err := recoverProject(); err != nil {
			return nil, err
		}
		return nil, errors.New("cannot quiesce project; running services recovered")
	}
	return recoverProject, nil
}
func (p *provisioner) createBackup(ctx context.Context, dir, id string, protected bool) (backupManifest, error) {
	return p.createBackupMode(ctx, dir, id, protected, true)
}
func (p *provisioner) createBackupMode(ctx context.Context, dir, id string, protected, resumeAfter bool) (m backupManifest, resultErr error) {
	key, keyID, e := backupCurrentKey()
	if e != nil {
		return m, e
	}
	backupID, e := randomUUID()
	if e != nil {
		return m, e
	}
	base := filepath.Join(dir, "backups")
	if e = noSymlinks(base); e != nil {
		return m, e
	}
	if e = os.MkdirAll(base, 0700); e != nil {
		return m, e
	}
	pending := filepath.Join(base, ".pending-"+backupID)
	if e = os.Mkdir(pending, 0700); e != nil {
		return m, e
	}
	defer os.RemoveAll(pending)
	resume, e := p.pauseProject(ctx, dir, id)
	if e != nil {
		return m, e
	}
	if resumeAfter {
		defer func() {
			if err := resume(); err != nil {
				resultErr = err
			}
		}()
	}
	state, e := readState(dir)
	if e != nil {
		return m, e
	}
	m = backupManifest{Format: "nbase-physical-v1", ID: backupID, ProjectID: id, Upstream: state.Upstream, KeyID: keyID, Created: time.Now().UTC(), Protected: protected, Parts: map[string]backupPart{}}
	for _, component := range backupComponents {
		part, e := writeBackupPart(pending, id, backupID, component, key, func(w io.Writer) error {
			switch component {
			case "database":
				return p.streamNamedVolume(ctx, dir, id, backupID, "db-data", false, nil, w)
			case "storage":
				return p.streamNamedVolume(ctx, dir, id, backupID, "storage-data", false, nil, w)
			case "dbconfig":
				return p.streamNamedVolume(ctx, dir, id, backupID, "db-config", false, nil, w)
			case "snippets":
				return p.streamNamedVolume(ctx, dir, id, backupID, "snippets", false, nil, w)
			case "configuration":
				env, e := readEnv(dir)
				if e != nil {
					return e
				}
				cfg, e := readCloudConfiguration(dir)
				if e != nil {
					return e
				}
				files := map[string][]byte{}
				root := filepath.Join(dir, "assets/volumes/functions")
				e = filepath.WalkDir(root, func(name string, d os.DirEntry, e error) error {
					if e != nil {
						return e
					}
					if e = noSymlinks(name); e != nil {
						return e
					}
					if d.IsDir() {
						return nil
					}
					relative, e := filepath.Rel(root, name)
					if e != nil {
						return e
					}
					b, e := os.ReadFile(name)
					if e != nil {
						return e
					}
					if len(b) > 2<<20 {
						return errors.New("function asset too large")
					}
					files[filepath.ToSlash(relative)] = b
					return nil
				})
				if e != nil {
					return e
				}
				return json.NewEncoder(w).Encode(backupConfiguration{env, cfg, files})
			}
			return errors.New("unknown backup component")
		})
		if e != nil {
			return m, fmt.Errorf("backup %s failed", component)
		}
		m.Parts[component] = part
	}
	m.Signature = signBackupManifest(m, key)
	if e = atomicJSON(filepath.Join(pending, "manifest.json"), m); e != nil {
		return m, e
	}
	if e = os.Rename(pending, filepath.Join(base, backupID)); e != nil {
		return m, e
	}
	// End maintenance before network replication; the local snapshot is complete.
	if resumeAfter {
		if e = resume(); e != nil {
			return m, e
		}
	}
	if e = p.mirrorBackup(ctx, dir, m); e != nil {
		return m, e
	}
	cfg, _ := readCloudConfiguration(dir)
	p.pruneBackups(dir, id, cfg.Resources.BackupRetention)
	return m, nil
}
func (p *provisioner) pruneBackups(dir, id string, retention int) {
	if retention < 1 {
		return
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "backups"))
	type entry struct {
		id      string
		created time.Time
	}
	valid := []entry{}
	for _, e := range entries {
		if !e.IsDir() || !projectID.MatchString(e.Name()) {
			continue
		}
		m, _, err := readBackupManifest(dir, id, e.Name())
		if err == nil && !m.Protected {
			valid = append(valid, entry{m.ID, m.Created})
		}
	}
	sort.Slice(valid, func(i, j int) bool { return valid[i].created.After(valid[j].created) })
	for i := retention; i < len(valid); i++ {
		target := filepath.Join(dir, "backups", valid[i].id)
		if noSymlinks(target) == nil {
			os.RemoveAll(target)
		}
	}
}
func copySafeTar(in io.Reader, out io.Writer) error {
	reader := tar.NewReader(in)
	writer := tar.NewWriter(out)
	var total int64
	count := 0
	for {
		h, e := reader.Next()
		if e == io.EOF {
			return writer.Close()
		}
		if e != nil {
			return e
		}
		name := strings.TrimPrefix(h.Name, "./")
		if name == "." || name == "" {
			continue
		}
		if strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || path.Clean(name) != strings.TrimSuffix(name, "/") || name == ".." || strings.HasPrefix(name, "../") {
			return errors.New("unsafe archive path")
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
			return errors.New("archive links and special files are prohibited")
		}
		if h.Size < 0 || h.Size > 100*1024*1024*1024 || h.Uid < 0 || h.Gid < 0 || h.Uid > 65535 || h.Gid > 65535 {
			return errors.New("invalid archive entry")
		}
		total += h.Size
		count++
		if total > 100*1024*1024*1024 || count > 1000000 {
			return errors.New("archive limit exceeded")
		}
		h.Name = name
		h.Mode &= 0777
		if e = writer.WriteHeader(h); e != nil {
			return e
		}
		if h.Typeflag == tar.TypeReg {
			if _, e = io.CopyN(writer, reader, h.Size); e != nil {
				return e
			}
		}
	}
}
func (p *provisioner) restoreBackup(ctx context.Context, dir, id, backupID string, state *stackState) error {
	return p.restoreBackupMode(ctx, dir, id, backupID, state, true)
}
func (p *provisioner) restoreBackupMode(ctx context.Context, dir, id, backupID string, state *stackState, makeSafety bool) error {
	m, key, e := readBackupManifest(dir, id, backupID)
	if e != nil {
		return e
	}
	if m.Upstream != state.Upstream {
		return errors.New("restore must use the backup's upstream release")
	}
	if e = validateBackup(dir, m, key); e != nil {
		return e
	}
	source, e := openBackupPart(dir, id, backupID, "configuration", key)
	if e != nil {
		return e
	}
	var config backupConfiguration
	decoder := json.NewDecoder(io.LimitReader(source, 100<<20))
	e = decoder.Decode(&config)
	source.Close()
	if e != nil {
		return errors.New("invalid backup configuration")
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(config.Environment["POSTGRES_PASSWORD"]) {
		return errors.New("invalid backup database password format")
	}
	if e = validateCloudConfiguration(config.Configuration); e != nil {
		return e
	}
	// Validate every archive before any destructive operation, including path/link checks.
	for _, part := range []string{"database", "storage", "dbconfig", "snippets"} {
		reader, e := openBackupPart(dir, id, backupID, part, key)
		if e != nil {
			return e
		}
		e = copySafeTar(reader, io.Discard)
		reader.Close()
		if e != nil {
			return e
		}
	}
	for name := range config.Functions {
		clean := path.Clean(name)
		if clean != name || strings.HasPrefix(name, "/") || strings.HasPrefix(name, "../") || strings.Contains(name, "\\") {
			return errors.New("invalid backup function path")
		}
	}

	if makeSafety {
		before, e := p.createBackupMode(ctx, dir, id, true, false)
		if e != nil {
			return errors.New("pre-restore safety backup failed")
		}
		if state.OperationResult == nil {
			state.OperationResult = map[string]any{}
		}
		state.OperationResult["safety_backup_id"] = before.ID
	} else {
		safeID, _ := state.OperationResult["safety_backup_id"].(string)
		if _, _, e := readBackupManifest(dir, id, safeID); e != nil {
			return errors.New("internal rollback requires a valid safety backup")
		}
	}

	// Failure must leave maintenance active; never restart a partially restored database.
	_, e = p.pauseProject(ctx, dir, id)
	if e != nil {
		return e
	}
	for _, part := range []string{"database", "dbconfig", "storage", "snippets"} {
		reader, e := openBackupPart(dir, id, backupID, part, key)
		if e != nil {
			return e
		}
		volume := map[string]string{"database": "db-data", "dbconfig": "db-config", "storage": "storage-data", "snippets": "snippets"}[part]
		pipeReader, pipeWriter := io.Pipe()
		done := make(chan error, 1)
		go func() {
			err := copySafeTar(reader, pipeWriter)
			reader.Close()
			pipeWriter.CloseWithError(err)
			done <- err
		}()
		e = p.streamNamedVolume(ctx, dir, id, backupID, volume, true, pipeReader, io.Discard)
		pipeReader.Close()
		copyErr := <-done
		if e != nil || copyErr != nil {
			return fmt.Errorf("restore %s failed; safety backup retained", part)
		}
	}
	if e = extractReleaseAssets(dir, m.Upstream); e != nil {
		return e
	}

	if e = writeDotEnv(dir, config.Environment); e != nil {
		return e
	}
	if e = atomicJSON(filepath.Join(dir, "configuration.json"), config.Configuration); e != nil {
		return e
	}
	rendered, e := renderStack(dir, id, config.Environment)
	if e != nil {
		return e
	}
	applyCloudConfiguration(rendered, config.Configuration)
	if e = atomicJSON(filepath.Join(dir, "compose.json"), rendered); e != nil {
		return e
	}
	root := filepath.Join(dir, "assets/volumes/functions")
	oldFunctions := filepath.Join(dir, "assets/volumes", ".functions-before-restore-"+state.OperationID)
	if e = noSymlinks(root); e != nil {
		return e
	}
	if e = noSymlinks(oldFunctions); e != nil {
		return e
	}
	if e = os.Rename(root, oldFunctions); e != nil {
		return e
	}
	if e = os.MkdirAll(root, 0755); e != nil {
		return e
	}
	for name, contents := range config.Functions {
		filename := filepath.Join(root, filepath.FromSlash(name))
		if e = noSymlinks(filename); e != nil {
			return e
		}
		if e = os.MkdirAll(filepath.Dir(filename), 0755); e != nil {
			return e
		}
		if e = atomicSource(filename, contents); e != nil {
			return e
		}
	}
	if _, e = p.compose(ctx, dir, id, "up", "-d", "--force-recreate", "--wait", "--wait-timeout", "240"); e != nil {
		return errors.New("restored services failed readiness")
	}
	os.RemoveAll(oldFunctions)
	if e = p.edgeMaintenance(ctx, id, false); e != nil {
		return errors.New("restored project healthy, but public edge maintenance could not be cleared")
	}
	state.ConfigurationRevision = config.Configuration.Revision
	state.OperationResult["restored_backup_id"] = backupID
	return nil
}
func (p *provisioner) backupAction(w http.ResponseWriter, r *http.Request, id, action string) bool {
	dir := filepath.Join(p.root, id)
	if action == "backups" {
		if r.Method == "GET" {
			entries, _ := os.ReadDir(filepath.Join(dir, "backups"))
			items := []backupManifest{}
			for _, e := range entries {
				if e.IsDir() && projectID.MatchString(e.Name()) {
					if m, _, err := readBackupManifest(dir, id, e.Name()); err == nil {
						items = append(items, m)
					}
				}
			}
			sort.Slice(items, func(i, j int) bool { return items[i].Created.After(items[j].Created) })
			if len(items) > 100 {
				items = items[:100]
			}
			writeJSON(w, 200, items)
			return true
		}
		if r.Method != "POST" {
			fail(w, 405, "GET or POST required")
			return true
		}
		if _, _, e := backupCurrentKey(); e != nil {
			fail(w, 503, "backup encryption key is not configured")
			return true
		}
		p.queueCloudJob(w, r, id, "backup", func(ctx context.Context, dir string, state *stackState) error {
			m, e := p.createBackup(ctx, dir, id, false)
			if e == nil {
				state.LastBackup = m.Created
				state.OperationResult = map[string]any{"backup_id": m.ID}
			}
			return e
		})
		return true
	}
	if action == "fetch-backup" {
		if r.Method != "POST" {
			fail(w, 405, "POST required")
			return true
		}
		var in struct {
			BackupID string `json:"backup_id"`
		}
		if !decodeCloud(w, r, &in, 1024) {
			return true
		}
		if !projectID.MatchString(in.BackupID) {
			fail(w, 400, "backup UUID required")
			return true
		}
		p.queueCloudJob(w, r, id, "fetch_backup", func(ctx context.Context, dir string, state *stackState) error {
			return p.fetchRemoteBackup(ctx, dir, id, in.BackupID)
		})
		return true
	}
	if action == "recover" {
		if r.Method != "POST" || os.Getenv("NBASE_ENABLE_RESTORE") != "enabled" {
			fail(w, 403, "fresh recovery requires enabled restore")
			return true
		}
		var in struct {
			BackupID string `json:"backup_id"`
			Confirm  string `json:"confirm_project_id"`
		}
		if !decodeCloud(w, r, &in, 1024) {
			return true
		}
		if in.Confirm != id || !projectID.MatchString(in.BackupID) {
			fail(w, 400, "exact project and backup UUID required")
			return true
		}
		p.queueCloudJob(w, r, id, "recover", func(ctx context.Context, dir string, state *stackState) error {
			return p.recoverBackup(ctx, dir, id, in.BackupID, state)
		})
		return true
	}
	if action == "restore" {
		if r.Method != "POST" {
			fail(w, 405, "POST required")
			return true
		}
		if os.Getenv("NBASE_ENABLE_RESTORE") != "enabled" {
			fail(w, 403, "restore is disabled by host operator")
			return true
		}
		var in struct {
			BackupID string `json:"backup_id"`
			Confirm  string `json:"confirm_project_id"`
		}
		if !decodeCloud(w, r, &in, 1024) {
			return true
		}
		if in.Confirm != id || !projectID.MatchString(in.BackupID) {
			fail(w, 400, "backup UUID and exact project confirmation required")
			return true
		}
		p.queueCloudJob(w, r, id, "restore", func(ctx context.Context, dir string, state *stackState) error {
			return p.restoreBackup(ctx, dir, id, in.BackupID, state)
		})
		return true
	}
	return false
}

func (p *provisioner) backupDownload(w http.ResponseWriter, r *http.Request) {
	id, backupID := r.PathValue("id"), r.PathValue("backup_id")
	if !projectID.MatchString(id) || !projectID.MatchString(backupID) {
		fail(w, 400, "invalid project or backup UUID")
		return
	}
	dir := filepath.Join(p.root, id)
	m, key, e := readBackupManifest(dir, id, backupID)
	if e != nil {
		fail(w, 404, "backup not found or key unavailable")
		return
	}
	if e = validateBackup(dir, m, key); e != nil {
		fail(w, 409, "backup integrity check failed")
		return
	}
	http.NewResponseController(w).SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "application/x-tar")
	w.Header().Set("Content-Disposition", `attachment; filename="nbase-`+id+`-`+backupID+`.tar"`)
	w.Header().Set("Cache-Control", "no-store")
	writer := tar.NewWriter(w)
	defer writer.Close()
	names := []string{"manifest.json"}
	for _, component := range backupComponents {
		names = append(names, component+".enc")
	}
	for _, name := range names {
		filename := filepath.Join(dir, "backups", backupID, name)
		file, e := os.Open(filename)
		if e != nil {
			return
		}
		info, e := file.Stat()
		if e != nil {
			file.Close()
			return
		}
		if e = writer.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: info.Size(), ModTime: m.Created}); e != nil {
			file.Close()
			return
		}
		_, e = io.Copy(writer, file)
		file.Close()
		if e != nil {
			return
		}
	}
}
