package cfd

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestConfigJSONUsesLowerCamelFieldsForFrontend(t *testing.T) {
	c := Config{
		Tunnel:          "demo",
		CredentialsFile: `C:\x\a.json`,
		Ingress:         []Rule{{Hostname: "h", Service: "ssh://localhost:22"}},
	}
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`"tunnel":"demo"`, `"credentialsFile"`, `"ingress"`, `"hostname":"h"`, `"service":"ssh://localhost:22"`} {
		if !strings.Contains(s, want) {
			t.Fatalf("json %s missing %s", s, want)
		}
	}
}

func TestConfigJSONRoundTripFromFrontendPayload(t *testing.T) {
	payload := `{"tunnel":"demo","credentialsFile":"C:\\x.json","ingress":[{"hostname":"h","service":"ssh://localhost:22"}]}`
	var c Config
	if err := json.Unmarshal([]byte(payload), &c); err != nil {
		t.Fatal(err)
	}
	if c.Tunnel != "demo" || c.CredentialsFile != `C:\x.json` || len(c.Ingress) != 1 || c.Ingress[0].Hostname != "h" {
		t.Fatalf("frontend payload not decoded: %+v", c)
	}
}
