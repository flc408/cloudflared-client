//go:build windows

package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cloudflared-client/internal/store"
)

const testSecret = "SUPER-SECRET-VALUE-9f8e7d"

func newTestCredentialService(t *testing.T) *CredentialService {
	t.Helper()
	dir := t.TempDir()
	return &CredentialService{
		Store:     store.Store{Dir: filepath.Join(dir, "data")},
		ClientExe: `C:\app\cloudflared-client.exe`,
		ScriptDir: filepath.Join(dir, "bin"),
	}
}

func TestHasServiceTokenFalseOnFreshStore(t *testing.T) {
	s := newTestCredentialService(t)
	ok, err := s.HasServiceToken()
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("fresh store must report no token")
	}
}

func TestMaskedIDShowsOnlyPrefix(t *testing.T) {
	s := newTestCredentialService(t)
	if err := s.SaveServiceToken("cid12345.access", testSecret); err != nil {
		t.Fatal(err)
	}
	got, err := s.MaskedID()
	if err != nil {
		t.Fatal(err)
	}
	if got != "cid1…" {
		t.Fatalf("MaskedID = %q, want %q", got, "cid1…")
	}
}

func TestSSHConfigPreviewContainsNoSecret(t *testing.T) {
	s := newTestCredentialService(t)
	if err := s.SaveServiceToken("cid.access", testSecret); err != nil {
		t.Fatal(err)
	}
	preview, err := s.SSHConfigPreview("demo-cf", "ssh-demo.example.net", "Administrator")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(preview, testSecret) {
		t.Fatal("preview must not expose secret")
	}
}

func TestWriteWrapperCreatesScriptWithoutSecret(t *testing.T) {
	s := newTestCredentialService(t)
	if err := s.SaveServiceToken("cid.access", testSecret); err != nil {
		t.Fatal(err)
	}
	path, err := s.WriteWrapper()
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(path) {
		t.Fatalf("path must be absolute: %s", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), testSecret) {
		t.Fatal("wrapper script must not contain secret")
	}
}
