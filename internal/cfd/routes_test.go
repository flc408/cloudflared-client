package cfd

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
	"testing"
)

func writeTestOriginCert(t *testing.T, zoneID, token string) string {
	t.Helper()
	payload, _ := json.Marshal(map[string]string{
		"zoneID":   zoneID,
		"accountID": "acc",
		"apiToken": token,
	})
	encoded := base64.StdEncoding.EncodeToString(payload)
	path := filepath.Join(t.TempDir(), "cert.pem")
	content := "-----BEGIN ARGO TUNNEL TOKEN-----\n" + encoded + "\n-----END ARGO TUNNEL TOKEN-----\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRouteHostnamesFiltersTunnelCNAMEs(t *testing.T) {
	const tunnelID = "11111111-1111-1111-1111-111111111111"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/zones/zone123/dns_records" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.URL.Query().Get("type") != "CNAME" {
			t.Errorf("type = %s", r.URL.Query().Get("type"))
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("auth = %s", r.Header.Get("Authorization"))
		}
		page := r.URL.Query().Get("page")
		w.Header().Set("Content-Type", "application/json")
		if page == "1" {
			_, _ = w.Write([]byte(`{
  "success": true,
  "result": [
    {"name":"api.example.net","type":"CNAME","content":"11111111-1111-1111-1111-111111111111.cfargotunnel.com"},
    {"name":"blog.example.net","type":"CNAME","content":"demo.pages.dev"}
  ],
  "result_info": {"page":1,"per_page":100,"total_pages":2}
}`))
			return
		}
		_, _ = w.Write([]byte(`{
  "success": true,
  "result": [
    {"name":"ssh.example.net","type":"CNAME","content":"11111111-1111-1111-1111-111111111111.cfargotunnel.com."}
  ],
  "result_info": {"page":2,"per_page":100,"total_pages":2}
}`))
	}))
	defer srv.Close()

	c := Client{CertPath: writeTestOriginCert(t, "zone123", "test-token"), APIBase: srv.URL}
	got, err := c.RouteHostnames(context.Background())
	if err != nil {
		t.Fatalf("RouteHostnames: %v", err)
	}
	want := map[string][]string{
		tunnelID: {"api.example.net", "ssh.example.net"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestRouteHostnamesReportsAPIErrorWithoutLeakingToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":false,"errors":[{"message":"bad zone"}],"result":[]}`))
	}))
	defer srv.Close()

	c := Client{CertPath: writeTestOriginCert(t, "zone123", "super-secret-token"), APIBase: srv.URL}
	_, err := c.RouteHostnames(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "bad zone") {
		t.Fatalf("error = %v", err)
	}
	if strings.Contains(err.Error(), "super-secret-token") {
		t.Fatalf("error leaked token: %v", err)
	}
}

func TestZoneNamesCombinesZoneDetailAndAccountZones(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("auth = %s", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/zones/zone123":
			_, _ = w.Write([]byte(`{"success":true,"result":{"name":"example.net"}}`))
		case "/zones":
			if r.URL.Query().Get("account.id") != "acc" {
				t.Errorf("account.id = %s", r.URL.Query().Get("account.id"))
			}
			switch r.URL.Query().Get("page") {
			case "1":
				_, _ = w.Write([]byte(`{
  "success": true,
  "result": [{"name":"Beta.Example.com"}],
  "result_info": {"total_pages": 2}
}`))
			case "2":
				_, _ = w.Write([]byte(`{
  "success": true,
  "result": [{"name":"alpha.example.com"}, {"name":"beta.example.com"}],
  "result_info": {"total_pages": 2}
}`))
			default:
				t.Errorf("unexpected page %s", r.URL.Query().Get("page"))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := Client{CertPath: writeTestOriginCert(t, "zone123", "test-token"), APIBase: srv.URL}
	got, err := c.ZoneNames(context.Background())
	if err != nil {
		t.Fatalf("ZoneNames: %v", err)
	}
	want := []string{"alpha.example.com", "beta.example.com", "example.net"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestZoneNamesFallsBackToZoneDetailWhenListDenied(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/zones/zone123":
			_, _ = w.Write([]byte(`{"success":true,"result":{"name":"example.net"}}`))
		case "/zones":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"message":"zone list not allowed"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := Client{CertPath: writeTestOriginCert(t, "zone123", "super-secret-token"), APIBase: srv.URL}
	got, err := c.ZoneNames(context.Background())
	if err != nil {
		t.Fatalf("ZoneNames: %v", err)
	}
	if !reflect.DeepEqual(got, []string{"example.net"}) {
		t.Fatalf("got %#v", got)
	}
}

func TestZoneNamesReportsErrorWithoutLeakingToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":false,"errors":[{"message":"invalid origin token"}],"result":[]}`))
	}))
	defer srv.Close()

	c := Client{CertPath: writeTestOriginCert(t, "zone123", "super-secret-token"), APIBase: srv.URL}
	_, err := c.ZoneNames(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "invalid origin token") {
		t.Fatalf("error = %v", err)
	}
	if strings.Contains(err.Error(), "super-secret-token") {
		t.Fatalf("error leaked token: %v", err)
	}
}
