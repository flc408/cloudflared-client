//go:build windows

package services

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestTunnelRuntimeStartStopAndLogs(t *testing.T) {
	s := &TunnelService{procs: map[string]*managedTunnel{}}
	s.newCommand = func(name string) (*exec.Cmd, error) {
		cmd := exec.Command(os.Args[0], "-test.run=TestTunnelRuntimeHelper", "--")
		cmd.Env = append(os.Environ(), "GO_WANT_TUNNEL_HELPER=1")
		return cmd, nil
	}
	if err := s.Start("demo"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Stop("demo") })

	deadline := time.Now().Add(8 * time.Second)
	var logs string
	for time.Now().Before(deadline) {
		logs, _ = s.Logs("demo")
		running := false
		for _, rt := range s.Runtime() {
			if rt.Name == "demo" && rt.Running {
				running = true
			}
		}
		if running && strings.Contains(logs, "tunnel-helper-ready") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(logs, "tunnel-helper-ready") {
		t.Fatalf("logs = %q", logs)
	}
	if err := s.Stop("demo"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	for _, rt := range s.Runtime() {
		if rt.Name == "demo" && rt.Running {
			t.Fatal("tunnel should be stopped")
		}
		if rt.Name == "demo" && rt.ExitError != "" {
			t.Fatalf("intentional stop reported an exit error: %q", rt.ExitError)
		}
	}
}

func TestLineRingKeepsOnlyRecentLines(t *testing.T) {
	r := newLineRing(2)
	r.add("a")
	r.add("b")
	r.add("c")
	if got := r.tail(); got != "b\nc" {
		t.Fatalf("tail = %q", got)
	}
}

func TestTunnelRuntimeHelper(t *testing.T) {
	if os.Getenv("GO_WANT_TUNNEL_HELPER") != "1" {
		return
	}
	fmt.Fprintln(os.Stderr, "tunnel-helper-ready")
	time.Sleep(30 * time.Second)
}
