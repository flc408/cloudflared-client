//go:build windows

package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServiceTokenRoundTripAndNoPlaintextOnDisk(t *testing.T) {
	dir := t.TempDir()
	s := Store{Dir: dir}
	const id = "abc123.access"
	const secret = "SUPER-SECRET-VALUE-9f8e7d"

	if err := s.SaveServiceToken(id, secret); err != nil {
		t.Fatalf("Save: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "service-token.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatal("secret plaintext must not appear on disk")
	}

	gotID, gotSecret, err := s.LoadServiceToken()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if gotID != id || gotSecret != secret {
		t.Fatalf("got (%q,%q)", gotID, gotSecret)
	}
}

func TestDeleteServiceTokenRemovesFile(t *testing.T) {
	dir := t.TempDir()
	s := Store{Dir: dir}
	if err := s.SaveServiceToken("id", "secret"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteServiceToken(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "service-token.json")); !os.IsNotExist(err) {
		t.Fatal("token file should be removed")
	}
}

func TestDeleteServiceTokenMissingFileIsNotError(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := s.DeleteServiceToken(); err != nil {
		t.Fatalf("deleting absent token must not error: %v", err)
	}
}
