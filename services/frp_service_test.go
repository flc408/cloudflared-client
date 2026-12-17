//go:build windows

package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cloudflared-client/internal/frpstore"
)

func TestFrpRenderConfigTCP(t *testing.T) {
	dir := t.TempDir()
	store := &frpstore.Store{DataDir: dir}
	srv, err := store.SaveServer("", "frp", "frp.example.net", 7000, "secret")
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := store.SaveProxy(frpstore.Proxy{
		Name: "demo-ssh", ServerID: srv.ID, Type: "tcp", LocalIP: "127.0.0.1", LocalPort: 22, RemotePort: 10022,
	})
	if err != nil {
		t.Fatal(err)
	}
	s := &FrpService{Store: store}
	path, err := s.WriteConfig(proxy.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{
		`serverAddr = "frp.example.net"`,
		`serverPort = 7000`,
		`auth.method = "token"`,
		`auth.token = "secret"`,
		`name = "demo-ssh"`,
		`type = "tcp"`,
		`localPort = 22`,
		`remotePort = 10022`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("config missing %q:\n%s", want, text)
		}
	}
	if filepath.Dir(path) != filepath.Join(dir, "frp") {
		t.Fatalf("path = %s", path)
	}
}

func TestFrpConfigPreviewMasksToken(t *testing.T) {
	store := &frpstore.Store{DataDir: t.TempDir()}
	srv, _ := store.SaveServer("", "frp", "1.2.3.4", 7000, "secret-token")
	proxy, _ := store.SaveProxy(frpstore.Proxy{Name: "web", ServerID: srv.ID, Type: "http", LocalPort: 8080, CustomDomain: "app.example.com"})
	s := &FrpService{Store: store}
	preview, err := s.ConfigPreview(proxy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(preview, "secret-token") {
		t.Fatal("preview must mask token")
	}
	if !strings.Contains(preview, `customDomains = ["app.example.com"]`) {
		t.Fatalf("preview = %s", preview)
	}
}

func TestFrpStartRequiresFrpcPath(t *testing.T) {
	store := &frpstore.Store{DataDir: t.TempDir()}
	srv, _ := store.SaveServer("", "frp", "1.2.3.4", 7000, "token")
	proxy, _ := store.SaveProxy(frpstore.Proxy{Name: "ssh", ServerID: srv.ID, Type: "tcp", LocalPort: 22, RemotePort: 10022})
	s := &FrpService{Store: store}
	if err := s.Start(proxy.ID); err == nil || !strings.Contains(err.Error(), "frpc.exe") {
		t.Fatalf("err = %v", err)
	}
}