package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
)

func saveOperation(dir string, state stackState) {
	if !projectID.MatchString(state.OperationID) || state.OperationStatus == "running" {
		return
	}
	root := filepath.Join(dir, "jobs")
	if noSymlinks(root) != nil {
		return
	}
	if os.MkdirAll(root, 0700) != nil {
		return
	}
	atomicJSON(filepath.Join(root, state.OperationID+".json"), state)
}
func (p *provisioner) jobHistory(w http.ResponseWriter, r *http.Request, id string) {
	root := filepath.Join(p.root, id, "jobs")
	if noSymlinks(root) != nil {
		fail(w, 409, "unsafe history path")
		return
	}
	entries, e := os.ReadDir(root)
	if e != nil {
		writeJSON(w, 200, []stackState{})
		return
	}
	items := []stackState{}
	for _, entry := range entries {
		filename := filepath.Join(root, entry.Name())
		if noSymlinks(filename) != nil {
			continue
		}
		raw, e := os.ReadFile(filename)
		if e != nil {
			continue
		}
		var state stackState
		if json.Unmarshal(raw, &state) == nil && state.ProjectID == id {
			items = append(items, state)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Updated.After(items[j].Updated) })
	if len(items) > 200 {
		items = items[:200]
	}
	writeJSON(w, 200, items)
}
