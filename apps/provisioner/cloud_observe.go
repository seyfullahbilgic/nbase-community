package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var cloudServices = map[string]bool{"db": true, "studio": true, "realtime": true, "storage": true, "functions": true, "supavisor": true, "rest": true, "meta": true, "imgproxy": true, "api-gw": true, "auth": true}

func (p *provisioner) cloudLogs(w http.ResponseWriter, r *http.Request, id string) {
	service := r.URL.Query().Get("service")
	if !cloudServices[service] {
		fail(w, 400, "valid service name required")
		return
	}
	tail := 100
	if raw := r.URL.Query().Get("tail"); raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil || n < 1 || n > 500 {
			fail(w, 400, "tail must be 1-500")
			return
		}
		tail = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	out, e := p.compose(ctx, filepath.Join(p.root, id), id, "logs", "--no-color", "--tail", strconv.Itoa(tail), service)
	if e != nil {
		fail(w, 503, "logs unavailable")
		return
	}
	writeJSON(w, 200, map[string]string{"service": service, "logs": string(out)})
}
func parseMemory(raw string) (int64, error) {
	raw = strings.TrimSpace(strings.Split(raw, "/")[0])
	units := []struct {
		suffix string
		scale  float64
	}{{"GiB", 1073741824}, {"MiB", 1048576}, {"KiB", 1024}, {"GB", 1e9}, {"MB", 1e6}, {"kB", 1000}, {"B", 1}}
	for _, u := range units {
		if strings.HasSuffix(raw, u.suffix) {
			n, e := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(raw, u.suffix)), 64)
			if e != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > 1e15 {
				return 0, fmt.Errorf("invalid memory measurement")
			}
			return int64(n * u.scale), nil
		}
	}
	return 0, fmt.Errorf("unknown memory unit")
}
func (p *provisioner) cloudMetrics(w http.ResponseWriter, r *http.Request, id string) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	dir := filepath.Join(p.root, id)
	services, e := p.inspect(ctx, dir, id)
	if e != nil {
		fail(w, 503, "metrics unavailable")
		return
	}
	names := []string{}
	for _, s := range services {
		if s.State == "running" && cloudServices[s.Service] {
			names = append(names, stackName(id)+"-"+s.Service+"-1")
		}
	}
	if len(names) == 0 {
		writeJSON(w, 200, map[string]any{"cpu_percent": 0, "memory_bytes": 0, "storage_bytes": 0, "sampled_at": time.Now().UTC()})
		return
	}
	args := []string{"--host=unix:///var/run/docker.sock", "stats", "--no-stream", "--format", "{{json .}}"}
	args = append(args, names...)
	raw, e := p.run(ctx, dir, args...)
	if e != nil {
		fail(w, 503, "Docker stats unavailable")
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	cpu := 0.0
	var memory int64
	for {
		var row struct {
			CPUPerc  string
			MemUsage string
		}
		e = decoder.Decode(&row)
		if e == io.EOF {
			break
		}
		if e != nil {
			fail(w, 502, "invalid stats response")
			return
		}
		n, e := strconv.ParseFloat(strings.TrimSuffix(row.CPUPerc, "%"), 64)
		if e != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
			fail(w, 502, "invalid CPU measurement")
			return
		}
		m, e := parseMemory(row.MemUsage)
		if e != nil {
			fail(w, 502, "invalid memory measurement")
			return
		}
		cpu += n
		memory += m
	}
	var storage int64
	if out, e := p.compose(ctx, dir, id, "exec", "-T", "db", "psql", "-U", "postgres", "-d", "postgres", "-At", "-c", "SELECT pg_database_size(current_database())"); e == nil {
		storage, _ = strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	}
	if out, e := p.compose(ctx, dir, id, "exec", "-T", "storage", "du", "-sk", "/var/lib/storage"); e == nil {
		fields := strings.Fields(string(out))
		if len(fields) > 0 {
			n, _ := strconv.ParseInt(fields[0], 10, 64)
			storage += n * 1024
		}
	}
	writeJSON(w, 200, map[string]any{"cpu_percent": cpu, "memory_bytes": memory, "storage_bytes": storage, "sampled_at": time.Now().UTC(), "services": services})
}
