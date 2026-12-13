package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

type Engine interface {
	Start(context.Context, string, string) (string, error)
	Port(context.Context, string) (string, error)
	Stop(context.Context, string) error
	Inspect(context.Context, string) (string, error)
	Logs(context.Context, string) (string, error)
	Remove(context.Context, string) error
}
type cli string

func (e cli) run(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, string(e), args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("%s %s: %w %s", e, args[0], err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}
func (e cli) Start(c context.Context, img, mode string) (string, error) {
	id, err := e.run(c, "run", "--pull=never", "-d", "-p", "127.0.0.1::8080", img, mode)
	if err == nil && !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(id) {
		return "", fmt.Errorf("%s run: invalid container ID", e)
	}
	return id, err
}
func (e cli) Port(c context.Context, id string) (string, error) {
	addr, err := e.run(c, "port", id, "8080/tcp")
	if err == nil && !regexp.MustCompile("^127[.]0[.]0[.]1:[0-9]+$").MatchString(addr) {
		return "", fmt.Errorf("%s port: unexpected binding %q", e, addr)
	}
	return addr, err
}

const timeout = 3 * time.Second

func (e cli) Stop(c context.Context, id string) error {
	_, err := e.run(c, "stop", "-t", fmt.Sprint(int(timeout/time.Second)), id)
	return err
}
func (e cli) Inspect(c context.Context, id string) (string, error) {
	return e.run(c, "container", "inspect", id)
}
func (e cli) Logs(c context.Context, id string) (string, error) {
	return e.run(c, "logs", "--tail", "30", id)
}
func (e cli) Remove(c context.Context, id string) error {
	_, err := e.run(c, "rm", "-f", id)
	return err
}

type State struct {
	Status     string
	ExitCode   *int
	OOMKilled  *bool
	Error      string
	FinishedAt string
}
type Snapshot struct {
	Image string
	State State
}

func parse(raw string) (Snapshot, error) {
	var a []Snapshot
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		return Snapshot{}, err
	}
	if len(a) != 1 || a[0].State.ExitCode == nil || a[0].State.OOMKilled == nil || a[0].State.Status == "" {
		return Snapshot{}, fmt.Errorf("incomplete inspect state")
	}
	return a[0], nil
}
func (e cli) metadata(c context.Context) (string, string, error) {
	version, err := e.run(c, "version")
	if err != nil {
		return "", "", err
	}
	format := "{{json .SecurityOptions}}"
	if e == "podman" {
		format = "{{.Host.Security.Rootless}}"
	}
	v, err := e.run(c, "info", "--format", format)
	if err != nil {
		return version, "", err
	}
	if e == "podman" && v != "true" && v != "false" {
		return version, "", fmt.Errorf("podman info: unknown rootless mode")
	}
	if v == "true" || strings.Contains(v, "rootless") {
		return version, "rootless", nil
	}
	return version, "rootful", nil
}
