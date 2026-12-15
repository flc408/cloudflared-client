//go:build windows

package services

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"cloudflared-client/internal/cfd"
	"cloudflared-client/internal/runner"
)

type recordingRunner struct {
	gotArgs []string
	res     runner.Result
}

func (r *recordingRunner) Run(_ context.Context, _ string, args []string, _ []string) (runner.Result, error) {
	r.gotArgs = args
	return r.res, nil
}

func (r *recordingRunner) Inherit(_ context.Context, _ string, args []string, _ []string) error {
	r.gotArgs = args
	return nil
}

func TestIngressLoadMissingFileReturnsEmptyConfig(t *testing.T) {
	s := &IngressService{Path: filepath.Join(t.TempDir(), "config.yml")}
	c, err := s.Load()
	if err != nil {
		t.Fatalf("missing config should load as empty, got %v", err)
	}
	if len(c.Ingress) != 0 {
		t.Fatalf("want no rules, got %+v", c.Ingress)
	}
}

func TestIngressSaveThenLoad(t *testing.T) {
	s := &IngressService{Path: filepath.Join(t.TempDir(), "config.yml")}
	in := cfd.Config{
		Tunnel:  "demo",
		Ingress: []cfd.Rule{{Hostname: "ssh-demo.example.net", Service: "ssh://localhost:22"}, {Service: "http_status:404"}},
	}
	if err := s.Save(in); err != nil {
		t.Fatal(err)
	}
	out, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out.Ingress, in.Ingress) || out.Tunnel != "demo" {
		t.Fatalf("round trip mismatch: %+v", out)
	}
}

func TestIngressValidatePassesConfigPathToCloudflared(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yml")
	rr := &recordingRunner{}
	s := &IngressService{Path: cfg, Exe: "cf", R: rr}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
	want := []string{"tunnel", "--config", cfg, "ingress", "validate"}
	if !reflect.DeepEqual(rr.gotArgs, want) {
		t.Fatalf("args = %v, want %v", rr.gotArgs, want)
	}
}
