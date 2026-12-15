//go:build windows

package services

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"cloudflared-client/internal/runner"
	"cloudflared-client/internal/store"
)

func TestTunnelListLoadsTunnelsAndDNSCountsConcurrently(t *testing.T) {
	dir := t.TempDir()
	certPath := writeServiceOriginCert(t, dir, "zone123", "token")
	configPath := filepath.Join(dir, "config.yml")
	listStarted := make(chan struct{})
	dnsStarted := make(chan struct{})
	release := make(chan struct{})
	var onceList, onceDNS sync.Once
	r := &scriptedRunner{handler: func(args []string) runner.Result {
		for _, a := range args {
			if a == "list" {
				onceList.Do(func() { close(listStarted) })
				<-release
				return runner.Result{Stdout: "[]"}
			}
		}
		return runner.Result{}
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		onceDNS.Do(func() { close(dnsStarted) })
		<-release
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success":     true,
			"result":      []any{},
			"result_info": map[string]int{"total_pages": 1},
		})
	}))
	defer srv.Close()
	s := &TunnelService{Exe: "cf", CertPath: certPath, ConfigPath: configPath, APIBase: srv.URL, R: r, Store: store.Store{Dir: t.TempDir()}}
	done := make(chan error, 1)
	go func() {
		_, err := s.List()
		done <- err
	}()
	released := false
	releaseAll := func() {
		if !released {
			released = true
			close(release)
		}
	}
	defer releaseAll()
	select {
	case <-listStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("ListTunnels did not start")
	}
	select {
	case <-dnsStarted:
	case <-time.After(500 * time.Millisecond):
		releaseAll()
		<-done
		t.Fatal("RouteHostnames waited for ListTunnels instead of running in parallel")
	}
	releaseAll()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("List: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("List did not finish")
	}
}
