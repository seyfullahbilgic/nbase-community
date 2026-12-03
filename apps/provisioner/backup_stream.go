package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type streamRunner func(context.Context, string, []string, io.Reader, io.Writer) error

func runDockerStream(ctx context.Context, dir string, args []string, in io.Reader, out io.Writer) error {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir = dir
	env, _ := readEnv(dir)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if _, override := env[key]; override || strings.HasPrefix(key, "COMPOSE_") || key == "DOCKER_HOST" || key == "DOCKER_CONTEXT" || key == "DOCKER_TLS" || key == "DOCKER_TLS_VERIFY" || key == "DOCKER_CERT_PATH" {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Stdin = in
	cmd.Stdout = out
	var stderr boundedOutput
	cmd.Stderr = &stderr
	if e := cmd.Run(); e != nil {
		return fmt.Errorf("Docker streaming operation failed")
	}
	return nil
}
func (p *provisioner) streamCompose(ctx context.Context, dir, id string, args []string, in io.Reader, out io.Writer) error {
	base := []string{"--host=unix:///var/run/docker.sock", "compose", "--env-file", filepath.Join(dir, ".env"), "--project-name", stackName(id), "--file", filepath.Join(dir, "compose.json")}
	run := p.stream
	if run == nil {
		run = runDockerStream
	}
	return run(ctx, dir, append(base, args...), in, out)
}
func (p *provisioner) streamNamedVolume(ctx context.Context, dir, id, backupID, volumeKind string, restore bool, in io.Reader, out io.Writer) error {
	if volumeKind != "db-data" && volumeKind != "storage-data" && volumeKind != "db-config" && volumeKind != "snippets" {
		return fmt.Errorf("invalid backup volume kind")
	}
	volume := stackName(id) + "_" + volumeKind
	raw, e := p.run(ctx, dir, "--host=unix:///var/run/docker.sock", "volume", "inspect", volume, "--format", "{{json .Labels}}")
	if e != nil {
		return fmt.Errorf("storage volume unavailable")
	}
	var labels map[string]string
	if json.Unmarshal(raw, &labels) != nil || labels["com.nbase.project"] != id || labels["com.docker.compose.project"] != stackName(id) {
		return fmt.Errorf("storage volume ownership check failed")
	}
	if _, e = p.run(ctx, dir, "--host=unix:///var/run/docker.sock", "image", "inspect", "busybox:1.36"); e != nil {
		if _, e = p.run(ctx, dir, "--host=unix:///var/run/docker.sock", "pull", "busybox:1.36"); e != nil {
			return fmt.Errorf("backup helper image unavailable")
		}
	}
	mount := "type=volume,src=" + volume + ",dst=/data"
	caps := []string{"--cap-add", "DAC_OVERRIDE"}
	command := []string{"tar", "-cf", "-", "-C", "/data", "."}
	if restore {
		caps = append(caps, "--cap-add", "CHOWN", "--cap-add", "FOWNER")
		command = []string{"sh", "-ec", "find /data -mindepth 1 -maxdepth 1 -exec rm -rf -- {} +; exec tar -xf - -C /data"}
	} else {
		mount += ",readonly"
	}
	name := stackName(id) + "-backup-" + strings.ReplaceAll(backupID, "-", "") + "-" + volumeKind
	args := []string{"--host=unix:///var/run/docker.sock", "run", "--rm", "--name", name, "--network", "none", "--memory", "256m", "--cpus", "1", "--pids-limit", "64", "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true", "--label", "com.nbase.project=" + id, "--label", "com.nbase.kind=backup-helper", "--mount", mount}
	args = append(args, caps...)
	if restore {
		args = append(args, "-i")
	}
	args = append(args, "busybox:1.36")
	args = append(args, command...)
	run := p.stream
	if run == nil {
		run = runDockerStream
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		p.run(cleanup, dir, "--host=unix:///var/run/docker.sock", "rm", "-f", name)
	}()
	return run(ctx, dir, args, in, out)
}
