//go:build windows

package frpstore

import (
	"os"
	"strings"
	"testing"
)

func TestServerTokenEncrypted(t *testing.T) {
	s := &Store{DataDir: t.TempDir()}
	srv, err := s.SaveServer("", "frp", "1.2.3.4", 7000, "secret-token")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(s.path())
	if strings.Contains(string(b), "secret-token") {
		t.Fatal("token stored in plaintext")
	}
	got, token, err := s.ServerCredentials(srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Addr != "1.2.3.4" || got.Port != 7000 || token != "secret-token" {
		t.Fatalf("server=%+v token=%q", got, token)
	}
}

func TestSaveProxyValidates(t *testing.T) {
	s := &Store{DataDir: t.TempDir()}
	if _, err := s.SaveProxy(Proxy{Name: "x", ServerID: "s", Type: "tcp", LocalPort: 22}); err == nil {
		t.Fatal("tcp proxy without remote port must fail")
	}
	if _, err := s.SaveProxy(Proxy{Name: "x", ServerID: "s", Type: "http", LocalPort: 80}); err == nil {
		t.Fatal("http proxy without domain must fail")
	}
}

func TestDeleteServerRejectsWhenProxiesExist(t *testing.T) {
	s := &Store{DataDir: t.TempDir()}
	srv, _ := s.SaveServer("", "frp", "1.2.3.4", 7000, "token")
	if _, err := s.SaveProxy(Proxy{Name: "ssh", ServerID: srv.ID, Type: "tcp", LocalPort: 22, RemotePort: 2222}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteServer(srv.ID); err == nil {
		t.Fatal("must reject deleting server with proxies")
	}
}