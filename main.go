package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

type Observations struct {
	ContainerID, Address string
	Pong                 bool
	ReadTimedOut         bool
	ReadinessError       string
	StopMS               int64
	Snapshot             *Snapshot
	Events               []string
}
type Report struct {
	Started                                                time.Time
	Engine, Version, Mode, Platform, Image, Case, Expected string
	TimeoutMS                                              int64
	Observed                                               Observations
	Verdict, Reason                                        string
}

var expected = map[string]string{
	"graceful": "PONG, TERM_RECEIVED, EXIT_CLEAN, exit 0, no OOM",
	"delayed":  "PONG, TERM_RECEIVED without EXIT_CLEAN, exit 137 near timeout, no OOM",
	"unready":  "PONG deadline expires while service stays alive, then clean stop",
}

func verdict(mode string, o Observations) (int, string) {
	if o.Snapshot == nil {
		return 2, "missing inspect"
	}
	s := o.Snapshot.State
	if s.ExitCode == nil || s.OOMKilled == nil {
		return 2, "missing exit or OOM data"
	}
	if *s.OOMKilled {
		return 1, "OOM reported"
	}
	if s.Status != "exited" || s.Error != "" {
		return 1, "unexpected container state"
	}
	if !o.Pong && mode != "unready" {
		return 1, "readiness: " + o.ReadinessError
	}
	if mode == "unready" && (o.Pong || !o.ReadTimedOut) {
		return 1, "expected a silent TCP connection after PING"
	}
	term, clean := -1, -1
	for i, v := range o.Events {
		switch v {
		case "TERM_RECEIVED":
			term = i
		case "EXIT_CLEAN":
			clean = i
		}
	}
	if term < 0 {
		return 1, "no TERM_RECEIVED"
	}
	if mode == "delayed" {
		if clean < 0 && *s.ExitCode == 137 && o.StopMS >= timeout.Milliseconds()-500 && o.StopMS <= timeout.Milliseconds()+2000 {
			return 0, "consistent with forced stop at timeout"
		}
		return 1, "exit, events or duration differ from delayed expectation"
	}
	if clean > term && *s.ExitCode == 0 {
		return 0, "clean shutdown observed"
	}
	return 1, "expected clean exit after TERM_RECEIVED"
}
func ping(ctx context.Context, addr string) (net.Conn, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	var last error
	silent := false
	for ctx.Err() == nil {
		conn, err := (&net.Dialer{Timeout: 400 * time.Millisecond}).DialContext(ctx, "tcp4", addr)
		if err == nil {
			end := time.Now().Add(500 * time.Millisecond)
			if end.After(deadline) {
				end = deadline
			}
			conn.SetDeadline(end)
			var b [5]byte
			if _, err = io.WriteString(conn, "PING\n"); err == nil {
				var n int
				n, err = io.ReadFull(conn, b[:])
				if n > 0 && (err != nil || string(b[:]) != "PONG\n") {
					conn.Close()
					return nil, false, fmt.Errorf("unexpected response %q", b[:n])
				}
				if n == 0 && errors.Is(err, os.ErrDeadlineExceeded) {
					silent = true
				}
			}
			if err == nil && string(b[:]) == "PONG\n" {
				conn.SetDeadline(time.Time{})
				return conn, false, nil
			}
			conn.Close()
		}
		last = err
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
	return nil, silent, fmt.Errorf("%w waiting for PONG: %v", ctx.Err(), last)
}
func check(ctx context.Context, e Engine, r *Report) (err error) {
	o := &r.Observed
	o.ContainerID, err = e.Start(ctx, r.Image, r.Case)
	if err != nil {
		return err
	}
	id := o.ContainerID
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		err = errors.Join(err, e.Remove(c, id))
	}()
	o.Address, err = e.Port(ctx, id)
	if err != nil {
		return err
	}
	conn, silent, readyErr := ping(ctx, o.Address)
	o.ReadTimedOut = silent
	if readyErr != nil {
		o.ReadinessError = readyErr.Error()
	} else {
		o.Pong = true
		defer conn.Close()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	t := time.Now()
	stopErr := e.Stop(ctx, id)
	o.StopMS = time.Since(t).Milliseconds()
	raw, inspectErr := e.Inspect(ctx, id)
	if inspectErr == nil {
		snap, x := parse(raw)
		if x != nil {
			inspectErr = fmt.Errorf("%s inspect: %w", r.Engine, x)
		} else {
			o.Snapshot = &snap
		}
	}
	logs, logErr := e.Logs(ctx, id)
	if logs != "" {
		o.Events = strings.Split(strings.ReplaceAll(logs, "\r\n", "\n"), "\n")
	}
	return errors.Join(stopErr, inspectErr, logErr)
}
func run() int {
	if len(os.Args) < 2 || os.Args[1] != "check" {
		fmt.Fprintln(os.Stderr, "dockcheck check --engine docker|podman --case graceful|delayed|unready")
		return 2
	}
	f := flag.NewFlagSet("check", flag.ContinueOnError)
	r := Report{Started: time.Now().UTC(), TimeoutMS: timeout.Milliseconds(), Platform: runtime.GOOS + "/" + runtime.GOARCH}
	f.StringVar(&r.Engine, "engine", "docker", "docker or podman")
	f.StringVar(&r.Case, "case", "graceful", "graceful, delayed or unready")
	f.StringVar(&r.Image, "image", "localhost/dockcheck:dev", "local image")
	dir := f.String("out", "reports", "report directory")
	if err := f.Parse(os.Args[2:]); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	r.Expected = expected[r.Case]
	if f.NArg() != 0 || r.Expected == "" || (r.Engine != "docker" && r.Engine != "podman") || r.Image == "" || strings.HasPrefix(r.Image, "-") {
		f.Usage()
		return 2
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	e := cli(r.Engine)
	var err error
	r.Version, r.Mode, err = e.metadata(ctx)
	if err == nil {
		err = check(ctx, e, &r)
	}
	code := 2
	if err != nil {
		r.Reason = err.Error()
	} else {
		code, r.Reason = verdict(r.Case, r.Observed)
	}
	r.Verdict = []string{"PASS", "FAIL", "ERROR"}[code]
	data, _ := json.MarshalIndent(r, "", "  ")
	fmt.Println(string(data))
	path := filepath.Join(*dir, r.Engine+"-"+r.Case+"-"+r.Started.Format("20060102T150405.000000000Z")+".json")
	if err = os.MkdirAll(*dir, 0755); err == nil {
		err = os.WriteFile(path, append(data, '\n'), 0644)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	fmt.Fprintln(os.Stderr, path)
	return code
}
func main() { os.Exit(run()) }
