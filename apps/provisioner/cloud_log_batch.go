package main

import (
	"context"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type collectedLog struct {
	Service   string    `json:"service"`
	Timestamp time.Time `json:"timestamp"`
	Severity  string    `json:"severity"`
	Message   string    `json:"message"`
}

var sensitiveLogToken = regexp.MustCompile(`(?i)(bearer\s+[^\s"'<>]+|\bnp_[a-f0-9]{64}\b|eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+)`)

func parseCollectedLogs(service, raw string, budget *int) []collectedLog {
	out := []collectedLog{}
	for _, line := range strings.Split(raw, "\n") {
		stamp, message, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		at, e := time.Parse(time.RFC3339Nano, stamp)
		if e != nil {
			continue
		}
		message = strings.TrimSpace(message)
		message = sensitiveLogToken.ReplaceAllString(message, "[redacted token]")
		if len(message) > 2048 {
			message = message[:2048] + "…"
		}
		message = strings.ToValidUTF8(message, "�")
		if message == "" || len(message) > *budget {
			continue
		}
		*budget -= len(message)
		lower := strings.ToLower(message)
		severity := "info"
		switch {
		case strings.Contains(lower, "error") || strings.Contains(lower, "fatal") || strings.Contains(lower, "panic"):
			severity = "error"
		case strings.Contains(lower, "warn"):
			severity = "warning"
		case strings.Contains(lower, "debug"):
			severity = "debug"
		}
		out = append(out, collectedLog{service, at, severity, message})
	}
	return out
}
func (p *provisioner) cloudLogBatch(w http.ResponseWriter, r *http.Request, id string) {
	since := time.Now().Add(-2 * time.Minute)
	if raw := r.URL.Query().Get("since"); raw != "" {
		at, e := time.Parse(time.RFC3339Nano, raw)
		if e != nil || at.Before(time.Now().Add(-7*24*time.Hour)) || at.After(time.Now().Add(time.Minute)) {
			fail(w, 400, "invalid log time window")
			return
		}
		since = at
	}
	ctx, cancel := context.WithTimeout(r.Context(), 24*time.Second)
	defer cancel()
	dir := filepath.Join(p.root, id)
	services, e := p.inspect(ctx, dir, id)
	if e != nil {
		fail(w, 503, "project logs unavailable")
		return
	}
	out := []collectedLog{}
	budget := 100000
	unavailable := []string{}
	for _, service := range services {
		if !cloudServices[service.Service] {
			continue
		}
		raw, e := p.run(ctx, dir, "--host=unix:///var/run/docker.sock", "logs", "--timestamps", "--since", since.UTC().Format(time.RFC3339Nano), "--tail", "100", stackName(id)+"-"+service.Service+"-1")
		if e != nil {
			unavailable = append(unavailable, service.Service)
			continue
		}
		out = append(out, parseCollectedLogs(service.Service, string(raw), &budget)...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Timestamp.Before(out[j].Timestamp) })
	writeJSON(w, 200, map[string]any{"entries": out, "unavailable_services": unavailable, "bounded": true})
}
