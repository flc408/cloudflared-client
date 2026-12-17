//go:build windows

package services

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"cloudflared-client/internal/accounts"
	"cloudflared-client/internal/browser"
	"cloudflared-client/internal/runner"
	"cloudflared-client/internal/store"
)

type isolatedLoginRunner struct {
	t             *testing.T
	certAccountID string
	failExit      int
	failStderr    string
	gotArgs       []string
	gotEnv        []string
	gotHome       string
	streamURL     string
}

func (r *isolatedLoginRunner) Run(_ context.Context, _ string, args []string, env []string) (runner.Result, error) {
	r.gotArgs = append([]string(nil), args...)
	r.gotEnv = append([]string(nil), env...)
	for _, item := range env {
		if strings.HasPrefix(item, "HOME=") {
			r.gotHome = strings.TrimPrefix(item, "HOME=")
		}
	}
	if r.failExit != 0 || r.failStderr != "" {
		return runner.Result{ExitCode: r.failExit, Stderr: r.failStderr}, nil
	}
	home := r.gotHome
	if home == "" {
		return runner.Result{ExitCode: 1, Stderr: "HOME was not isolated"}, nil
	}
	dir := filepath.Join(home, ".cloudflared")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return runner.Result{}, err
	}
	writeCertWithAccount(r.t, dir, r.certAccountID, "zone123")
	return runner.Result{ExitCode: 0}, nil
}

func (r *isolatedLoginRunner) RunStream(ctx context.Context, exe string, args []string, env []string, onLine func(string)) (runner.Result, error) {
	res, err := r.Run(ctx, exe, args, env)
	if r.streamURL != "" && onLine != nil {
		onLine(r.streamURL)
	}
	return res, err
}

func (r *isolatedLoginRunner) Inherit(context.Context, string, []string, []string) error { return nil }

func TestStartNewAccountLoginUsesIsolatedHomeAndImportsAccount(t *testing.T) {
	st := store.Store{Dir: t.TempDir()}
	saveLoginBrowser(t, st, browser.KindDefault, "")
	profiles := accounts.New(t.TempDir(), t.TempDir())
	authURL := `https://dash.cloudflare.com/argotunnel?aud=&callback=https%3A%2F%2Flogin.cloudflareaccess.org%2FPUBKEY%3D`
	oldLaunch := launchLoginBrowser
	t.Cleanup(func() { launchLoginBrowser = oldLaunch })
	launchCalls := 0
	launchLoginBrowser = func(kind, custom, target string) error {
		launchCalls++
		return nil
	}
	r := &isolatedLoginRunner{t: t, certAccountID: "acc-login-new", streamURL: authURL}
	s := &TunnelService{Exe: `C:\cf\cloudflared.exe`, R: r, Store: st, Profiles: profiles}

	if err := s.StartNewAccountLogin("工作账号"); err != nil {
		t.Fatalf("StartNewAccountLogin: %v", err)
	}
	state := waitLoginDone(t, s)
	if state.Error != "" {
		t.Fatalf("login error: %s", state.Error)
	}
	if state.Mode != "add" || state.AccountID == "" || state.AccountName != "工作账号" {
		t.Fatalf("login state = %+v", state)
	}
	if !reflect.DeepEqual(r.gotArgs, []string{"tunnel", "login"}) {
		t.Fatalf("args = %v", r.gotArgs)
	}
	if r.gotHome == "" {
		t.Fatal("isolated HOME was not passed")
	}
	if launchCalls != 0 {
		t.Fatalf("client launched browser directly %d time(s); cloudflared already opens default browser", launchCalls)
	}
	if _, err := os.Stat(r.gotHome); !os.IsNotExist(err) {
		t.Fatalf("temporary login directory was not cleaned: %v", err)
	}
	active, err := profiles.Active()
	if err != nil {
		t.Fatal(err)
	}
	if active.ID != state.AccountID || active.Name != "工作账号" {
		t.Fatalf("active account = %+v", active)
	}
	if _, err := os.Stat(active.CertPath); err != nil {
		t.Fatalf("imported cert missing: %v", err)
	}
}

func TestStartNewAccountLoginSelectedBrowserUsesProtocolLoginURL(t *testing.T) {
	fakePresetBrowser(t, browser.KindEdge)
	st := store.Store{Dir: t.TempDir()}
	saveLoginBrowser(t, st, browser.KindEdge, "")
	profiles := accounts.New(t.TempDir(), t.TempDir())
	authURL := `https://dash.cloudflare.com/argotunnel?aud=&callback=https%3A%2F%2Flogin.cloudflareaccess.org%2FPUBKEY%3D`
	oldLaunch := launchLoginBrowser
	t.Cleanup(func() { launchLoginBrowser = oldLaunch })
	var gotKind, gotCustom, gotTarget string
	launchCalls := 0
	launchLoginBrowser = func(kind, custom, target string) error {
		launchCalls++
		gotKind, gotCustom, gotTarget = kind, custom, target
		return nil
	}
	r := &isolatedLoginRunner{t: t, certAccountID: "acc-login-edge", streamURL: "cloudflared-client-auth:" + authURL}
	s := &TunnelService{Exe: `C:\cf\cloudflared.exe`, R: r, Store: st, Profiles: profiles}

	if err := s.StartNewAccountLogin("Edge账号"); err != nil {
		t.Fatalf("StartNewAccountLogin: %v", err)
	}
	state := waitLoginDone(t, s)
	if state.Error != "" || state.AccountID == "" {
		t.Fatalf("login state = %+v", state)
	}
	want := []string{"tunnel", "login", "--loginURL", "cloudflared-client-auth:https://dash.cloudflare.com/argotunnel"}
	if !reflect.DeepEqual(r.gotArgs, want) {
		t.Fatalf("args = %v, want %v", r.gotArgs, want)
	}
	if launchCalls != 1 || gotKind != browser.KindEdge || gotCustom != "" || gotTarget != authURL {
		t.Fatalf("launch = calls:%d kind:%q custom:%q target:%q", launchCalls, gotKind, gotCustom, gotTarget)
	}
}

func TestStartNewAccountLoginReportsFailureWithoutAddingAccount(t *testing.T) {
	st := store.Store{Dir: t.TempDir()}
	saveLoginBrowser(t, st, browser.KindDefault, "")
	profiles := accounts.New(t.TempDir(), t.TempDir())
	before, err := profiles.List()
	if err != nil {
		t.Fatal(err)
	}
	r := &isolatedLoginRunner{t: t, failExit: 1, failStderr: "authorization denied"}
	s := &TunnelService{Exe: `C:\cf\cloudflared.exe`, R: r, Store: st, Profiles: profiles}
	if err := s.StartNewAccountLogin("失败账号"); err != nil {
		t.Fatalf("StartNewAccountLogin: %v", err)
	}
	state := waitLoginDone(t, s)
	if !strings.Contains(state.Error, "authorization denied") {
		t.Fatalf("error = %q", state.Error)
	}
	if state.AccountID != "" {
		t.Fatalf("account id should stay empty: %+v", state)
	}
	after, err := profiles.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("accounts changed after failed login: before=%+v after=%+v", before, after)
	}
}

type blockingLoginRunner struct {
	started chan string
}

func (r *blockingLoginRunner) Run(ctx context.Context, _ string, _ []string, env []string) (runner.Result, error) {
	home := ""
	for _, item := range env {
		if strings.HasPrefix(item, "HOME=") {
			home = strings.TrimPrefix(item, "HOME=")
		}
	}
	r.started <- home
	<-ctx.Done()
	return runner.Result{}, ctx.Err()
}

func (r *blockingLoginRunner) Inherit(context.Context, string, []string, []string) error { return nil }

func TestCancelNewAccountLoginStopsProcessAndCleansUp(t *testing.T) {
	st := store.Store{Dir: t.TempDir()}
	saveLoginBrowser(t, st, browser.KindDefault, "")
	profiles := accounts.New(t.TempDir(), t.TempDir())
	before, err := profiles.List()
	if err != nil {
		t.Fatal(err)
	}
	r := &blockingLoginRunner{started: make(chan string, 1)}
	s := &TunnelService{Exe: `C:\cf\cloudflared.exe`, R: r, Store: st, Profiles: profiles}
	if err := s.StartNewAccountLogin("取消账号"); err != nil {
		t.Fatalf("StartNewAccountLogin: %v", err)
	}
	var home string
	select {
	case home = <-r.started:
	case <-time.After(2 * time.Second):
		t.Fatal("login process did not start")
	}
	if err := s.CancelLogin(); err != nil {
		t.Fatalf("CancelLogin: %v", err)
	}
	state := s.LoginStatus()
	if state.Running {
		t.Fatal("login still running after cancel")
	}
	if !strings.Contains(state.Error, "取消") {
		t.Fatalf("cancel error = %q", state.Error)
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatalf("temporary login directory was not cleaned after cancel: %v", err)
	}
	after, err := profiles.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("accounts changed after cancel: before=%+v after=%+v", before, after)
	}
}
