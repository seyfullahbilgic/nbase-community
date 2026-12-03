package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackageAndMigrationFiles(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "index.ts"), []byte("import './helper.ts'"), 0600)
	os.WriteFile(filepath.Join(root, "helper.ts"), []byte("export const value=1"), 0600)
	files, e := readPackage(root)
	if e != nil || len(files) != 2 {
		t.Fatal("package read failed")
	}
	os.Symlink("/tmp", filepath.Join(root, "escape"))
	if _, e = readPackage(root); e == nil {
		t.Fatal("package symlink accepted")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "20260101000001_first.sql"), []byte("CREATE TABLE first(id int)"), 0600)
	os.WriteFile(filepath.Join(dir, "20260101000002_second.sql"), []byte("ALTER TABLE first ADD COLUMN name text"), 0600)
	items, e := readMigrations(dir)
	if e != nil || len(items) != 2 || items[0].Version != "20260101000001" {
		t.Fatal("migration ordering failed")
	}
	os.WriteFile(filepath.Join(dir, "20260101000001_duplicate.sql"), []byte("SELECT 1"), 0600)
	if _, e = readMigrations(dir); e == nil {
		t.Fatal("duplicate version accepted")
	}
}
func TestManagementClientAuthenticationAndRedirect(t *testing.T) {
	var auth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "https://untrusted.example.test", 302)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"status":"ok"}`)
	}))
	defer server.Close()
	t.Setenv("NBASE_URL", server.URL)
	t.Setenv("NBASE_ACCESS_TOKEN", "np_test-fixture")
	c, e := newClient()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = c.call(context.Background(), "GET", "/safe", nil); e != nil {
		t.Fatal(e)
	}
	if auth != "Bearer np_test-fixture" {
		t.Fatal("personal token omitted")
	}
	if _, e = c.call(context.Background(), "GET", "/redirect", nil); e == nil {
		t.Fatal("redirect accepted")
	}
	t.Setenv("NBASE_URL", "http://public.example.test")
	if _, e = newClient(); e == nil {
		t.Fatal("plaintext remote accepted")
	}
	t.Setenv("NBASE_URL", "https://user:password@example.test")
	if _, e = newClient(); e == nil {
		t.Fatal("URL credentials accepted")
	}
}
func TestInvalidCLIFlags(t *testing.T) {
	for _, args := range [][]string{{}, {"unknown", "command", "--unexpected"}} {
		if e := run(args, io.Discard); e == nil || strings.Contains(e.Error(), "test-fixture") {
			t.Fatal("invalid invocation or credential error")
		}
	}
}
