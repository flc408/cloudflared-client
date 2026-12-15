//go:build windows

package secret

import (
	"bytes"
	"testing"
)

func TestProtectUnprotectRoundTrip(t *testing.T) {
	plain := []byte("client-secret-value-123")
	enc, err := Protect(plain)
	if err != nil {
		t.Fatalf("Protect: %v", err)
	}
	if bytes.Contains(enc, plain) {
		t.Fatal("ciphertext must not contain plaintext")
	}
	dec, err := Unprotect(enc)
	if err != nil {
		t.Fatalf("Unprotect: %v", err)
	}
	if !bytes.Equal(dec, plain) {
		t.Fatalf("round trip mismatch: %q", dec)
	}
}

func TestUnprotectRejectsGarbage(t *testing.T) {
	if _, err := Unprotect([]byte("not-a-dpapi-blob")); err == nil {
		t.Fatal("garbage input must return error")
	}
}

func TestUnprotectRejectsEmpty(t *testing.T) {
	if _, err := Unprotect(nil); err == nil {
		t.Fatal("empty input must return error")
	}
}
