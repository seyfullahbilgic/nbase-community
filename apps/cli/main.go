package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var uuid = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)

type client struct {
	base, token, key string
	http             *http.Client
}

func newClient() (*client, error) {
	base := strings.TrimRight(os.Getenv("NBASE_URL"), "/")
	parsed, e := url.Parse(base)
	if e != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Path != "" || (parsed.Scheme != "https" && !(parsed.Scheme == "http" && (parsed.Hostname() == "localhost" || parsed.Hostname() == "127.0.0.1"))) {
		return nil, errors.New("NBASE_URL must be an HTTPS origin (HTTP allowed only on localhost)")
	}
	token, key := os.Getenv("NBASE_ACCESS_TOKEN"), os.Getenv("NBASE_API_KEY")
	if token == "" && key == "" {
		return nil, errors.New("set NBASE_ACCESS_TOKEN (scoped personal token) or NBASE_API_KEY")
	}
	return &client{base, token, key, &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *client) call(ctx context.Context, method, path string, body any) (json.RawMessage, error) {
	var input io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return nil, e
		}
		input = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, c.base+path, input)
	if e != nil {
		return nil, e
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	} else {
		req.Header.Set("X-API-Key", c.key)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, e := c.http.Do(req)
	if e != nil {
		return nil, errors.New("management API connection failed")
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
	if e != nil || len(b) > 2<<20 || !json.Valid(b) {
		return nil, errors.New("invalid management API response")
	}
	if resp.StatusCode >= 300 {
		var failure struct {
			Error string `json:"error"`
		}
		json.Unmarshal(b, &failure)
		return nil, fmt.Errorf("management API HTTP %d: %s", resp.StatusCode, failure.Error)
	}
	return b, nil
}
func readPackage(root string) (map[string]string, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	files := map[string]string{}
	total := 0
	e := filepath.WalkDir(root, func(name string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.Type()&os.ModeSymlink != 0 {
			return errors.New("function symlinks prohibited")
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return errors.New("function special files prohibited")
		}
		if d.IsDir() {
			if name != root && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(name) {
		case ".ts", ".js", ".json", ".jsonc":
		default:
			return nil
		}
		info, e := d.Info()
		if e != nil || info.Size() > 256<<10 {
			return errors.New("function file exceeds 256 KiB")
		}
		relative, e := filepath.Rel(root, name)
		if e != nil {
			return e
		}
		file, e := dir.Open(relative)
		if e != nil {
			return e
		}
		defer file.Close()
		info, e = file.Stat()
		if e != nil || !info.Mode().IsRegular() {
			return errors.New("function file must be regular")
		}
		b, e := io.ReadAll(io.LimitReader(file, (256<<10)+1))
		if e != nil {
			return e
		}
		if len(b) > 256<<10 {
			return errors.New("function file exceeds 256 KiB")
		}
		total += len(b)
		if total > 1<<20 || len(files) >= 100 {
			return errors.New("function package exceeds 1 MiB or 100 files")
		}
		files[filepath.ToSlash(relative)] = string(b)
		return nil
	})
	if e != nil {
		return nil, e
	}
	if files["index.ts"] == "" {
		return nil, errors.New("function index.ts required")
	}
	return files, nil
}

type migration struct {
	Version string `json:"version"`
	Name    string `json:"name"`
	SQL     string `json:"sql"`
}

func readMigrations(root string) ([]migration, error) {
	entries, e := os.ReadDir(root)
	if e != nil {
		return nil, e
	}
	pattern := regexp.MustCompile(`^([0-9]{1,20})_([A-Za-z0-9_-]+)\.sql$`)
	items := []migration{}
	seen := map[string]bool{}
	total := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		match := pattern.FindStringSubmatch(entry.Name())
		if match == nil || seen[match[1]] {
			return nil, errors.New("migration filenames must be unique VERSION_name.sql")
		}
		if !entry.Type().IsRegular() {
			return nil, errors.New("migration symlinks prohibited")
		}
		info, e := entry.Info()
		if e != nil || info.Size() > 256<<10 {
			return nil, errors.New("migration exceeds 256 KiB")
		}
		b, e := os.ReadFile(filepath.Join(root, entry.Name()))
		if e != nil {
			return nil, e
		}
		total += len(b)
		if total > 1<<20 || len(items) >= 100 {
			return nil, errors.New("migration batch exceeds limits")
		}
		seen[match[1]] = true
		items = append(items, migration{match[1], match[2], string(b)})
	}
	if len(items) == 0 {
		return nil, errors.New("no migration SQL files found")
	}
	sort.Slice(items, func(i, j int) bool { return versionBefore(items[i].Version, items[j].Version) })
	return items, nil
}
func (c *client) wait(ctx context.Context, project, operation string) error {
	if !uuid.MatchString(operation) {
		return errors.New("invalid operation ID")
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		raw, e := c.call(ctx, "GET", "/v1/projects/"+project+"/supabase/jobs", nil)
		if e != nil {
			return e
		}
		var jobs []struct {
			ID     string `json:"operation_id"`
			Status string `json:"operation_status"`
		}
		if json.Unmarshal(raw, &jobs) != nil {
			return errors.New("invalid job history")
		}
		for _, job := range jobs {
			if job.ID == operation {
				if job.Status == "succeeded" {
					return nil
				}
				if job.Status == "failed" {
					return errors.New("operation failed; inspect project jobs")
				}
			}
		}
		select {
		case <-ctx.Done():
			return errors.New("operation wait timed out")
		case <-ticker.C:
		}
	}
}
func run(args []string, out io.Writer) error {
	if len(args) < 2 {
		return errors.New("usage: nbase projects list --org UUID | functions deploy --project UUID --name NAME --dir PATH [--wait] | migrations list/apply --project UUID [--dir PATH --wait] | jobs wait --project UUID --operation UUID")
	}
	flags := flag.NewFlagSet("nbase", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	project := flags.String("project", "", "project UUID")
	org := flags.String("org", "", "organization UUID")
	name := flags.String("name", "", "function name")
	dir := flags.String("dir", ".", "source directory")
	wait := flags.Bool("wait", false, "wait for completion")
	operation := flags.String("operation", "", "job UUID")
	if e := flags.Parse(args[2:]); e != nil || flags.NArg() != 0 {
		return errors.New("invalid command flags")
	}
	c, e := newClient()
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	var result json.RawMessage
	if args[0] == "projects" && args[1] == "list" {
		if !uuid.MatchString(*org) {
			return errors.New("--org UUID required")
		}
		result, e = c.call(ctx, "GET", "/v1/projects?organization_id="+url.QueryEscape(*org), nil)
	} else {
		if !uuid.MatchString(*project) {
			return errors.New("--project UUID required")
		}
		base := "/v1/projects/" + *project + "/supabase/"
		switch args[0] + " " + args[1] {
		case "functions deploy":
			if !regexp.MustCompile(`^[a-z][a-z0-9_-]{0,47}$`).MatchString(*name) {
				return errors.New("--name required")
			}
			files, readErr := readPackage(*dir)
			if readErr != nil {
				return readErr
			}
			result, e = c.call(ctx, "PUT", base+"functions/"+*name, map[string]any{"files": files})
		case "migrations list":
			result, e = c.call(ctx, "GET", base+"migrations", nil)
		case "migrations apply":
			items, readErr := readMigrations(*dir)
			if readErr != nil {
				return readErr
			}
			result, e = c.call(ctx, "POST", base+"migrations", map[string]any{"migrations": items})
		case "jobs wait":
			return c.wait(ctx, *project, *operation)
		default:
			return errors.New("unknown command")
		}
	}
	if e != nil {
		return e
	}
	if *wait {
		var job struct {
			ID string `json:"operation_id"`
		}
		if json.Unmarshal(result, &job) != nil || job.ID == "" {
			return errors.New("response has no asynchronous operation")
		}
		if e = c.wait(ctx, *project, job.ID); e != nil {
			return e
		}
	}
	var formatted bytes.Buffer
	if e = json.Indent(&formatted, result, "", "  "); e != nil {
		return e
	}
	_, e = fmt.Fprintln(out, formatted.String())
	return e
}
func main() {
	if e := run(os.Args[1:], os.Stdout); e != nil {
		fmt.Fprintln(os.Stderr, "nbase:", e)
		os.Exit(1)
	}
}

func versionBefore(a, b string) bool {
	a = strings.TrimLeft(a, "0")
	b = strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}
