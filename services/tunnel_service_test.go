//go:build windows

package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"cloudflared-client/internal/browser"
	"cloudflared-client/internal/runner"
	"cloudflared-client/internal/store"
)

type loginRunner struct {
	mu        sync.Mutex
	calls     int
	lastArgs  []string
	res       runner.Result
	err       error
	streamURL string
	onRun     func(context.Context)
}

func (r *loginRunner) Run(ctx context.Context, exe string, args []string, env []string) (runner.Result, error) {
	r.mu.Lock()
	r.calls++
	r.lastArgs = append([]string(nil), args...)
	onRun := r.onRun
	res, err := r.res, r.err
	r.mu.Unlock()
	if onRun != nil {
		onRun(ctx)
	}
	return res, err
}

func (r *loginRunner) RunStream(ctx context.Context, exe string, args []string, env []string, onLine func(string)) (runner.Result, error) {
	res, err := r.Run(ctx, exe, args, env)
	if r.streamURL != "" && onLine != nil {
		onLine(r.streamURL)
	}
	return res, err
}

func (r *loginRunner) Inherit(ctx context.Context, exe string, args []string, env []string) error {
	return nil
}

func (r *loginRunner) callsCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

func (r *loginRunner) args() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.lastArgs...)
}

func waitLoginDone(t *testing.T, s *TunnelService) LoginState {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st := s.LoginStatus()
		if !st.Running {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("login did not finish")
	return LoginState{}
}

func newLoginService(t *testing.T, st store.Store, r runner.Runner, certPath string) *TunnelService {
	t.Helper()
	return &TunnelService{
		Exe:      `C:\cf\cloudflared.exe`,
		CertPath: certPath,
		R:        r,
		Store:    st,
	}
}

func saveLoginBrowser(t *testing.T, st store.Store, kind, custom string) {
	t.Helper()
	if err := st.SaveSettings(store.Settings{
		CloudflaredExe:   store.DefaultCloudflaredExe(),
		LoginBrowser:     kind,
		CustomBrowserExe: custom,
	}); err != nil {
		t.Fatal(err)
	}
}

func fakePresetBrowser(t *testing.T, kind string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ProgramFiles", dir)
	t.Setenv("ProgramFiles(x86)", dir)
	t.Setenv("LocalAppData", dir)
	rel := map[string]string{
		browser.KindEdge:    `Microsoft\Edge\Application\msedge.exe`,
		browser.KindChrome:  `Google\Chrome\Application\chrome.exe`,
		browser.KindFirefox: `Mozilla Firefox\firefox.exe`,
	}[kind]
	if rel == "" {
		t.Fatalf("no fake path for kind %q", kind)
	}
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestStartLoginDefaultUsesCloudflaredDefaultBrowser(t *testing.T) {
	authURL := `https://dash.cloudflare.com/argotunnel?aud=&callback=https%3A%2F%2Flogin.cloudflareaccess.org%2FPUBKEY%3D`
	oldLaunch := launchLoginBrowser
	t.Cleanup(func() { launchLoginBrowser = oldLaunch })
	launchCalls := 0
	launchLoginBrowser = func(kind, custom, target string) error {
		launchCalls++
		return nil
	}
	st := store.Store{Dir: t.TempDir()}
	saveLoginBrowser(t, st, browser.KindDefault, "")
	certPath := filepath.Join(t.TempDir(), "cert.pem")
	r := &loginRunner{res: runner.Result{ExitCode: 0}, streamURL: authURL}
	r.onRun = func(context.Context) {
		_ = os.WriteFile(certPath, []byte("cert"), 0o600)
	}
	s := newLoginService(t, st, r, certPath)

	if err := s.StartLogin(); err != nil {
		t.Fatalf("StartLogin: %v", err)
	}
	state := waitLoginDone(t, s)
	if state.Error != "" || !state.CertReady {
		t.Fatalf("unexpected login state: %+v", state)
	}
	want := []string{"tunnel", "login"}
	if got := r.args(); !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %v, want %v", got, want)
	}
	if launchCalls != 0 {
		t.Fatalf("client launched browser directly %d time(s); cloudflared already opens default browser", launchCalls)
	}
}

func TestStartLoginSelectedBrowserUsesProtocolLoginURL(t *testing.T) {
	authURL := `https://dash.cloudflare.com/argotunnel?aud=&callback=https%3A%2F%2Flogin.cloudflareaccess.org%2FPUBKEY%3D`
	for _, kind := range []string{browser.KindEdge, browser.KindChrome} {
		t.Run(kind, func(t *testing.T) {
			oldLaunch := launchLoginBrowser
			t.Cleanup(func() { launchLoginBrowser = oldLaunch })
			var gotKind, gotCustom, gotTarget string
			launchCalls := 0
			launchLoginBrowser = func(k, custom, target string) error {
				launchCalls++
				gotKind, gotCustom, gotTarget = k, custom, target
				return nil
			}
			fakePresetBrowser(t, kind)
			st := store.Store{Dir: t.TempDir()}
			saveLoginBrowser(t, st, kind, "")
			certPath := filepath.Join(t.TempDir(), "cert.pem")
			r := &loginRunner{res: runner.Result{ExitCode: 0}, streamURL: "cloudflared-client-auth:" + authURL}
			r.onRun = func(context.Context) {
				_ = os.WriteFile(certPath, []byte("cert"), 0o600)
			}
			s := newLoginService(t, st, r, certPath)
			if err := s.StartLogin(); err != nil {
				t.Fatalf("StartLogin: %v", err)
			}
			state := waitLoginDone(t, s)
			if state.Error != "" || !state.CertReady {
				t.Fatalf("unexpected login state: %+v", state)
			}
			want := []string{"tunnel", "login", "--loginURL", "cloudflared-client-auth:https://dash.cloudflare.com/argotunnel"}
			if got := r.args(); !reflect.DeepEqual(got, want) {
				t.Fatalf("args = %v, want %v", got, want)
			}
			if launchCalls != 1 || gotKind != kind || gotCustom != "" || gotTarget != authURL {
				t.Fatalf("launch = calls:%d kind:%q custom:%q target:%q", launchCalls, gotKind, gotCustom, gotTarget)
			}
		})
	}
}

func TestStartLoginRejectsMissingCustomExeBeforeRunning(t *testing.T) {
	st := store.Store{Dir: t.TempDir()}
	saveLoginBrowser(t, st, browser.KindCustom, filepath.Join(t.TempDir(), "missing.exe"))
	r := &loginRunner{}
	s := newLoginService(t, st, r, filepath.Join(t.TempDir(), "cert.pem"))

	if err := s.StartLogin(); err == nil {
		t.Fatal("StartLogin should reject missing custom browser")
	}
	if r.callsCount() != 0 {
		t.Fatalf("runner should not be called, got %d", r.callsCount())
	}
}

func TestStartLoginReportsCloudflaredError(t *testing.T) {
	st := store.Store{Dir: t.TempDir()}
	saveLoginBrowser(t, st, browser.KindDefault, "")
	r := &loginRunner{res: runner.Result{ExitCode: 1, Stderr: "login failed: boom"}}
	s := newLoginService(t, st, r, filepath.Join(t.TempDir(), "cert.pem"))

	if err := s.StartLogin(); err != nil {
		t.Fatalf("StartLogin: %v", err)
	}
	state := waitLoginDone(t, s)
	if state.Error != "login failed: boom" {
		t.Fatalf("Error = %q", state.Error)
	}
	if state.CertReady {
		t.Fatal("cert must not be ready")
	}
}

func TestStartLoginRejectsWhileAlreadyRunning(t *testing.T) {
	st := store.Store{Dir: t.TempDir()}
	saveLoginBrowser(t, st, browser.KindDefault, "")
	gate := make(chan struct{})
	started := make(chan struct{})
	r := &loginRunner{}
	r.onRun = func(context.Context) {
		close(started)
		<-gate
	}
	s := newLoginService(t, st, r, filepath.Join(t.TempDir(), "cert.pem"))

	if err := s.StartLogin(); err != nil {
		t.Fatalf("StartLogin: %v", err)
	}
	<-started
	if err := s.StartLogin(); err == nil {
		t.Fatal("second StartLogin must fail while running")
	}
	close(gate)
	waitLoginDone(t, s)
	if r.callsCount() != 1 {
		t.Fatalf("runner calls = %d, want 1", r.callsCount())
	}
}

func TestStartLoginRejectsWhenCertAlreadyExists(t *testing.T) {
	st := store.Store{Dir: t.TempDir()}
	saveLoginBrowser(t, st, browser.KindDefault, "")
	certPath := filepath.Join(t.TempDir(), "cert.pem")
	if err := os.WriteFile(certPath, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := &loginRunner{}
	s := newLoginService(t, st, r, certPath)

	if err := s.StartLogin(); err == nil {
		t.Fatal("StartLogin must fail when cert.pem already exists")
	}
	if r.callsCount() != 0 {
		t.Fatalf("runner calls = %d, want 0", r.callsCount())
	}
}

func TestStartLoginReportsRunnerError(t *testing.T) {
	st := store.Store{Dir: t.TempDir()}
	saveLoginBrowser(t, st, browser.KindDefault, "")
	r := &loginRunner{err: errors.New("spawn failed")}
	s := newLoginService(t, st, r, filepath.Join(t.TempDir(), "cert.pem"))
	if err := s.StartLogin(); err != nil {
		t.Fatalf("StartLogin: %v", err)
	}
	state := waitLoginDone(t, s)
	if state.Error == "" {
		t.Fatal("error must be surfaced")
	}
}
