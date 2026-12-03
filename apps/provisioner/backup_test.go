package main

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestBackupEncryptionBoundaries(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	aad := backupAAD(fixtureID, fixtureOther, "database")
	plain := bytes.Repeat([]byte("private-backup-data"), 10000)
	var encrypted bytes.Buffer
	writer, e := newBackupEncryptWriter(&encrypted, key, aad)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = writer.Write(plain); e != nil {
		t.Fatal(e)
	}
	if e = writer.Close(); e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(encrypted.Bytes(), []byte("private-backup-data")) {
		t.Fatal("backup ciphertext contains plaintext")
	}
	read, e := newBackupDecryptReader(bytes.NewReader(encrypted.Bytes()), key, aad)
	if e != nil {
		t.Fatal(e)
	}
	decoded, e := io.ReadAll(read)
	if e != nil || !bytes.Equal(decoded, plain) {
		t.Fatal("backup roundtrip failed")
	}
	for _, input := range [][]byte{encrypted.Bytes()[:len(encrypted.Bytes())-1], append(append([]byte{}, encrypted.Bytes()...), 1), func() []byte { b := append([]byte{}, encrypted.Bytes()...); b[len(b)/2] ^= 1; return b }()} {
		reader, e := newBackupDecryptReader(bytes.NewReader(input), key, aad)
		if e == nil {
			_, e = io.ReadAll(reader)
		}
		if e == nil {
			t.Fatal("truncated, appended or tampered backup accepted")
		}
	}
	reader, e := newBackupDecryptReader(bytes.NewReader(encrypted.Bytes()), key, backupAAD(fixtureOther, fixtureOther, "database"))
	if e == nil {
		_, e = io.ReadAll(reader)
	}
	if e == nil {
		t.Fatal("cross-project backup substitution accepted")
	}
}
func TestBackupArchiveTraversalProtection(t *testing.T) {
	for _, name := range []string{"../escape", "/absolute", "dir/../../escape", "dir//file", "dir\\escape"} {
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: 1, Typeflag: tar.TypeReg})
		tw.Write([]byte("x"))
		tw.Close()
		if copySafeTar(&buf, io.Discard) == nil {
			t.Fatalf("unsafe archive path accepted: %s", name)
		}
	}
	for _, kind := range []byte{tar.TypeSymlink, tar.TypeLink, tar.TypeChar, tar.TypeBlock, tar.TypeFifo} {
		var b bytes.Buffer
		tw := tar.NewWriter(&b)
		tw.WriteHeader(&tar.Header{Name: "safe", Typeflag: kind, Linkname: "/etc/passwd", Mode: 0600})
		tw.Close()
		if copySafeTar(&b, io.Discard) == nil {
			t.Fatal("archive link or special file accepted")
		}
	}
}
func TestBackupManifestAndKeyRotation(t *testing.T) {
	t.Setenv("NBASE_BACKUP_KEY", strings.Repeat("ab", 32))
	key, id, e := backupCurrentKey()
	if e != nil {
		t.Fatal(e)
	}
	m := backupManifest{ID: fixtureOther, ProjectID: fixtureID, KeyID: id, Parts: map[string]backupPart{}}
	m.Signature = signBackupManifest(m, key)
	m.ProjectID = fixtureOther
	if m.Signature == signBackupManifest(m, key) {
		t.Fatal("manifest project is not authenticated")
	}
	t.Setenv("NBASE_BACKUP_KEY", strings.Repeat("cd", 32))
	old, _ := json.Marshal([]string{strings.Repeat("ab", 32)})
	t.Setenv("NBASE_BACKUP_PREVIOUS_KEYS", string(old))
	found, e := backupReadKey(id)
	if e != nil || !bytes.Equal(found, key) {
		t.Fatal("previous backup key cannot be recovered")
	}
}
func TestEncryptedBackupAndRestoreWorkflow(t *testing.T) {
	var stopped atomic.Bool
	var uploads atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if stopped.Load() {
			t.Error("remote upload attempted while project stopped")
		}
		uploads.Add(1)
		w.WriteHeader(200)
	}))
	defer remote.Close()
	t.Setenv("NBASE_BACKUP_S3_ENDPOINT", remote.URL)
	t.Setenv("NBASE_BACKUP_S3_INSECURE", "enabled")
	t.Setenv("NBASE_BACKUP_S3_BUCKET", "test-backups")
	t.Setenv("NBASE_BACKUP_S3_ACCESS_KEY", "test")
	t.Setenv("NBASE_BACKUP_S3_SECRET_KEY", "test")
	t.Setenv("NBASE_BACKUP_KEY", strings.Repeat("ab", 32))
	p := testProvisioner(t)
	dir := filepath.Join(p.root, fixtureID)
	os.Mkdir(dir, 0700)
	if e := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15433}); e != nil {
		t.Fatal(e)
	}
	p.run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, " ps ") {
			return []byte(`[{"Service":"db","State":"running","Health":"healthy"}]`), nil
		}
		if strings.Contains(joined, " stop ") {
			stopped.Store(true)
		}
		if strings.Contains(joined, " up ") {
			stopped.Store(false)
		}

		if strings.Contains(joined, "volume inspect") {
			b, _ := json.Marshal(map[string]string{"com.nbase.project": fixtureID, "com.docker.compose.project": stackName(fixtureID)})
			return b, nil
		}
		return []byte("[]"), nil
	}
	p.stream = func(_ context.Context, _ string, args []string, input io.Reader, out io.Writer) error {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "pg_dump") {
			_, e := io.WriteString(out, "PGDMP-private-fixture")
			return e
		}
		if input != nil {
			_, e := io.Copy(io.Discard, input)
			return e
		}
		if strings.Contains(joined, "--mount") {
			if !strings.Contains(joined, "--network none") || !strings.Contains(joined, "com.nbase.project="+fixtureID) {
				return fmt.Errorf("unsafe helper")
			}
			w := tar.NewWriter(out)
			data := []byte("private-volume-fixture")
			if e := w.WriteHeader(&tar.Header{Name: "file.txt", Mode: 0600, Size: int64(len(data)), Typeflag: tar.TypeReg}); e != nil {
				return e
			}
			w.Write(data)
			return w.Close()
		}
		return nil
	}
	m, e := p.createBackup(context.Background(), dir, fixtureID, false)
	if e != nil {
		t.Fatal(e)
	}
	if stopped.Load() || uploads.Load() != 6 {
		t.Fatal("backup did not resume before all remote uploads")
	}
	t.Setenv("NBASE_BACKUP_S3_ENDPOINT", "")
	verified, key, e := readBackupManifest(dir, fixtureID, m.ID)
	if e != nil {
		t.Fatal(e)
	}
	if e = validateBackup(dir, verified, key); e != nil {
		t.Fatal(e)
	}
	state, _ := readState(dir)
	state.OperationID, _ = randomUUID()
	if e = p.restoreBackup(context.Background(), dir, fixtureID, m.ID, &state); e != nil {
		t.Fatal(e)
	}
	if state.OperationResult["safety_backup_id"] == "" {
		t.Fatal("restore lacks safety backup")
	}
	if _, _, e = readBackupManifest(dir, fixtureOther, m.ID); e == nil {
		t.Fatal("cross-project restore accepted")
	}
	filename := filepath.Join(dir, "backups", m.ID, "database.enc")
	raw, _ := os.ReadFile(filename)
	raw[len(raw)-1] ^= 1
	os.WriteFile(filename, raw, 0600)
	if e = validateBackup(dir, m, key); e == nil {
		t.Fatal("corrupt backup accepted")
	}
}

func TestPauseProjectRecoversAfterPartialStopFailure(t *testing.T) {
	p := testProvisioner(t)
	resumed := false
	p.run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, " ps ") {
			return []byte(`[{"Service":"db","State":"running"}]`), nil
		}
		if strings.Contains(joined, " stop ") {
			return nil, fmt.Errorf("partial stop failure")
		}
		if strings.Contains(joined, " up ") {
			resumed = true
		}
		return nil, nil
	}
	_, err := p.pauseProject(context.Background(), t.TempDir(), fixtureID)
	if err == nil || !resumed {
		t.Fatal("partial stop failure did not attempt recovery")
	}
}
