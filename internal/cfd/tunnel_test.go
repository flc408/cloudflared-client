package cfd

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"cloudflared-client/internal/runner"
)

type fakeRunner struct {
	gotExe  string
	gotArgs []string
	gotEnv  []string
	res     runner.Result
	err     error
}

func (f *fakeRunner) Run(_ context.Context, exe string, args []string, env []string) (runner.Result, error) {
	f.gotExe, f.gotArgs, f.gotEnv = exe, args, env
	return f.res, f.err
}

func (f *fakeRunner) Inherit(_ context.Context, exe string, args []string, env []string) error {
	f.gotExe, f.gotArgs, f.gotEnv = exe, args, env
	return f.err
}

func TestListTunnelsParsesJSONLines(t *testing.T) {
	out := `{"id":"11111111-1111-1111-1111-111111111111","name":"demo","createdAt":"2026-12-15T00:00:00Z","conns":[]}` + "\n"
	fr := &fakeRunner{res: runner.Result{Stdout: out}}
	c := Client{Exe: `C:\cf\cloudflared.exe`, CertPath: `C:\x\cert.pem`, R: fr}

	got, err := c.ListTunnels(context.Background())
	if err != nil {
		t.Fatalf("ListTunnels: %v", err)
	}
	if len(got) != 1 || got[0].Name != "demo" {
		t.Fatalf("got %+v", got)
	}
	wantArgs := []string{"tunnel", "--output", "json", "--origincert", `C:\x\cert.pem`, "--no-autoupdate", "list"}
	if !reflect.DeepEqual(fr.gotArgs, wantArgs) {
		t.Fatalf("args = %v, want %v", fr.gotArgs, wantArgs)
	}
}

func TestListTunnelsParsesPrettyJSONArray(t *testing.T) {
	out := `[
  {
    "id": "11111111-1111-1111-1111-111111111111",
    "name": "demo",
    "created_at": "2026-12-15T08:56:59.346167Z",
    "deleted_at": "0001-01-01T00:00:00Z",
    "connections": []
  }
]`
	fr := &fakeRunner{res: runner.Result{Stdout: out}}
	c := Client{Exe: "cf", R: fr}
	got, err := c.ListTunnels(context.Background())
	if err != nil {
		t.Fatalf("ListTunnels: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d tunnels: %+v", len(got), got)
	}
	if got[0].ID != "11111111-1111-1111-1111-111111111111" || got[0].Name != "demo" {
		t.Fatalf("got %+v", got[0])
	}
	if got[0].CreatedAt.IsZero() {
		t.Fatal("CreatedAt should be parsed from created_at")
	}
}

func TestListTunnelsIgnoresNonTunnelJSONLines(t *testing.T) {
	out := `{"level":"info","message":"starting","time":"x"}` + "\n" +
		`{"id":"22222222-2222-2222-2222-222222222222","name":"b","createdAt":"2026-12-15T00:00:00Z","conns":[]}` + "\n"
	fr := &fakeRunner{res: runner.Result{Stdout: out}}
	c := Client{Exe: "cf", R: fr}
	got, err := c.ListTunnels(context.Background())
	if err != nil {
		t.Fatalf("ListTunnels: %v", err)
	}
	if len(got) != 1 || got[0].Name != "b" {
		t.Fatalf("got %+v", got)
	}
}

func TestNonZeroExitReturnsCommandErrorWithFullStderr(t *testing.T) {
	stderr := strings.Repeat("x", 5000)
	fr := &fakeRunner{res: runner.Result{ExitCode: 1, Stderr: stderr}}
	c := Client{Exe: "cf", R: fr}
	_, err := c.ListTunnels(context.Background())
	var ce *CommandError
	if !errors.As(err, &ce) {
		t.Fatalf("want *CommandError, got %v", err)
	}
	if ce.ExitCode != 1 || ce.Stderr != stderr {
		t.Fatal("CommandError must carry exit code and untruncated stderr")
	}
}

func TestCreateTunnelParsesPlainTextOutput(t *testing.T) {
	fr := &fakeRunner{res: runner.Result{Stdout: "\nCreated tunnel demo with id 33333333-3333-3333-3333-333333333333\n"}}
	c := Client{Exe: "cf", R: fr}
	got, err := c.CreateTunnel(context.Background(), "demo")
	if err != nil {
		t.Fatalf("CreateTunnel: %v", err)
	}
	if got.ID != "33333333-3333-3333-3333-333333333333" || got.Name != "demo" {
		t.Fatalf("got %+v", got)
	}
	if got.CreatedAt.IsZero() {
		t.Fatal("CreatedAt should be populated for plain-text create output")
	}
	if fr.gotArgs[len(fr.gotArgs)-2] != "create" || fr.gotArgs[len(fr.gotArgs)-1] != "demo" {
		t.Fatalf("args = %v", fr.gotArgs)
	}
	for _, a := range fr.gotArgs {
		if a == "--output" || a == "json" {
			t.Fatalf("create must not request JSON output (it exposes the tunnel token): %v", fr.gotArgs)
		}
	}
}

func TestCreateTunnelParsesPrettyJSONOutput(t *testing.T) {
	out := `{
  "id": "11111111-1111-1111-1111-111111111111",
  "name": "demo",
  "created_at": "2026-12-15T08:56:59.346167Z",
  "deleted_at": "0001-01-01T00:00:00Z",
  "connections": [],
  "token": "fictitious-test-token-not-a-credential"
}`
	fr := &fakeRunner{res: runner.Result{Stdout: out}}
	c := Client{Exe: "cf", R: fr}
	got, err := c.CreateTunnel(context.Background(), "demo")
	if err != nil {
		t.Fatalf("CreateTunnel: %v", err)
	}
	if got.ID != "11111111-1111-1111-1111-111111111111" || got.Name != "demo" {
		t.Fatalf("got %+v", got)
	}
}

func TestCreateTunnelErrorDoesNotEchoOutputOrToken(t *testing.T) {
	fr := &fakeRunner{res: runner.Result{Stdout: "unparseable-secret-token-123"}}
	c := Client{Exe: "cf", R: fr}
	_, err := c.CreateTunnel(context.Background(), "demo")
	if err == nil {
		t.Fatal("invalid create output must return an error")
	}
	if strings.Contains(err.Error(), "unparseable-secret-token-123") {
		t.Fatalf("error leaked create output: %v", err)
	}
}

func TestDeleteTunnelForceFlag(t *testing.T) {
	fr := &fakeRunner{}
	c := Client{Exe: "cf", R: fr}
	if err := c.DeleteTunnel(context.Background(), "demo", true); err != nil {
		t.Fatal(err)
	}
	want := []string{"-f", "demo"}
	if !reflect.DeepEqual(fr.gotArgs[len(fr.gotArgs)-2:], want) {
		t.Fatalf("args = %v, want suffix %v", fr.gotArgs, want)
	}
}

func TestRouteDNSOverwriteFlag(t *testing.T) {
	fr := &fakeRunner{}
	c := Client{Exe: "cf", R: fr}
	if err := c.RouteDNS(context.Background(), "demo", "ssh-demo.example.net", true); err != nil {
		t.Fatal(err)
	}
	want := []string{"route", "dns", "-f", "demo", "ssh-demo.example.net"}
	if !reflect.DeepEqual(fr.gotArgs[len(fr.gotArgs)-5:], want) {
		t.Fatalf("args = %v, want suffix %v", fr.gotArgs, want)
	}
}
