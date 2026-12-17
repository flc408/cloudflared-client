//go:build windows

package services

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"cloudflared-client/internal/frpstore"
	"cloudflared-client/internal/store"
)

func TestFrpSetFrpcExeReportsPersistenceErrorWithoutChangingCurrent(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "settings.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	s := &FrpService{
		Store:    &frpstore.Store{DataDir: dir},
		Settings: store.Store{Dir: dir},
		FrpcExe:  `C:\old\frpc.exe`,
	}
	err := s.SetFrpcExe(`C:\new\frpc.exe`)
	if err == nil {
		t.Fatal("SetFrpcExe must report persistence failure")
	}
	if s.FrpcExe != `C:\old\frpc.exe` {
		t.Fatalf("in-memory path changed after failed save: %q", s.FrpcExe)
	}
}

func TestFrpSetFrpcExePersistsNormalizedPath(t *testing.T) {
	dir := t.TempDir()
	s := &FrpService{Store: &frpstore.Store{DataDir: dir}, Settings: store.Store{Dir: dir}}
	if err := s.SetFrpcExe(` "C:\Tools\frpc.exe" `); err != nil {
		t.Fatalf("SetFrpcExe: %v", err)
	}
	if s.FrpcExe != `C:\Tools\frpc.exe` {
		t.Fatalf("path = %q", s.FrpcExe)
	}
	st, err := s.Settings.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if st.FrpcExe != `C:\Tools\frpc.exe` {
		t.Fatalf("settings = %q", st.FrpcExe)
	}
}

func TestFrpSaveProxyRejectsRunningConfigChange(t *testing.T) {
	dir := t.TempDir()
	st := &frpstore.Store{DataDir: dir}
	srv, err := st.SaveServer("", "frp", "frp.example.net", 7000, "secret")
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := st.SaveProxy(frpstore.Proxy{
		Name: "ssh", ServerID: srv.ID, Type: "tcp", LocalIP: "127.0.0.1", LocalPort: 22, RemotePort: 10022,
	})
	if err != nil {
		t.Fatal(err)
	}
	s := &FrpService{
		Store: st,
		procs: map[string]*frpProcess{
			proxy.ID: {id: proxy.ID, startedAt: time.Now(), done: make(chan struct{}), logs: newLineRing(10)},
		},
	}
	updated := proxy
	updated.LocalPort = 2222
	if _, err := s.SaveProxy(updated); err == nil || !strings.Contains(err.Error(), "运行") {
		t.Fatalf("saving running proxy must fail clearly, got %v", err)
	}
	got, err := st.ProxyByID(proxy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.LocalPort != 22 {
		t.Fatalf("running proxy config mutated on disk: %+v", got)
	}
}

func TestFrpSaveServerRejectsRunningProxyDependency(t *testing.T) {
	dir := t.TempDir()
	st := &frpstore.Store{DataDir: dir}
	srv, err := st.SaveServer("", "frp", "frp.example.net", 7000, "secret")
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := st.SaveProxy(frpstore.Proxy{
		Name: "ssh", ServerID: srv.ID, Type: "tcp", LocalIP: "127.0.0.1", LocalPort: 22, RemotePort: 10022,
	})
	if err != nil {
		t.Fatal(err)
	}
	s := &FrpService{
		Store: st,
		procs: map[string]*frpProcess{
			proxy.ID: {id: proxy.ID, startedAt: time.Now(), done: make(chan struct{}), logs: newLineRing(10)},
		},
	}
	if err := s.SaveServer(srv.ID, srv.Name, "other.example.net", 7001, ""); err == nil || !strings.Contains(err.Error(), "运行") {
		t.Fatalf("editing server used by running proxy must fail clearly, got %v", err)
	}
	got, _, err := st.ServerCredentials(srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Addr != "frp.example.net" || got.Port != 7000 {
		t.Fatalf("server mutated on disk: %+v", got)
	}
}

func TestFrpListProxiesConcurrentMapAccessSafe(t *testing.T) {
	dir := t.TempDir()
	st := &frpstore.Store{DataDir: dir}
	srv, err := st.SaveServer("", "frp", "frp.example.net", 7000, "secret")
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := st.SaveProxy(frpstore.Proxy{
		Name: "ssh", ServerID: srv.ID, Type: "tcp", LocalIP: "127.0.0.1", LocalPort: 22, RemotePort: 10022,
	})
	if err != nil {
		t.Fatal(err)
	}
	s := &FrpService{Store: st, procs: map[string]*frpProcess{}}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			s.mu.Lock()
			if i%2 == 0 {
				s.procs[proxy.ID] = &frpProcess{id: proxy.ID, startedAt: time.Now(), done: make(chan struct{}), logs: newLineRing(10)}
			} else {
				delete(s.procs, proxy.ID)
			}
			s.mu.Unlock()
		}
	}()
	for i := 0; i < 200; i++ {
		if _, err := s.ListProxies(); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()
}
