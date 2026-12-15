//go:build windows

package cloudns

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestStoreEncryptsPassword(t *testing.T) {
	s := &Store{DataDir: t.TempDir()}
	acc, err := s.Save("测试", "123", "demo-password")
	if err != nil {
		t.Fatal(err)
	}
	if acc.ID == "" || acc.Name != "测试" || acc.AuthID != "123" {
		t.Fatalf("account = %+v", acc)
	}
	b, err := os.ReadFile(s.path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "demo-password") {
		t.Fatal("password must not be stored in plaintext")
	}
	authID, password, err := s.Credentials(acc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if authID != "123" || password != "demo-password" {
		t.Fatalf("credentials = %q %q", authID, password)
	}
}

func TestClientListRecordsParsesObjectResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dns/records.json" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.PostForm.Get("auth-id") != "123" || r.PostForm.Get("auth-password") != "pw" || r.PostForm.Get("domain-name") != "example.com" {
			t.Errorf("form = %s", r.PostForm.Encode())
		}
		_, _ = w.Write([]byte(`{
  "111": {"host":"www","type":"CNAME","record":"target.example.net","ttl":"3600","status":"1"},
  "112": {"host":"@","type":"A","record":"1.2.3.4","ttl":"3600","status":"1"}
}`))
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	records, err := c.ListRecords(context.Background(), "123", "pw", "example.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("records = %+v", records)
	}
	if records[0].ID == "" || records[0].Host != "www" || records[0].Target != "target.example.net" || records[0].TTL != 3600 {
		t.Fatalf("record = %+v", records[0])
	}
}

func TestClientAddAndDeleteCNAME(t *testing.T) {
	var added, deleted bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		q := r.PostForm
		switch r.URL.Path {
		case "/dns/add-record.json":
			added = true
			for k, want := range map[string]string{
				"auth-id": "123", "auth-password": "pw", "domain-name": "example.com",
				"record-type": "CNAME", "host": "www", "record": "target.example.net", "ttl": "3600",
			} {
				if q.Get(k) != want {
					t.Errorf("%s = %q, want %q", k, q.Get(k), want)
				}
			}
			_, _ = w.Write([]byte(`{"status":"Success","statusDescription":"Record added successfully"}`))
		case "/dns/delete-record.json":
			deleted = true
			if q.Get("record-id") != "111" {
				t.Errorf("record-id = %q", q.Get("record-id"))
			}
			_, _ = w.Write([]byte(`{"status":"Success"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	if err := c.AddCNAME(context.Background(), "123", "pw", "example.com", "www", "target.example.net", 3600); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteRecord(context.Background(), "123", "pw", "example.com", "111"); err != nil {
		t.Fatal(err)
	}
	if !added || !deleted {
		t.Fatalf("added=%v deleted=%v", added, deleted)
	}
}

func TestClientReportsStatusFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"Failed","statusDescription":"Invalid authentication"}`))
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	_, err := c.ListRecords(context.Background(), "bad", "bad", "example.com")
	if err == nil || !strings.Contains(err.Error(), "Invalid authentication") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "auth-password") {
		t.Fatal("error must not echo credential parameters")
	}
}
func TestClientListZones(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dns/list-zones.json" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.PostForm.Get("auth-id") != "123" || r.PostForm.Get("auth-password") != "pw" {
			t.Errorf("form = %s", r.PostForm.Encode())
		}
		_, _ = w.Write([]byte(`["example.com","Demo.ORG"]`))
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	zones, err := c.ListZones(context.Background(), "123", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(zones, ",") != "demo.org,example.com" {
		t.Fatalf("zones = %v", zones)
	}
}

func TestClientListZonesReportsFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"Failed","statusDescription":"Invalid authentication"}`))
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	_, err := c.ListZones(context.Background(), "bad", "bad")
	if err == nil || !strings.Contains(err.Error(), "Invalid authentication") {
		t.Fatalf("err = %v", err)
	}
}
