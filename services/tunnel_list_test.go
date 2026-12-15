//go:build windows

package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"cloudflared-client/internal/cfd"
	"cloudflared-client/internal/runner"
	"cloudflared-client/internal/store"
)

type scriptedRunner struct {
	mu      sync.Mutex
	calls   [][]string
	handler func(args []string) runner.Result
}

func (r *scriptedRunner) Run(_ context.Context, _ string, args []string, _ []string) (runner.Result, error) {
	r.mu.Lock()
	r.calls = append(r.calls, append([]string(nil), args...))
	h := r.handler
	r.mu.Unlock()
	return h(args), nil
}

func (r *scriptedRunner) Inherit(context.Context, string, []string, []string) error { return nil }

func (r *scriptedRunner) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

func writeServiceOriginCert(t *testing.T, dir, zoneID, token string) string {
	t.Helper()
	payload, _ := json.Marshal(map[string]string{"zoneID": zoneID, "apiToken": token})
	path := filepath.Join(dir, "cert.pem")
	content := "-----BEGIN ARGO TUNNEL TOKEN-----\n" + base64.StdEncoding.EncodeToString(payload) + "\n-----END ARGO TUNNEL TOKEN-----\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func dnsServer(t *testing.T, zoneID string, records []map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/zones/"+zoneID+"/dns_records" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success":     true,
			"result":      records,
			"result_info": map[string]int{"total_pages": 1},
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func tunnelListJSON(t *testing.T) string {
	t.Helper()
	b, _ := json.Marshal([]map[string]any{{
		"id":          "11111111-1111-1111-1111-111111111111",
		"name":        "demo",
		"created_at":  "2026-12-15T08:56:59Z",
		"connections": []any{},
	}})
	return string(b)
}

func TestTunnelListMergesDNSDomainsAndIngressRules(t *testing.T) {
	dir := t.TempDir()
	certPath := writeServiceOriginCert(t, dir, "zone123", "token")
	configPath := filepath.Join(dir, "config.yml")
	cfg := cfd.Config{
		Tunnel:          "demo",
		CredentialsFile: `C:\x\11111111-1111-1111-1111-111111111111.json`,
		Ingress: []cfd.Rule{
			{Hostname: "123.com.example.net", Service: "http://127.0.0.1:8080"},
			{Service: "http_status:404"},
		},
	}
	if err := cfd.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	srv := dnsServer(t, "zone123", []map[string]string{
		{"name": "123.com.example.net", "type": "CNAME", "content": "11111111-1111-1111-1111-111111111111.cfargotunnel.com"},
		{"name": "unconfigured.example.net", "type": "CNAME", "content": "11111111-1111-1111-1111-111111111111.cfargotunnel.com"},
	})
	r := &scriptedRunner{handler: func(args []string) runner.Result {
		return runner.Result{Stdout: tunnelListJSON(t)}
	}}
	s := &TunnelService{Exe: "cf", CertPath: certPath, ConfigPath: configPath, APIBase: srv.URL, R: r, Store: store.Store{Dir: t.TempDir()}}

	got, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got.Tunnels) != 1 {
		t.Fatalf("tunnels = %+v", got.Tunnels)
	}
	routes := got.Tunnels[0].Routes
	if len(routes) != 2 {
		t.Fatalf("routes = %+v", routes)
	}
	if routes[0].Hostname != "123.com.example.net" || routes[0].Service != "http://127.0.0.1:8080" || !routes[0].DNSBound {
		t.Fatalf("route[0] = %+v", routes[0])
	}
	if routes[1].Hostname != "unconfigured.example.net" || routes[1].Service != "" || !routes[1].DNSBound {
		t.Fatalf("route[1] = %+v", routes[1])
	}
}

func TestBindRouteWritesIngressAndRoutesDNS(t *testing.T) {
	dir := t.TempDir()
	certPath := writeServiceOriginCert(t, dir, "zone123", "token")
	configPath := filepath.Join(dir, "config.yml")
	if err := cfd.SaveConfig(configPath, cfd.Config{
		Tunnel: "demo",
		Ingress: []cfd.Rule{
			{Hostname: "old.example.net", Service: "http://127.0.0.1:3000"},
			{Service: "http_status:404"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	srv := dnsServer(t, "zone123", nil)
	r := &scriptedRunner{handler: func(args []string) runner.Result {
		for _, a := range args {
			if a == "list" {
				return runner.Result{Stdout: tunnelListJSON(t)}
			}
		}
		return runner.Result{}
	}}
	s := &TunnelService{Exe: "cf", CertPath: certPath, ConfigPath: configPath, APIBase: srv.URL, R: r, Store: store.Store{Dir: t.TempDir()}}

	if err := s.BindRoute("demo", "app.example.net", "8080"); err != nil {
		t.Fatalf("BindRoute: %v", err)
	}
	cfg, err := cfd.LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tunnel != "demo" {
		t.Fatalf("tunnel = %q", cfg.Tunnel)
	}
	if cfg.CredentialsFile != filepath.Join(dir, "11111111-1111-1111-1111-111111111111.json") {
		t.Fatalf("credentials = %q", cfg.CredentialsFile)
	}
	want := []cfd.Rule{
		{Hostname: "old.example.net", Service: "http://127.0.0.1:3000"},
		{Hostname: "app.example.net", Service: "http://127.0.0.1:8080"},
		{Service: "http_status:404"},
	}
	if !reflect.DeepEqual(cfg.Ingress, want) {
		t.Fatalf("ingress = %+v, want %+v", cfg.Ingress, want)
	}
	foundRoute := false
	for _, call := range r.calls {
		if strings.Contains(strings.Join(call, " "), "route dns") {
			foundRoute = true
		}
	}
	if !foundRoute {
		t.Fatalf("route dns was not called: %+v", r.calls)
	}
}

func TestBindRouteUpdatesExistingHostWithoutRoutingDNSAgain(t *testing.T) {
	dir := t.TempDir()
	certPath := writeServiceOriginCert(t, dir, "zone123", "token")
	configPath := filepath.Join(dir, "config.yml")
	if err := cfd.SaveConfig(configPath, cfd.Config{
		Tunnel: "demo",
		Ingress: []cfd.Rule{
			{Hostname: "123.com.example.net", Service: "http://127.0.0.1:8080"},
			{Service: "http_status:404"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	srv := dnsServer(t, "zone123", []map[string]string{
		{"name": "123.com.example.net", "type": "CNAME", "content": "11111111-1111-1111-1111-111111111111.cfargotunnel.com"},
	})
	r := &scriptedRunner{handler: func(args []string) runner.Result {
		for _, a := range args {
			if a == "list" {
				return runner.Result{Stdout: tunnelListJSON(t)}
			}
		}
		return runner.Result{}
	}}
	s := &TunnelService{Exe: "cf", CertPath: certPath, ConfigPath: configPath, APIBase: srv.URL, R: r, Store: store.Store{Dir: t.TempDir()}}

	if err := s.BindRoute("demo", "123.com.example.net", "127.0.0.1:9000"); err != nil {
		t.Fatalf("BindRoute: %v", err)
	}
	for _, call := range r.calls {
		if strings.Contains(strings.Join(call, " "), "route dns") {
			t.Fatalf("should not route DNS again: %+v", call)
		}
	}
	cfg, err := cfd.LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Ingress) != 2 || cfg.Ingress[0].Service != "http://127.0.0.1:9000" {
		t.Fatalf("ingress = %+v", cfg.Ingress)
	}
}

func TestDomainSuffixesUsesActiveAccountCert(t *testing.T) {
	dir := t.TempDir()
	payload, _ := json.Marshal(map[string]string{"accountID": "acc", "zoneID": "zone123", "apiToken": "token"})
	certPath := filepath.Join(dir, "cert.pem")
	content := "-----BEGIN ARGO TUNNEL TOKEN-----\n" + base64.StdEncoding.EncodeToString(payload) + "\n-----END ARGO TUNNEL TOKEN-----\n"
	if err := os.WriteFile(certPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/zones/zone123":
			_, _ = w.Write([]byte(`{"success":true,"result":{"name":"example.net"}}`))
		case "/zones":
			_, _ = w.Write([]byte(`{"success":true,"result":[{"name":"alpha.example.com"}],"result_info":{"total_pages":1}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s := &TunnelService{CertPath: certPath, APIBase: srv.URL}
	got, err := s.DomainSuffixes()
	if err != nil {
		t.Fatalf("DomainSuffixes: %v", err)
	}
	want := []string{"alpha.example.com", "example.net"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestBindRouteUsesIsolatedCLIConfigAndTunnelID(t *testing.T) {
	dir := t.TempDir()
	certPath := writeServiceOriginCert(t, dir, "zone123", "token")
	configPath := filepath.Join(dir, "config.yml")
	const tunnelID = "22222222-2222-2222-2222-222222222222"
	srv := dnsServer(t, "zone123", nil)
	r := &scriptedRunner{handler: func(args []string) runner.Result {
		for _, a := range args {
			if a == "list" {
				return runner.Result{Stdout: `[{"id":"` + tunnelID + `","name":"demo","created_at":"2026-12-15T15:22:38Z","connections":[]}]`}
			}
		}
		return runner.Result{}
	}}
	s := &TunnelService{Exe: "cf", CertPath: certPath, ConfigPath: configPath, APIBase: srv.URL, R: r, Store: store.Store{Dir: t.TempDir()}}
	if err := s.BindRoute("demo", "app.example.net", "8080"); err != nil {
		t.Fatalf("BindRoute: %v", err)
	}
	var routeCall []string
	for _, call := range r.calls {
		joined := strings.Join(call, " ")
		if !strings.Contains(joined, "--origincert "+certPath) {
			t.Fatalf("call missing active cert: %+v", call)
		}
		cfgPath := ""
		for i := 0; i+1 < len(call); i++ {
			if call[i] == "--config" {
				cfgPath = call[i+1]
			}
		}
		if cfgPath == "" || cfgPath == configPath {
			t.Fatalf("expected isolated cli config, got %q in %+v", cfgPath, call)
		}
		body, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatalf("isolated cli config missing: %v", err)
		}
		if strings.Contains(string(body), "tunnel:") || strings.Contains(string(body), "credentials-file:") {
			t.Fatalf("isolated cli config is not neutral: %q", string(body))
		}
		if strings.Contains(joined, "route dns") {
			routeCall = call
		}
	}
	if routeCall == nil {
		t.Fatalf("route dns was not called: %+v", r.calls)
	}
	idx := -1
	for i, a := range routeCall {
		if a == "dns" {
			idx = i
		}
	}
	if idx < 0 || idx+2 >= len(routeCall) || routeCall[idx+1] != tunnelID || routeCall[idx+2] != "app.example.net" {
		t.Fatalf("route dns should use current account tunnel id, got %+v", routeCall)
	}
	cfg, err := cfd.LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tunnel != "demo" || cfg.CredentialsFile != filepath.Join(dir, tunnelID+".json") {
		t.Fatalf("cfg = %+v", cfg)
	}
}
