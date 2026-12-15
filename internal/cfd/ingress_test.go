package cfd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSaveConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")
	in := Config{
		Tunnel:          "demo",
		CredentialsFile: `C:\x\abc.json`,
		Ingress: []Rule{
			{Hostname: "ssh-demo.example.net", Service: "ssh://localhost:22"},
			{Service: "http_status:404"},
		},
	}
	if err := SaveConfig(path, in); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	out, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if out.Tunnel != "demo" || len(out.Ingress) != 2 || out.Ingress[0].Service != "ssh://localhost:22" {
		t.Fatalf("round trip mismatch: %+v", out)
	}
}

func TestSaveConfigOverwritesExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")
	if err := SaveConfig(path, Config{Tunnel: "first"}); err != nil {
		t.Fatal(err)
	}
	if err := SaveConfig(path, Config{Tunnel: "second"}); err != nil {
		t.Fatalf("overwrite must succeed on Windows: %v", err)
	}
	out, _ := LoadConfig(path)
	if out.Tunnel != "second" {
		t.Fatalf("Tunnel = %q, want second", out.Tunnel)
	}
}

func TestSaveConfigLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")
	if err := SaveConfig(path, Config{Tunnel: "x"}); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}

func TestValidateIngressCallsCloudflaredWithConfig(t *testing.T) {
	fr := &fakeRunner{}
	c := Client{Exe: "cf", R: fr}
	if err := c.ValidateIngress(context.Background(), `C:\x\config.yml`); err != nil {
		t.Fatal(err)
	}
	want := []string{"tunnel", "--config", `C:\x\config.yml`, "ingress", "validate"}
	if len(fr.gotArgs) != len(want) {
		t.Fatalf("args = %v, want %v", fr.gotArgs, want)
	}
	for i := range want {
		if fr.gotArgs[i] != want[i] {
			t.Fatalf("args[%d] = %q, want %q", i, fr.gotArgs[i], want[i])
		}
	}
}
