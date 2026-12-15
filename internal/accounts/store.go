//go:build windows

package accounts

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"cloudflared-client/internal/cfd"
)

type Account struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	CertPath   string    `json:"certPath"`
	ConfigPath string    `json:"configPath"`
	Legacy     bool      `json:"legacy,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

type accountFile struct {
	Active   string    `json:"active"`
	Accounts []Account `json:"accounts"`
}

type Store struct {
	DataDir   string
	LegacyDir string

	mu sync.Mutex
}

func New(dataDir, legacyDir string) *Store {
	return &Store{DataDir: dataDir, LegacyDir: legacyDir}
}

func (s *Store) path() string {
	return filepath.Join(s.DataDir, "accounts.json")
}

func (s *Store) load() (accountFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

func (s *Store) loadLocked() (accountFile, error) {
	var f accountFile
	b, err := os.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		f = accountFile{Accounts: []Account{s.legacyAccount()}}
		f.Active = f.Accounts[0].ID
		if err := s.saveLocked(f); err != nil {
			return f, err
		}
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, err
	}
	dirty := false
	if len(f.Accounts) == 0 {
		f.Accounts = []Account{s.legacyAccount()}
		f.Active = f.Accounts[0].ID
		dirty = true
	}
	if s.reconcileLegacyIDsLocked(&f) {
		dirty = true
	}
	activeValid := false
	for _, a := range f.Accounts {
		if a.ID == f.Active {
			activeValid = true
			break
		}
	}
	if !activeValid {
		f.Active = f.Accounts[0].ID
		dirty = true
	}
	if dirty {
		if err := s.saveLocked(f); err != nil {
			return f, err
		}
	}
	return f, nil
}

func (s *Store) reconcileLegacyIDsLocked(f *accountFile) bool {
	changed := false
	for i := range f.Accounts {
		a := &f.Accounts[i]
		if !a.Legacy || a.CertPath == "" {
			continue
		}
		info, err := cfd.InspectOriginCert(a.CertPath)
		if err != nil || !validAccountID(info.AccountID) || info.AccountID == a.ID {
			continue
		}
		duplicate := false
		for j := range f.Accounts {
			if j != i && f.Accounts[j].ID == info.AccountID {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		oldID := a.ID
		a.ID = info.AccountID
		if f.Active == oldID {
			f.Active = info.AccountID
		}
		changed = true
	}
	return changed
}

func (s *Store) save(f accountFile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked(f)
}

func (s *Store) saveLocked(f accountFile) error {
	if err := os.MkdirAll(s.DataDir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.DataDir, "accounts-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, s.path()); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

func (s *Store) legacyAccount() Account {
	certPath := filepath.Join(s.LegacyDir, "cert.pem")
	configPath := filepath.Join(s.LegacyDir, "config.yml")
	acc := Account{
		ID:         "default",
		Name:       "默认账号",
		CertPath:   certPath,
		ConfigPath: configPath,
		Legacy:     true,
		CreatedAt:  time.Now(),
	}
	if info, err := cfd.InspectOriginCert(certPath); err == nil && validAccountID(info.AccountID) {
		acc.ID = info.AccountID
	}
	return acc
}

func validAccountID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

func (s *Store) List() ([]Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	return append([]Account(nil), f.Accounts...), nil
}

func (s *Store) Active() (Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.loadLocked()
	if err != nil {
		return Account{}, err
	}
	if len(f.Accounts) == 0 {
		return Account{}, errors.New("尚未导入账号")
	}
	for _, a := range f.Accounts {
		if a.ID == f.Active {
			return a, nil
		}
	}
	return f.Accounts[0], nil
}

func (s *Store) AccountByID(id string) (Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.loadLocked()
	if err != nil {
		return Account{}, err
	}
	for _, a := range f.Accounts {
		if a.ID == id {
			return a, nil
		}
	}
	return Account{}, errors.New("账号不存在")
}

func (s *Store) SetActive(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.loadLocked()
	if err != nil {
		return err
	}
	for _, a := range f.Accounts {
		if a.ID == id {
			f.Active = id
			return s.saveLocked(f)
		}
	}
	return errors.New("账号不存在")
}

func (s *Store) Import(certSource, name string) (Account, error) {
	info, err := cfd.InspectOriginCert(certSource)
	if err != nil {
		return Account{}, fmt.Errorf("cert.pem 无效：%w", err)
	}
	if info.AccountID == "" {
		return Account{}, errors.New("cert.pem 缺少 accountID")
	}
	if !validAccountID(info.AccountID) {
		return Account{}, errors.New("cert.pem 中的 accountID 无效")
	}
	if strings.TrimSpace(name) == "" {
		name = "账号 " + shortID(info.AccountID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.loadLocked()
	if err != nil {
		return Account{}, err
	}
	for i := range f.Accounts {
		if f.Accounts[i].ID == info.AccountID {
			f.Accounts[i].Name = name
			f.Active = info.AccountID
			if err := s.saveLocked(f); err != nil {
				return Account{}, err
			}
			return f.Accounts[i], nil
		}
	}
	dir := filepath.Join(s.DataDir, "accounts", info.AccountID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Account{}, err
	}
	certDest := filepath.Join(dir, "cert.pem")
	if err := copyFile(certSource, certDest); err != nil {
		return Account{}, fmt.Errorf("复制 cert.pem 失败：%w", err)
	}
	if err := copyTunnelCredentials(filepath.Dir(certSource), dir, info.AccountID); err != nil {
		return Account{}, err
	}
	acc := Account{
		ID:         info.AccountID,
		Name:       name,
		CertPath:   certDest,
		ConfigPath: filepath.Join(dir, "config.yml"),
		CreatedAt:  time.Now(),
	}
	f.Accounts = append(f.Accounts, acc)
	f.Active = acc.ID
	if err := s.saveLocked(f); err != nil {
		return Account{}, err
	}
	return acc, nil
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func copyTunnelCredentials(srcDir, dstDir, accountID string) error {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		src := filepath.Join(srcDir, entry.Name())
		b, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		var cred struct {
			AccountTag   string `json:"AccountTag"`
			TunnelID     string `json:"TunnelID"`
			TunnelSecret string `json:"TunnelSecret"`
		}
		if json.Unmarshal(b, &cred) != nil || cred.TunnelID == "" || cred.TunnelSecret == "" {
			continue
		}
		if cred.AccountTag != "" && cred.AccountTag != accountID {
			continue
		}
		if err := copyFile(src, filepath.Join(dstDir, entry.Name())); err != nil {
			return fmt.Errorf("复制隧道凭据失败：%w", err)
		}
	}
	return nil
}

func shortID(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}
