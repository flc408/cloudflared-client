//go:build windows

package services

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"cloudflared-client/internal/accounts"
	"cloudflared-client/internal/cfd"
	"cloudflared-client/internal/runner"
	"cloudflared-client/internal/store"
)

const (
	alphaID = "11111111-1111-1111-1111-111111111111"
	betaID  = "22222222-2222-2222-2222-222222222222"
)

func writeCertWithAccount(t *testing.T, dir, accountID, zoneID string) string {
	t.Helper()
	payload, _ := json.Marshal(map[string]string{"accountID": accountID, "zoneID": zoneID, "apiToken": "token"})
	path := filepath.Join(dir, "cert.pem")
	content := "-----BEGIN ARGO TUNNEL TOKEN-----\n" + base64.StdEncoding.EncodeToString(payload) + "\n-----END ARGO TUNNEL TOKEN-----\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func twoTunnelListJSON(t *testing.T) string {
	t.Helper()
	b, _ := json.Marshal([]map[string]any{
		{"id": alphaID, "name": "alpha", "created_at": "2026-12-15T08:00:00Z", "connections": []any{}},
		{"id": betaID, "name": "beta", "created_at": "2026-12-15T08:00:00Z", "connections": []any{}},
	})
	return string(b)
}

func isolatedService(t *testing.T, dir, zoneID string, dnsRecords []map[string]string) *TunnelService {
	t.Helper()
	certPath := writeCertWithAccount(t, dir, alphaID, zoneID)
	configPath := filepath.Join(dir, "config.yml")
	srv := dnsServer(t, zoneID, dnsRecords)
	r := &scriptedRunner{handler: func(args []string) runner.Result {
		for _, a := range args {
			if a == "list" {
				return runner.Result{Stdout: twoTunnelListJSON(t)}
			}
		}
		return runner.Result{}
	}}
	return &TunnelService{Exe: "cf", CertPath: certPath, ConfigPath: configPath, APIBase: srv.URL, R: r, Store: store.Store{Dir: t.TempDir()}}
}

func TestTunnelListIsolatesPerTunnelConfigAndReportsAccount(t *testing.T) {
	legacy := t.TempDir()
	writeCertWithAccount(t, legacy, alphaID, "zone123")
	legacyCfg := cfd.Config{
		Tunnel: "alpha",
		Ingress: []cfd.Rule{
			{Hostname: "alpha.example.com", Service: "http://127.0.0.1:3000"},
			{Service: "http_status:404"},
		},
	}
	if err := cfd.SaveConfig(filepath.Join(legacy, "config.yml"), legacyCfg); err != nil {
		t.Fatal(err)
	}
	profiles := accounts.New(t.TempDir(), legacy)
	active, err := profiles.Active()
	if err != nil {
		t.Fatal(err)
	}
	if active.ID != alphaID {
		t.Fatalf("active = %+v", active)
	}
	srv := dnsServer(t, "zone123", []map[string]string{
		{"name": "alpha.example.com", "type": "CNAME", "content": alphaID + ".cfargotunnel.com"},
		{"name": "beta.example.com", "type": "CNAME", "content": betaID + ".cfargotunnel.com"},
	})
	r := &scriptedRunner{handler: func(args []string) runner.Result {
		for _, a := range args {
			if a == "list" {
				return runner.Result{Stdout: twoTunnelListJSON(t)}
			}
		}
		return runner.Result{}
	}}
	s := &TunnelService{Exe: "cf", APIBase: srv.URL, R: r, Store: store.Store{Dir: t.TempDir()}, Profiles: profiles}
	if err := s.BindRoute("beta", "beta.example.com", "8080"); err != nil {
		t.Fatalf("BindRoute beta: %v", err)
	}
	if cfg, err := cfd.LoadConfig(active.ConfigPath); err != nil || cfg.Tunnel != "alpha" || len(cfg.Ingress) != 2 || cfg.Ingress[0].Hostname != "alpha.example.com" {
		t.Fatalf("alpha config was modified: %+v err=%v", cfg, err)
	}
	betaPath := filepath.Join(filepath.Dir(active.ConfigPath), "tunnels", "beta.yml")
	betaCfg, err := cfd.LoadConfig(betaPath)
	if err != nil {
		t.Fatalf("beta config missing at %s: %v", betaPath, err)
	}
	if betaCfg.Tunnel != "beta" || len(betaCfg.Ingress) != 2 || betaCfg.Ingress[0].Hostname != "beta.example.com" || betaCfg.Ingress[0].Service != "http://127.0.0.1:8080" {
		t.Fatalf("beta config = %+v", betaCfg)
	}
	if betaCfg.CredentialsFile != filepath.Join(legacy, betaID+".json") {
		t.Fatalf("beta credentials = %q", betaCfg.CredentialsFile)
	}
	list, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if list.AccountID != alphaID {
		t.Fatalf("accountId = %q", list.AccountID)
	}
	byName := map[string][]TunnelRoute{}
	for _, tv := range list.Tunnels {
		byName[tv.Name] = tv.Routes
	}
	if !reflect.DeepEqual(byName["alpha"], []TunnelRoute{{Hostname: "alpha.example.com", Service: "http://127.0.0.1:3000", DNSBound: true}}) {
		t.Fatalf("alpha routes = %+v", byName["alpha"])
	}
	if !reflect.DeepEqual(byName["beta"], []TunnelRoute{{Hostname: "beta.example.com", Service: "http://127.0.0.1:8080", DNSBound: true}}) {
		t.Fatalf("beta routes = %+v", byName["beta"])
	}
}

func TestTunnelPathRulesPreservedAndEditedByPath(t *testing.T) {
	dir := t.TempDir()
	raw := `tunnel: alpha
credentials-file: C:\mock\cred.json
ingress:
  - hostname: app.example.com
    path: /api
    service: http://127.0.0.1:3000
    originRequest:
      noTLSVerify: true
  - hostname: app.example.com
    path: /admin
    service: http://127.0.0.1:3001
  - service: http_status:404
`
	if err := os.WriteFile(filepath.Join(dir, "config.yml"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	s := isolatedService(t, dir, "zone123", []map[string]string{
		{"name": "app.example.com", "type": "CNAME", "content": alphaID + ".cfargotunnel.com"},
	})
	if err := s.BindRoutePath("alpha", "app.example.com", "/api", "4000"); err != nil {
		t.Fatalf("BindRoutePath: %v", err)
	}
	cfg, err := cfd.LoadConfig(filepath.Join(dir, "config.yml"))
	if err != nil {
		t.Fatal(err)
	}
	want := []cfd.Rule{
		{Hostname: "app.example.com", Path: "/api", Service: "http://127.0.0.1:4000"},
		{Hostname: "app.example.com", Path: "/admin", Service: "http://127.0.0.1:3001"},
		{Service: "http_status:404"},
	}
	if !reflect.DeepEqual(cfg.Ingress, want) {
		t.Fatalf("ingress = %+v", cfg.Ingress)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "config.yml"))
	if !strings.Contains(string(b), "noTLSVerify: true") {
		t.Fatalf("rule options lost:\n%s", b)
	}
	if err := s.BindRoute("alpha", "app.example.com", "5000"); err != nil {
		t.Fatalf("BindRoute host: %v", err)
	}
	cfg, err = cfd.LoadConfig(filepath.Join(dir, "config.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Ingress) != 4 || cfg.Ingress[0].Path != "/api" || cfg.Ingress[1].Path != "/admin" || cfg.Ingress[2].Hostname != "app.example.com" || cfg.Ingress[2].Path != "" || cfg.Ingress[2].Service != "http://127.0.0.1:5000" || cfg.Ingress[3].Service != "http_status:404" {
		t.Fatalf("path rules were overwritten: %+v", cfg.Ingress)
	}
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	var routes []TunnelRoute
	for _, tv := range list.Tunnels {
		if tv.Name == "alpha" {
			routes = tv.Routes
		}
	}
	if len(routes) != 3 {
		t.Fatalf("routes = %+v", routes)
	}
	if routes[0].Path != "/api" || routes[0].Service != "http://127.0.0.1:4000" || !routes[0].DNSBound {
		t.Fatalf("route[0] = %+v", routes[0])
	}
	if routes[1].Path != "/admin" || routes[1].Service != "http://127.0.0.1:3001" || !routes[1].DNSBound {
		t.Fatalf("route[1] = %+v", routes[1])
	}
	if routes[2].Path != "" || routes[2].Service != "http://127.0.0.1:5000" || !routes[2].DNSBound {
		t.Fatalf("route[2] = %+v", routes[2])
	}
}

func TestTunnelBindRouteRejectsInvalidPath(t *testing.T) {
	dir := t.TempDir()
	s := isolatedService(t, dir, "zone123", nil)
	if err := s.BindRoutePath("alpha", "app.example.com", "api", "8080"); err == nil {
		t.Fatal("path without leading slash must be rejected")
	}
	if err := s.BindRoutePath("alpha", "app.example.com", "/bad path", "8080"); err == nil {
		t.Fatal("path with whitespace must be rejected")
	}
}
