package main

import (
	"context"
	"errors"
	"os"
	"testing"
)

func TestParse(t *testing.T) {
	for _, name := range []string{"docker", "podman"} {
		b, err := os.ReadFile("testdata/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		s, err := parse(string(b))
		if err != nil || s.State.Status != "exited" || *s.State.OOMKilled || *s.State.ExitCode != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, raw := range []string{"", "[]", "null", "[{}]", `[{"State":{"Status":"exited","ExitCode":0}}]`} {
		if _, err := parse(raw); err == nil {
			t.Error(raw)
		}
	}
}
func TestVerdict(t *testing.T) {
	for _, v := range []struct {
		mode       string
		exit       int
		oom, clean bool
		ms         int64
		want       int
	}{
		{"graceful", 0, false, true, 120, 0}, {"graceful", 0, false, false, 200, 1},
		{"delayed", 137, false, false, 3100, 0}, {"delayed", 137, true, false, 3100, 1},
		{"delayed", 137, false, false, 200, 1}, {"delayed", 137, false, true, 3000, 1},
		{"delayed", 0, false, false, 3000, 1}, {"unready", 0, false, true, 100, 0},
	} {
		o := Observations{Pong: v.mode != "unready", StopMS: v.ms, Events: []string{"TERM_RECEIVED"}, Snapshot: &Snapshot{State: State{Status: "exited", ExitCode: &v.exit, OOMKilled: &v.oom}}}
		if !o.Pong {
			o.ReadinessError = "deadline"
			o.ReadTimedOut = true
		}
		if v.clean {
			o.Events = append(o.Events, "EXIT_CLEAN")
		}
		if got, msg := verdict(v.mode, o); got != v.want {
			t.Errorf("%+v: %s", v, msg)
		}
	}
}

func TestUnreadyRejectsRefusedConnection(t *testing.T) {
	exit, oom := 0, false
	o := Observations{
		ReadinessError: "connection refused",
		Events:         []string{"TERM_RECEIVED", "EXIT_CLEAN"},
		Snapshot:       &Snapshot{State: State{Status: "exited", ExitCode: &exit, OOMKilled: &oom}},
	}
	if code, reason := verdict("unready", o); code != 1 {
		t.Fatal(reason)
	}
}

type broken struct {
	Engine
	removed string
}

func (*broken) Start(context.Context, string, string) (string, error) { return "own", nil }
func (*broken) Port(context.Context, string) (string, error)          { return "", errors.New("port failed") }
func (b *broken) Remove(c context.Context, id string) error {
	if c.Err() == nil {
		b.removed = id
	}
	return c.Err()
}
func TestCleanup(t *testing.T) {
	b := new(broken)
	c, cancel := context.WithCancel(context.Background())
	cancel()
	if check(c, b, new(Report)) == nil || b.removed != "own" {
		t.Fatal("cleanup failed")
	}
}
