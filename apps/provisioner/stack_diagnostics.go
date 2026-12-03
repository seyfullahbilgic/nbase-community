package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Look for owned resources before creating ANY new credentials. A changed bind
// mount must never silently attach new passwords to an existing database volume.
func (p *provisioner) ownedResources(ctx context.Context, id string) (bool, error) {
	for _, args := range [][]string{
		{"--host=unix:///var/run/docker.sock", "ps", "--all", "--filter", "label=com.nbase.project=" + id, "--format", "{{json .ID}}"},
		{"--host=unix:///var/run/docker.sock", "volume", "ls", "--filter", "label=com.nbase.project=" + id, "--format", "{{json .Name}}"},
	} {
		raw, e := p.run(ctx, p.root, args...)
		if e != nil {
			return false, e
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		for {
			var value any
			e = decoder.Decode(&value)
			if e == io.EOF {
				break
			}
			if e != nil {
				return false, e
			}
			if name, ok := value.(string); ok && name != "" {
				return true, nil
			}
			if empty, ok := value.([]any); !ok || len(empty) != 0 {
				return false, errors.New("invalid resource inventory")
			}
		}
	}
	return false, nil
}
func stackProblem(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "error": message})
}
func (p *provisioner) missingStack(w http.ResponseWriter, r *http.Request, id string, readErr error) {
	if !os.IsNotExist(readErr) {
		stackProblem(w, 503, "state_unreadable", "Proje state kaydı okunamıyor. State bind mount ve dosya izinlerini kontrol edin; projeyi yeniden oluşturmayın.")
		return
	}
	if _, e := readEnv(filepath.Join(p.root, id)); e == nil {
		stackProblem(w, 409, "metadata_repairable", "Proje kimlik bilgileri mevcut fakat state kaydı eksik. Mevcut projede Deploy işlemini tekrar çalıştırın; anahtarlar korunarak metadata onarılır.")
		return
	} else if !os.IsNotExist(e) {
		stackProblem(w, 503, "state_unreadable", "Proje kimlik bilgileri okunamıyor; state mount ve izinlerini kontrol edin.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	owned, e := p.ownedResources(ctx, id)
	if e != nil {
		stackProblem(w, 503, "inventory_unavailable", "Docker kaynak envanteri okunamıyor; provisioner ve Docker erişimini kontrol edin.")
		return
	}
	if owned {
		stackProblem(w, 409, "state_missing", "Docker proje kaynakları mevcut fakat state/anahtar dosyaları bulunamıyor. Eski NBASE_STACK_STATE_ROOT bind mount'unu geri bağlayın; yeni proje/anahtar oluşturmayın.")
		return
	}
	stackProblem(w, 404, "not_deployed", "Bu proje henüz deploy edilmemiş veya state dizini taşınmış. Yeni projeyse Projeyi kur düğmesini kullanın; daha önce çalışıyorsa eski state mount'unu kontrol edin.")
}

func repairStackMetadata(dir, id string, env map[string]string) error {
	path := filepath.Join(dir, "compose.json")
	if e := noSymlinks(path); e != nil {
		return e
	}
	info, e := os.Stat(path)
	if e != nil || info.Size() > 4<<20 {
		return errors.New("invalid compose metadata; recovery required")
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	var compose struct {
		Services map[string]struct {
			Labels map[string]string `json:"labels"`
		} `json:"services"`
	}
	if json.Unmarshal(raw, &compose) != nil || len(compose.Services) != 11 {
		return errors.New("invalid compose metadata; recovery required")
	}
	version := ""
	for _, service := range compose.Services {
		labels := service.Labels
		if labels["com.nbase.project"] != id || labels["com.nbase.managed"] != "true" || labels["com.nbase.upstream"] == "" {
			return errors.New("compose ownership mismatch; recovery required")
		}
		if version == "" {
			version = labels["com.nbase.upstream"]
		} else if version != labels["com.nbase.upstream"] {
			return errors.New("mixed compose releases; recovery required")
		}
	}
	if _, e = loadRelease(version); e != nil {
		return errors.New("compose release is not trusted; recovery required")
	}
	return saveState(dir, stackState{ProjectID: id, Status: "created", Upstream: version, Endpoint: env["SUPABASE_PUBLIC_URL"]})
}
