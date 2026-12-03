package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type commandRunner func(context.Context, string, ...string) ([]byte, error)
type boundedOutput struct{ bytes.Buffer }

func (b *boundedOutput) Write(p []byte) (int, error) {
	n := len(p)
	if n >= 65536 {
		b.Reset()
		b.Buffer.Write(p[n-65536:])
		return n, nil
	}
	if overflow := b.Len() + n - 65536; overflow > 0 {
		b.Next(overflow)
	}
	b.Buffer.Write(p)
	return n, nil
}

func stackName(id string) string { return "nbase-supa-" + strings.ReplaceAll(id, "-", "") }
func runDocker(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir = dir
	config, _ := readEnv(dir)
	if config == nil {
		config = map[string]string{}
	}
	if c, e := readCloudConfiguration(dir); e == nil {
		for k, v := range configurationSecrets(c) {
			config[k] = v
		}
	}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if _, overrides := config[key]; overrides || strings.HasPrefix(key, "COMPOSE_") || key == "DOCKER_HOST" || key == "DOCKER_CONTEXT" || key == "DOCKER_TLS" || key == "DOCKER_TLS_VERIFY" || key == "DOCKER_CERT_PATH" {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, "COMPOSE_PARALLEL_LIMIT=2")
	var output boundedOutput
	cmd.Stdout = &output
	cmd.Stderr = &output
	e := cmd.Run()
	text := output.String()
	redact := e != nil
	for _, arg := range args {
		if arg == "logs" {
			redact = true
		}
	}
	if redact {
		text = redactDiagnostic(text, config)
	}
	return []byte(text), e
}
func (p *provisioner) compose(ctx context.Context, dir, id string, args ...string) ([]byte, error) {
	base := []string{"--host=unix:///var/run/docker.sock", "compose", "--env-file", filepath.Join(dir, ".env"), "--project-name", stackName(id), "--file", filepath.Join(dir, "compose.json")}
	return p.run(ctx, dir, append(base, args...)...)
}
func (p *provisioner) inspect(ctx context.Context, dir, id string) ([]serviceState, error) {
	raw, e := p.compose(ctx, dir, id, "ps", "--all", "--format", "json")
	if e != nil {
		return nil, e
	}
	type item struct {
		Service, State, Health string
		ExitCode               int
	}
	var rows []item
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) {
		if e = json.Unmarshal(raw, &rows); e != nil {
			return nil, e
		}
	} else {
		dec := json.NewDecoder(bytes.NewReader(raw))
		for {
			var row item
			e = dec.Decode(&row)
			if e == io.EOF {
				break
			}
			if e != nil {
				return nil, e
			}
			rows = append(rows, row)
		}
	}
	result := []serviceState{}
	for _, r := range rows {
		result = append(result, serviceState{r.Service, r.State, r.Health, r.ExitCode})
	}
	return result, nil
}
func reconcileStatus(saved string, services []serviceState) string {
	expected := map[string]bool{"studio": true, "api-gw": true, "auth": true, "rest": true, "realtime": true, "storage": true, "imgproxy": true, "meta": true, "functions": true, "db": true, "supavisor": true}
	if len(services) == 0 {
		if saved == "provisioning" || saved == "failed" {
			return saved
		}
		return "stopped"
	}
	allRunning, allStopped := true, true
	seen := map[string]bool{}
	for _, s := range services {
		if !expected[s.Service] || seen[s.Service] {
			allRunning = false
		}
		seen[s.Service] = true
		if s.State != "running" || (s.Health != "healthy" && !(s.Service == "meta" && s.Health == "")) {
			allRunning = false
		}
		if s.State == "running" || s.State == "restarting" {
			allStopped = false
		}
		if s.State == "exited" && s.ExitCode != 0 || s.Health == "unhealthy" {
			return "failed"
		}
	}
	if allRunning && len(seen) == len(expected) {
		return "ready"
	}
	if saved == "provisioning" {
		return "provisioning"
	}
	if saved == "failed" {
		return "failed"
	}
	if allStopped {
		return "stopped"
	}
	return "degraded"
}

func (p *provisioner) operate(ctx context.Context, dir, id, action string, state stackState) {
	args := []string{"up", "--detach", "--wait", "--wait-timeout", "240", "--pull", "missing"}
	if action == "stop" {
		args = []string{"stop", "--timeout", "20"}
	}
	if action == "restart" {
		if _, e := p.compose(ctx, dir, id, "stop", "--timeout", "20"); e != nil {
			state.Status = "failed"
			state.Message = "stack stop failed"
			state.OperationStatus = "failed"
			saveState(dir, state)
			return
		}
	}
	if _, e := p.compose(ctx, dir, id, "config", "--quiet"); e != nil {
		state.Status = "failed"
		state.Message = "compose validation failed"
		state.OperationStatus = "failed"
		saveState(dir, state)
		return
	}
	output, e := p.compose(ctx, dir, id, args...)
	// A concurrent host image prune can invalidate containerd's extraction lease.
	// Retry this specific transient failure once, without deleting images or data.
	// Serialize the retry to reduce pressure while recovering incomplete layers.
	if e != nil && action != "stop" && ctx.Err() == nil && transientImageExtractionFailure(string(output)) {
		output, e = p.compose(ctx, dir, id, append([]string{"--parallel", "1"}, args...)...)
	}
	if secrets, err := readEnv(dir); err == nil {
		output = []byte(redactDiagnostic(string(output), secrets))
	}
	if e != nil {
		state.Status = "failed"
		lines := strings.Split(strings.TrimSpace(string(output)), "\n")
		if len(lines) > 12 {
			lines = lines[len(lines)-12:]
		}
		state.Message = "compose operation failed: " + strings.Join(lines, "\n")
		if len(state.Message) > 4000 {
			state.Message = state.Message[:4000]
		}
	} else if action == "stop" {
		state.Status = "stopped"
	} else {
		state.Status = "ready"
		state.Message = ""
	}
	inspectCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if services, e := p.inspect(inspectCtx, dir, id); e == nil {
		state.Services = services
		if state.Status != "failed" {
			state.Status = reconcileStatus(state.Status, services)
		}
	}
	if state.Status == "ready" {
		if e := p.edgeMaintenance(ctx, id, false); e != nil {
			state.Message = "project ready; edge maintenance could not be cleared"
		}
	}
	if state.Status == "failed" {
		state.OperationStatus = "failed"
	} else {
		state.OperationStatus = "succeeded"
	}
	if e = saveState(dir, state); e != nil {
		fmt.Fprintln(os.Stderr, "stack state persistence failed for project", id)
	}
}

func transientImageExtractionFailure(output string) bool {
	text := strings.ToLower(output)
	return strings.Contains(text, "failed to extract layer") &&
		(strings.Contains(text, "no such file or directory") ||
			strings.Contains(text, "snapshot") && strings.Contains(text, "not found"))
}

func redactDiagnostic(text string, config map[string]string) string {
	values := make([]string, 0, len(config))
	for key, value := range config {
		key = strings.ToUpper(key)
		sensitive := strings.Contains(key, "PASSWORD") || strings.Contains(key, "SECRET") || strings.Contains(key, "KEY") || strings.Contains(key, "TOKEN") || strings.HasPrefix(key, "SMS_") || strings.HasPrefix(key, "HOOK_")
		if sensitive && value != "" {
			values = append(values, value)
		}
	}
	// Match overlapping credentials in full, without replacing inside the marker.
	sort.Slice(values, func(i, j int) bool {
		if len(values[i]) == len(values[j]) {
			return values[i] < values[j]
		}
		return len(values[i]) > len(values[j])
	})
	pairs := make([]string, 0, 2*len(values))
	for _, value := range values {
		pairs = append(pairs, value, "[redacted]")
	}
	return strings.NewReplacer(pairs...).Replace(text)
}
