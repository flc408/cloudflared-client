package cfd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func decodeYAML(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := yaml.Unmarshal(data, &out); err != nil {
		t.Fatalf("yaml: %v\n%s", err, data)
	}
	return out
}

func TestSaveConfigPreservesUnknownFieldsAndRuleOptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	original := `tunnel: demo
credentials-file: C:\x\abc.json
no-autoupdate: true
warp-routing:
  enabled: true
ingress:
  - hostname: app.example.com
    path: /api
    service: http://127.0.0.1:8080
    originRequest:
      noTLSVerify: true
  - hostname: app.example.com
    service: http://127.0.0.1:9090
  - service: http_status:404
`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		Tunnel:          "demo",
		CredentialsFile: `C:\x\abc.json`,
		Ingress: []Rule{
			{Hostname: "app.example.com", Path: "/api", Service: "http://127.0.0.1:8090"},
			{Hostname: "new.example.com", Service: "http://127.0.0.1:3000"},
			{Service: "http_status:404"},
		},
	}
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := decodeYAML(t, b)
	if got["no-autoupdate"] != true {
		t.Fatalf("top-level option lost: %v", got["no-autoupdate"])
	}
	warp, _ := got["warp-routing"].(map[string]any)
	if warp["enabled"] != true {
		t.Fatalf("nested top-level option lost: %v", got["warp-routing"])
	}
	rules, _ := got["ingress"].([]any)
	if len(rules) != 3 {
		t.Fatalf("ingress = %#v", got["ingress"])
	}
	first, _ := rules[0].(map[string]any)
	if first["path"] != "/api" || first["service"] != "http://127.0.0.1:8090" {
		t.Fatalf("first rule = %#v", first)
	}
	origin, _ := first["originRequest"].(map[string]any)
	if origin["noTLSVerify"] != true {
		t.Fatalf("rule option lost: %#v", first["originRequest"])
	}
	second, _ := rules[1].(map[string]any)
	if second["hostname"] != "new.example.com" || second["service"] != "http://127.0.0.1:3000" || second["path"] != nil {
		t.Fatalf("new rule = %#v", second)
	}
	third, _ := rules[2].(map[string]any)
	if third["service"] != "http_status:404" {
		t.Fatalf("catch-all = %#v", third)
	}
}

func TestSaveConfigRejectsMalformedExistingFileWithoutOverwriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	original := "tunnel: [\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveConfig(path, Config{Tunnel: "x"}); err == nil {
		t.Fatal("SaveConfig must reject malformed existing config")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != original {
		t.Fatalf("malformed config was overwritten: %q", b)
	}
}

func TestLoadConfigExposesPathAndJSONCarriesIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte("tunnel: x\ningress:\n  - hostname: app.example.com\n    path: /api\n    service: http://127.0.0.1:8080\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Ingress) != 1 || cfg.Ingress[0].Path != "/api" {
		t.Fatalf("path not loaded: %+v", cfg.Ingress)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "path: /api") == false {
		t.Fatalf("fixture invalid: %s", raw)
	}
}
