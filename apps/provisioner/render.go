package main

import (
	"fmt"
	"path/filepath"
	"strings"
)

func renderStack(dir, id string, env map[string]string) (map[string]any, error) {
	version := upstreamCommit
	if state, e := readState(dir); e == nil && state.Upstream != "" {
		version = state.Upstream
	}
	return renderStackRelease(dir, id, env, version)
}
func renderStackRelease(dir, id string, env map[string]string, version string) (map[string]any, error) {
	out, e := releaseCompose(version)
	if e != nil {
		return nil, e
	}

	delete(out, "name")
	services := out["services"].(map[string]any)
	volumes := out["volumes"].(map[string]any)
	for _, name := range []string{"db-data", "storage-data", "snippets"} {
		volumes[name] = map[string]any{}
	}
	for name, value := range services {
		service := value.(map[string]any)
		delete(service, "container_name")
		delete(service, "ports")
		service["labels"] = map[string]string{"com.nbase.managed": "true", "com.nbase.project": id, "com.nbase.kind": "supabase", "com.nbase.upstream": version}
		service["networks"] = map[string]any{"project": map[string]any{}}
		service["security_opt"] = []string{"no-new-privileges:true"}
		service["pids_limit"] = 512
		if name == "meta" {
			// The smallest plan gives meta 80 millicores. Frequent cold Node/fetch
			// probes can exhaust that CPU budget before the server finishes booting.
			service["healthcheck"] = map[string]any{
				"test":     []string{"CMD", "node", "-e", "require('http').get('http://127.0.0.1:8080/health',r=>{r.resume();process.exit(r.statusCode===200?0:1)}).on('error',()=>process.exit(1)).setTimeout(10000,function(){this.destroy();process.exit(1)})"},
				"interval": "30s", "start_interval": "30s", "timeout": "15s", "start_period": "90s", "retries": 5,
			}
		}
		if name == "realtime" {
			service["hostname"] = "realtime-dev.supabase-realtime"
			service["networks"] = map[string]any{"project": map[string]any{"aliases": []string{"realtime-dev.supabase-realtime"}}}
		}
		if name == "api-gw" {
			service["ports"] = []any{map[string]any{"target": 8000, "published": env["NBASE_HTTP_PORT"], "host_ip": "127.0.0.1", "protocol": "tcp"}}
			service["networks"] = map[string]any{"project": map[string]any{"aliases": []string{"api-gw", "envoy", "kong"}}, "ingress": map[string]any{}}
		}
		if name == "studio" {
			service["environment"].(map[string]any)["NEXT_TELEMETRY_DISABLED"] = "1"
		}
		if mounts, ok := service["volumes"].([]any); ok {
			result := []any{}
			seen := map[string]bool{}
			for _, mount := range mounts {
				str, ok := mount.(string)
				if !ok {
					return nil, fmt.Errorf("unexpected upstream mount")
				}
				parts := strings.Split(str, ":")
				if len(parts) < 2 {
					return nil, fmt.Errorf("invalid mount")
				}
				source, target := parts[0], parts[1]
				if seen[target] {
					continue
				}
				seen[target] = true
				spec := map[string]any{"type": "volume", "source": source, "target": target}
				if strings.HasPrefix(source, "./volumes/") {
					switch source {
					case "./volumes/db/data":
						spec["source"] = "db-data"
					case "./volumes/storage":
						spec["source"] = "storage-data"
					case "./volumes/snippets":
						spec["source"] = "snippets"
					default:
						spec["type"] = "bind"
						spec["source"] = filepath.Join(dir, "assets", strings.TrimPrefix(source, "./"))
						spec["bind"] = map[string]any{"create_host_path": false}
						spec["read_only"] = true
					}
				}
				if len(parts) > 2 && strings.Contains(parts[2], "ro") {
					spec["read_only"] = true
				}
				result = append(result, spec)
			}
			service["volumes"] = result
		}
	}
	out["networks"] = map[string]any{"project": map[string]any{"internal": true, "labels": map[string]string{"com.nbase.project": id, "com.nbase.kind": "supabase"}}, "ingress": map[string]any{"labels": map[string]string{"com.nbase.project": id, "com.nbase.kind": "supabase-ingress"}}}
	for k, v := range volumes {
		if v == nil {
			v = map[string]any{}
			volumes[k] = v
		}
		v.(map[string]any)["labels"] = map[string]string{"com.nbase.project": id, "com.nbase.kind": "supabase"}
	}
	return out, nil
}
