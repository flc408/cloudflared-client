//go:build windows

package accounts

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func writeCert(t *testing.T, dir, accountID, zoneID string) string {
	t.Helper()
	payload, _ := json.Marshal(map[string]string{"accountID": accountID, "zoneID": zoneID, "apiToken": "token"})
	path := filepath.Join(dir, "cert.pem")
	content := "-----BEGIN ARGO TUNNEL TOKEN-----\n" + base64.StdEncoding.EncodeToString(payload) + "\n-----END ARGO TUNNEL TOKEN-----\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOpenBootstrapsLegacyAccount(t *testing.T) {
	legacy := t.TempDir()
	writeCert(t, legacy, "acc-legacy", "zone-legacy")
	s := New(t.TempDir(), legacy)
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("accounts = %+v", list)
	}
	got := list[0]
	if got.ID != "acc-legacy" || got.Name == "" || got.CertPath != filepath.Join(legacy, "cert.pem") || !got.Legacy {
		t.Fatalf("legacy account = %+v", got)
	}
	active, err := s.Active()
	if err != nil {
		t.Fatal(err)
	}
	if active.ID != got.ID {
		t.Fatalf("active = %+v", active)
	}
}

func TestImportCopiesCertAndTunnelCredentials(t *testing.T) {
	legacy := t.TempDir()
	writeCert(t, legacy, "acc-legacy", "zone-legacy")
	source := t.TempDir()
	certPath := writeCert(t, source, "acc-new", "zone-new")
	if err := os.WriteFile(filepath.Join(source, "11111111-1111-1111-1111-111111111111.json"), []byte(`{"TunnelID":"11111111-1111-1111-1111-111111111111","TunnelSecret":"secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "notes.json"), []byte(`{"hello":"world"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(t.TempDir(), legacy)
	acc, err := s.Import(certPath, "第二个账号")
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if acc.ID != "acc-new" || acc.Name != "第二个账号" || acc.Legacy {
		t.Fatalf("account = %+v", acc)
	}
	if _, err := os.Stat(acc.CertPath); err != nil {
		t.Fatalf("copied cert missing: %v", err)
	}
	cred := filepath.Join(filepath.Dir(acc.CertPath), "11111111-1111-1111-1111-111111111111.json")
	if _, err := os.Stat(cred); err != nil {
		t.Fatalf("credentials not copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(acc.CertPath), "notes.json")); !os.IsNotExist(err) {
		t.Fatal("unrelated json must not be copied")
	}
	active, _ := s.Active()
	if active.ID != "acc-new" {
		t.Fatalf("active = %+v", active)
	}
	list, _ := s.List()
	for _, a := range list {
		if a.CertPath == filepath.Join(source, "cert.pem") {
			t.Fatal("must copy cert, not reference source")
		}
	}
}

func TestSetActiveRejectsUnknownAccount(t *testing.T) {
	legacy := t.TempDir()
	writeCert(t, legacy, "acc-legacy", "zone-legacy")
	s := New(t.TempDir(), legacy)
	if err := s.SetActive("missing"); err == nil {
		t.Fatal("SetActive must reject unknown id")
	}
}

func TestImportSameAccountPersistsRenamedAccount(t *testing.T) {
	legacy := t.TempDir()
	writeCert(t, legacy, "acc-legacy", "zone-legacy")
	source := t.TempDir()
	certPath := writeCert(t, source, "acc-new", "zone-new")
	s := New(t.TempDir(), legacy)
	if _, err := s.Import(certPath, "旧名称"); err != nil {
		t.Fatalf("first Import: %v", err)
	}
	if _, err := s.Import(certPath, "新名称"); err != nil {
		t.Fatalf("second Import: %v", err)
	}
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	var found int
	for _, a := range list {
		if a.ID == "acc-new" {
			found++
			if a.Name != "新名称" {
				t.Fatalf("renamed account name = %q, want %q", a.Name, "新名称")
			}
		}
	}
	if found != 1 {
		t.Fatalf("acc-new count = %d, list = %+v", found, list)
	}
	got, err := s.AccountByID("acc-new")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "新名称" {
		t.Fatalf("persisted name = %q, want %q", got.Name, "新名称")
	}
}

func TestImportSkipsOtherAccountTunnelCredentials(t *testing.T) {
	legacy := t.TempDir()
	writeCert(t, legacy, "acc-legacy", "zone-legacy")
	source := t.TempDir()
	certPath := writeCert(t, source, "acc-new", "zone-new")
	mine := "22222222-2222-2222-2222-222222222222.json"
	other := "33333333-3333-3333-3333-333333333333.json"
	if err := os.WriteFile(filepath.Join(source, mine), []byte(`{"AccountTag":"acc-new","TunnelID":"22222222-2222-2222-2222-222222222222","TunnelSecret":"fictitious-secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, other), []byte(`{"AccountTag":"acc-legacy","TunnelID":"33333333-3333-3333-3333-333333333333","TunnelSecret":"fictitious-secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(t.TempDir(), legacy)
	acc, err := s.Import(certPath, "新账号")
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	destDir := filepath.Dir(acc.CertPath)
	if _, err := os.Stat(filepath.Join(destDir, mine)); err != nil {
		t.Fatalf("own credentials not copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destDir, other)); !os.IsNotExist(err) {
		t.Fatalf("other account credentials must not be copied, stat err = %v", err)
	}
}

func TestImportRejectsUnsafeAccountID(t *testing.T) {
	legacy := t.TempDir()
	writeCert(t, legacy, "acc-legacy", "zone-legacy")
	for _, id := range []string{"../escape", `..\escape`, "nested/dir", `nested\dir`, "C:escape", "bad:name", "..", ""} {
		source := t.TempDir()
		certPath := writeCert(t, source, id, "zone")
		dataDir := t.TempDir()
		s := New(dataDir, legacy)
		acc, err := s.Import(certPath, "非法账号")
		if err == nil {
			t.Fatalf("Import with account id %q must fail, got %+v", id, acc)
		}
		if _, statErr := os.Stat(filepath.Join(dataDir, "escape")); !os.IsNotExist(statErr) {
			t.Fatalf("Import with account id %q created path outside accounts dir", id)
		}
		list, listErr := s.List()
		if listErr != nil {
			t.Fatal(listErr)
		}
		for _, a := range list {
			if a.ID == id {
				t.Fatalf("invalid account id %q was persisted", id)
			}
		}
	}
}

func TestLegacyAccountIDUpdatesWhenCertBecomesAvailable(t *testing.T) {
	legacy := t.TempDir()
	s := New(t.TempDir(), legacy)
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "default" {
		t.Fatalf("initial list = %+v, want legacy id default", list)
	}
	writeCert(t, legacy, "acc-legacy", "zone-legacy")
	list, err = s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "acc-legacy" {
		t.Fatalf("list after cert available = %+v, want id acc-legacy", list)
	}
	active, err := s.Active()
	if err != nil {
		t.Fatal(err)
	}
	if active.ID != "acc-legacy" {
		t.Fatalf("active after cert available = %+v", active)
	}
	reopened := New(s.DataDir, legacy)
	reopenedList, err := reopened.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(reopenedList) != 1 || reopenedList[0].ID != "acc-legacy" {
		t.Fatalf("persisted list = %+v", reopenedList)
	}
}

func TestConcurrentImportsDoNotLoseUpdates(t *testing.T) {
	legacy := t.TempDir()
	writeCert(t, legacy, "acc-legacy", "zone-legacy")
	s := New(t.TempDir(), legacy)
	const n = 24
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("acc-concurrent-%02d", i)
		source := t.TempDir()
		certPath := writeCert(t, source, id, "zone-"+id)
		wg.Add(1)
		go func(i int, id, certPath string) {
			defer wg.Done()
			<-start
			if _, err := s.Import(certPath, "并发账号-"+id); err != nil {
				errs <- err
			}
		}(i, id, certPath)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Import: %v", err)
	}
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, a := range list {
		seen[a.ID] = a.Name
	}
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("acc-concurrent-%02d", i)
		name, ok := seen[id]
		if !ok {
			t.Fatalf("lost account %s; have %d accounts", id, len(list))
		}
		if name != "并发账号-"+id {
			t.Fatalf("account %s name = %q", id, name)
		}
	}
	if len(list) != n+1 {
		t.Fatalf("list length = %d, want %d", len(list), n+1)
	}
}

func TestLoadRepairsEmptyActiveAccount(t *testing.T) {
	legacy := t.TempDir()
	writeCert(t, legacy, "acc-legacy", "zone-legacy")
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, "accounts.json"), []byte(`{"active":"","accounts":[{"id":"acc-legacy","name":"默认账号","certPath":"x","configPath":"y"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(dataDir, legacy)
	active, err := s.Active()
	if err != nil {
		t.Fatal(err)
	}
	if active.ID != "acc-legacy" {
		t.Fatalf("active = %+v", active)
	}
}
