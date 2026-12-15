//go:build windows

package services

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"cloudflared-client/internal/store"
)

func TestQuickTunnelHelperProcess(t *testing.T) {
	mode := os.Getenv("QUICK_TUNNEL_HELPER")
	if mode == "" {
		return
	}
	if mode == "fail" {
		fmt.Fprintln(os.Stderr, "2026-12-16T00:00:00Z ERR quick tunnel provisioning failed with status 429: [10000] Tunnelstore request failed")
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "INF Requesting new quick Tunnel on trycloudflare.com...")
	fmt.Fprintln(os.Stderr, "INF |  https://demo-quick.trycloudflare.com  |")
	time.Sleep(60 * time.Second)
}

func quickHelperCommand(mode string) func(ctx context.Context, exe string, args []string) *exec.Cmd {
	return func(ctx context.Context, exe string, args []string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=TestQuickTunnelHelperProcess")
		cmd.Env = append(os.Environ(), "QUICK_TUNNEL_HELPER="+mode)
		return cmd
	}
}

func waitQuickState(t *testing.T, s *QuickTunnelService, pred func(QuickTunnelState) bool) QuickTunnelState {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		st := s.Status()
		if pred(st) {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for quick tunnel state, got %+v", s.Status())
	return QuickTunnelState{}
}

func TestQuickTunnelStartsParsesURLAndStops(t *testing.T) {
	s := &QuickTunnelService{
		Exe:        `C:\cf\cloudflared.exe`,
		Store:      store.Store{Dir: t.TempDir()},
		newCommand: quickHelperCommand("ok"),
	}
	if _, err := s.Start("8080"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Stop() })
	st := waitQuickState(t, s, func(st QuickTunnelState) bool { return st.URL != "" })
	if !st.Running || st.Starting {
		t.Fatalf("state = %+v", st)
	}
	if st.URL != "https://demo-quick.trycloudflare.com" {
		t.Fatalf("URL = %q", st.URL)
	}
	if st.LocalService != "http://127.0.0.1:8080" {
		t.Fatalf("LocalService = %q", st.LocalService)
	}
	if st.StartedAt.IsZero() || st.Error != "" {
		t.Fatalf("state = %+v", st)
	}
	logs, err := s.Logs()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs, "Requesting new quick Tunnel") {
		t.Fatalf("logs = %q", logs)
	}
	if _, err := s.Start("8081"); err == nil || !strings.Contains(err.Error(), "已在运行") {
		t.Fatalf("second Start err = %v", err)
	}
	if err := s.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	st = s.Status()
	if st.Running || st.Starting || st.URL != "" || st.Error != "" {
		t.Fatalf("stopped state = %+v", st)
	}
}

func TestQuickTunnelReportsProvisioningFailure(t *testing.T) {
	s := &QuickTunnelService{
		Exe:        `C:\cf\cloudflared.exe`,
		Store:      store.Store{Dir: t.TempDir()},
		newCommand: quickHelperCommand("fail"),
	}
	if _, err := s.Start("http://127.0.0.1:8080"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	st := waitQuickState(t, s, func(st QuickTunnelState) bool { return !st.Running && st.Error != "" })
	if st.URL != "" {
		t.Fatalf("failure should not expose URL: %+v", st)
	}
	if !strings.Contains(st.Error, "429") {
		t.Fatalf("Error = %q", st.Error)
	}
}

func TestQuickTunnelRejectsInvalidService(t *testing.T) {
	called := false
	s := &QuickTunnelService{
		Exe:   `C:\cf\cloudflared.exe`,
		Store: store.Store{Dir: t.TempDir()},
		newCommand: func(ctx context.Context, exe string, args []string) *exec.Cmd {
			called = true
			return exec.CommandContext(ctx, "cmd.exe")
		},
	}
	for _, target := range []string{"", "ftp://127.0.0.1:21", "http://127.0.0.1", "http://bad host:8080"} {
		if _, err := s.Start(target); err == nil {
			t.Fatalf("Start(%q) should fail", target)
		}
	}
	if called {
		t.Fatal("invalid service must not spawn cloudflared")
	}
	if err := s.OpenURL(); err == nil {
		t.Fatal("OpenURL should fail before tunnel has a URL")
	}
}

func TestQuickTunnelServiceShutdownStopsProcess(t *testing.T) {
	s := &QuickTunnelService{
		Exe:        `C:\cf\cloudflared.exe`,
		Store:      store.Store{Dir: t.TempDir()},
		newCommand: quickHelperCommand("ok"),
	}
	if _, err := s.Start("http://localhost:3000"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitQuickState(t, s, func(st QuickTunnelState) bool { return st.URL != "" })
	if err := s.ServiceShutdown(); err != nil {
		t.Fatalf("ServiceShutdown: %v", err)
	}
	if st := s.Status(); st.Running {
		t.Fatalf("still running: %+v", st)
	}
}
