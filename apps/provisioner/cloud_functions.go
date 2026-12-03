package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var functionName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,47}$`)

func validFunctionName(name string) bool {
	return functionName.MatchString(name) && name != "main" && name != "dependencies" && name != "nbase-health"
}
func (p *provisioner) listFunctions(w http.ResponseWriter, r *http.Request, id string) {
	dir := filepath.Join(p.root, id, "assets/volumes/functions")
	if e := noSymlinks(dir); e != nil {
		fail(w, 409, "unsafe function directory")
		return
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		fail(w, 404, "stack not found")
		return
	}
	items := []map[string]any{}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "main" || entry.Name() == "dependencies" {
			continue
		}
		source := filepath.Join(dir, entry.Name(), "index.ts")
		if noSymlinks(source) != nil {
			fail(w, 409, "unsafe function source")
			return
		}
		raw, e := os.ReadFile(source)
		if e != nil {
			continue
		}
		sum := sha256.Sum256(raw)
		items = append(items, map[string]any{"name": entry.Name(), "sha256": fmt.Sprintf("%x", sum), "bytes": len(raw), "builtin": entry.Name() == "nbase-health"})
	}
	writeJSON(w, 200, items)
}
func validateFunctionFiles(files map[string]string) error {
	if len(files) < 1 || len(files) > 100 || files["index.ts"] == "" {
		return fmt.Errorf("index.ts and at most 100 files required")
	}
	total := 0
	for name, source := range files {
		if !fs.ValidPath(name) || strings.Contains(name, "\\") || strings.HasPrefix(name, ".") || strings.Contains(name, "/.") {
			return fmt.Errorf("invalid function file path")
		}
		switch path.Ext(name) {
		case ".ts", ".js", ".json", ".jsonc":
		default:
			return fmt.Errorf("supported files: .ts, .js, .json, .jsonc")
		}
		total += len(source)
		if len(source) > 256<<10 || total > 1<<20 {
			return fmt.Errorf("function package exceeds size limits")
		}
	}
	return nil
}
func readFunctionFiles(root string) (map[string]string, error) {
	files := map[string]string{}
	if e := noSymlinks(root); e != nil {
		return nil, e
	}
	e := filepath.WalkDir(root, func(name string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("function symlinks prohibited")
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("special files prohibited")
		}
		info, e := d.Info()
		if e != nil || info.Size() > 256<<10 {
			return fmt.Errorf("function file exceeds limit")
		}
		raw, e := os.ReadFile(name)
		if e != nil {
			return e
		}
		relative, _ := filepath.Rel(root, name)
		files[filepath.ToSlash(relative)] = string(raw)
		if len(files) > 100 {
			return fmt.Errorf("function file count limit")
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	if e = validateFunctionFiles(files); e != nil {
		return nil, e
	}
	return files, nil
}
func replaceFunctionFiles(root string, files map[string]string) error {
	if e := validateFunctionFiles(files); e != nil {
		return e
	}
	if e := noSymlinks(root); e != nil {
		return e
	}
	parent := filepath.Dir(root)
	if e := os.MkdirAll(parent, 0755); e != nil {
		return e
	}
	temporary, e := os.MkdirTemp(parent, ".deploy-*")
	if e != nil {
		return e
	}
	defer os.RemoveAll(temporary)
	if e = os.Chmod(temporary, 0755); e != nil {
		return e
	}
	for name, source := range files {
		filename := filepath.Join(temporary, filepath.FromSlash(name))
		if e = os.MkdirAll(filepath.Dir(filename), 0755); e != nil {
			return e
		}
		if e = atomicSource(filename, []byte(source)); e != nil {
			return e
		}
	}
	previous := temporary + "-previous"
	existed := false
	if _, e = os.Stat(root); e == nil {
		if e = os.Rename(root, previous); e != nil {
			return e
		}
		existed = true
	} else if !os.IsNotExist(e) {
		return e
	}
	if e = os.Rename(temporary, root); e != nil {
		if existed {
			if restoreErr := os.Rename(previous, root); restoreErr != nil {
				return fmt.Errorf("function replacement and rollback failed; previous package was retained")
			}
		}
		return e
	}
	if existed {
		os.RemoveAll(previous)
	}
	return nil
}
func (p *provisioner) functionAction(w http.ResponseWriter, r *http.Request) {
	id, name := r.PathValue("id"), r.PathValue("name")
	if !projectID.MatchString(id) || !validFunctionName(name) {
		fail(w, 400, "invalid or protected function name")
		return
	}
	dir := filepath.Join(p.root, id)
	root := filepath.Join(dir, "assets/volumes/functions", name)
	if e := noSymlinks(root); e != nil {
		fail(w, 409, "unsafe function path")
		return
	}
	versionDir := filepath.Join(dir, "function-versions", name)
	if noSymlinks(versionDir) != nil {
		fail(w, 409, "unsafe function versions")
		return
	}
	if r.Method == "GET" {
		files, e := readFunctionFiles(root)
		if e != nil {
			fail(w, 404, "function not found or invalid package")
			return
		}
		versions := []string{}
		if entries, e := os.ReadDir(versionDir); e == nil {
			seen := map[string]bool{}
			for _, entry := range entries {
				version := strings.TrimSuffix(strings.TrimSuffix(entry.Name(), ".json"), ".ts")
				if projectID.MatchString(version) && !seen[version] {
					versions = append(versions, version)
					seen[version] = true
				}
			}
		}
		sort.Strings(versions)
		writeJSON(w, 200, map[string]any{"name": name, "source": files["index.ts"], "files": files, "versions": versions})
		return
	}
	if r.Method != "PUT" && r.Method != "POST" && r.Method != "DELETE" {
		fail(w, 405, "PUT, POST or DELETE required")
		return
	}
	var in struct {
		Source  string            `json:"source"`
		Version string            `json:"version"`
		Files   map[string]string `json:"files"`
	}
	if r.Method != "DELETE" {
		if !decodeCloud(w, r, &in, 2<<20) {
			return
		}
		if r.Method == "POST" && !projectID.MatchString(in.Version) {
			fail(w, 400, "rollback version UUID required")
			return
		}
		if r.Method == "PUT" {
			if len(in.Files) > 0 && in.Source != "" {
				fail(w, 400, "use source or files")
				return
			}
			if len(in.Files) == 0 {
				in.Files = map[string]string{"index.ts": in.Source}
			}
			if e := validateFunctionFiles(in.Files); e != nil {
				fail(w, 400, e.Error())
				return
			}
		}
	}
	p.queueCloudJob(w, r, id, "function_"+strings.ToLower(r.Method), func(ctx context.Context, dir string, state *stackState) error {
		if e := os.MkdirAll(versionDir, 0700); e != nil {
			return e
		}
		old, e := readFunctionFiles(root)
		if e != nil && !os.IsNotExist(e) {
			return e
		}
		if old != nil {
			if e = atomicJSON(filepath.Join(versionDir, state.OperationID+".json"), old); e != nil {
				return e
			}
		}
		if r.Method == "DELETE" {
			if old == nil {
				return fmt.Errorf("function not found")
			}
			if e = os.RemoveAll(root); e != nil {
				return e
			}
		} else {
			files := in.Files
			if r.Method == "POST" {
				versionFile := filepath.Join(versionDir, in.Version+".json")
				if e = noSymlinks(versionFile); e != nil {
					return e
				}
				b, readErr := os.ReadFile(versionFile)
				if os.IsNotExist(readErr) {
					legacy := filepath.Join(versionDir, in.Version+".ts")
					if e = noSymlinks(legacy); e != nil {
						return e
					}
					b, readErr = os.ReadFile(legacy)
					files = map[string]string{"index.ts": string(b)}
				} else if readErr == nil {
					readErr = json.Unmarshal(b, &files)
				}
				if readErr != nil {
					return fmt.Errorf("function version not found")
				}
			}
			entries, _ := os.ReadDir(filepath.Dir(root))
			if len(entries) > 103 && old == nil {
				return fmt.Errorf("function count limit reached")
			}
			if e = replaceFunctionFiles(root, files); e != nil {
				return e
			}
		}
		if _, e = p.compose(ctx, dir, id, "restart", "--timeout", "10", "functions"); e != nil {
			if old != nil {
				replaceFunctionFiles(root, old)
			} else {
				os.RemoveAll(root)
			}
			p.compose(ctx, dir, id, "restart", "--timeout", "10", "functions")
			return fmt.Errorf("runtime restart failed; previous function package restoration attempted")
		}
		state.OperationResult = map[string]any{"name": name, "version": state.OperationID, "files": len(in.Files)}
		return nil
	})
}

func atomicSource(path string, source []byte) error {
	if e := noSymlinks(path); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".function-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if e = f.Chmod(0644); e != nil {
		f.Close()
		return e
	}
	if _, e = f.Write(source); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}
