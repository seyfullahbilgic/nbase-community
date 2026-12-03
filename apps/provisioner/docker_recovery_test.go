package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestFailedDeploymentIsNotPaused(t *testing.T) {
	for _, services := range [][]serviceState{nil, {{Service: "db", State: "exited", ExitCode: 0}}, {{Service: "db", State: "running", Health: "healthy"}}} {
		if got := reconcileStatus("failed", services); got != "failed" {
			t.Fatalf("failed deployment with %v became %s", services, got)
		}
	}
	p := testProvisioner(t)
	dir := filepath.Join(p.root, fixtureID)
	if err := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15431}); err != nil {
		t.Fatal(err)
	}
	state, _ := readState(dir)
	state.Status, state.OperationStatus, state.Message = "failed", "failed", "image extraction failed"
	if err := saveState(dir, state); err != nil {
		t.Fatal(err)
	}
	// Exercise the status HTTP path as well as the reconciliation helper.
	req := httptest.NewRequest("GET", "/v1/stacks/"+fixtureID+"/status", nil)
	req.Header.Set("X-Provisioner-Token", p.token)
	w := httptest.NewRecorder()
	p.handler().ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"failed"`) || !strings.Contains(w.Body.String(), state.Message) {
		t.Fatalf("failed deployment was hidden: %s", w.Body.String())
	}
}

func TestMetaHealthAllowsCPUThrottledStartup(t *testing.T) {
	p := testProvisioner(t)
	dir := filepath.Join(p.root, fixtureID)
	if err := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15431}); err != nil {
		t.Fatal(err)
	}
	raw, err := renderStack(dir, fixtureID, mustEnv(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	services := raw["services"].(map[string]any)
	meta := services["meta"].(map[string]any)
	health := meta["healthcheck"].(map[string]any)
	command := health["test"].([]string)
	if health["interval"] != "30s" || health["start_interval"] != "30s" || health["start_period"] != "90s" || health["timeout"] != "15s" || command[0] != "CMD" || !strings.Contains(command[3], "r.statusCode===200?0:1") || !strings.Contains(command[3], "/health") {
		t.Fatal("meta lost bounded real HTTP health probe or startup budget")
	}
}

func healthyServiceJSON() []byte {
	rows := []map[string]any{}
	for _, service := range []string{"studio", "api-gw", "auth", "rest", "realtime", "storage", "imgproxy", "meta", "functions", "db", "supavisor"} {
		rows = append(rows, map[string]any{"Service": service, "State": "running", "Health": "healthy", "ExitCode": 0})
	}
	raw, _ := json.Marshal(rows)
	return raw
}

func TestImageExtractionRecovery(t *testing.T) {
	for _, tc := range []struct {
		name, output          string
		repeatFailure, cancel bool
		wantCalls             int
		wantStatus            string
	}{
		{"snapshot recovers", "failed to extract layer: failed to Lchown: no such file or directory", false, false, 2, "ready"},
		{"retry bounded", "failed to extract layer: snapshot not found", true, false, 2, "failed"},
		{"disk full", "failed to extract layer: no space left on device", true, false, 1, "failed"},
		{"registry denied", "pull access denied", true, false, 1, "failed"},
		{"cancelled", "failed to extract layer: snapshot not found", true, true, 1, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testProvisioner(t)
			dir := filepath.Join(p.root, fixtureID)
			if err := p.prepare(dir, fixtureID, stackInput{HTTPPort: 15431}); err != nil {
				t.Fatal(err)
			}
			before, _ := readEnv(dir)
			state, _ := readState(dir)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			p.run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
				joined := " " + strings.Join(args, " ") + " "
				if strings.Contains(joined, " up ") {
					calls++
					if calls == 2 && !strings.Contains(joined, " --parallel 1 up ") {
						t.Fatal("recovery pull was not serialized")
					}
					if tc.cancel {
						cancel()
					}
					if calls == 1 || tc.repeatFailure {
						return []byte(tc.output), errors.New("exit status 1")
					}
				}
				if strings.Contains(joined, " ps ") {
					return healthyServiceJSON(), nil
				}
				return nil, nil
			}
			p.operate(ctx, dir, fixtureID, "deploy", state)
			result, err := readState(dir)
			if err != nil || calls != tc.wantCalls || result.Status != tc.wantStatus {
				t.Fatalf("calls=%d state=%s error=%v", calls, result.Status, err)
			}
			after, _ := readEnv(dir)
			if before["POSTGRES_PASSWORD"] != after["POSTGRES_PASSWORD"] {
				t.Fatal("recovery changed credentials")
			}
		})
	}
}
