//go:build windows

package cloudns

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"cloudflared-client/internal/secret"
)

type Account struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	AuthID      string    `json:"authId"`
	PasswordEnc string    `json:"passwordEnc"`
	CreatedAt   time.Time `json:"createdAt"`
}

type Store struct {
	DataDir string
}

func (s *Store) path() string {
	return filepath.Join(s.DataDir, "clouddns.json")
}

func (s *Store) load() ([]Account, error) {
	b, err := os.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return []Account{}, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Account
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func (s *Store) save(list []Account) error {
	if err := os.MkdirAll(s.DataDir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path())
}

func (s *Store) List() ([]Account, error) {
	return s.load()
}

func (s *Store) Save(name, authID, password string) (Account, error) {
	if name == "" {
		name = authID
	}
	if authID == "" || password == "" {
		return Account{}, errors.New("Auth ID 与 Auth Password 都不能为空")
	}
	enc, err := secret.Protect([]byte(password))
	if err != nil {
		return Account{}, err
	}
	list, err := s.load()
	if err != nil {
		return Account{}, err
	}
	acc := Account{
		ID:          newID(),
		Name:        name,
		AuthID:      authID,
		PasswordEnc: base64.StdEncoding.EncodeToString(enc),
		CreatedAt:   time.Now(),
	}
	list = append(list, acc)
	return acc, s.save(list)
}

func (s *Store) Credentials(id string) (authID, password string, err error) {
	list, err := s.load()
	if err != nil {
		return "", "", err
	}
	for _, a := range list {
		if a.ID != id {
			continue
		}
		enc, err := base64.StdEncoding.DecodeString(a.PasswordEnc)
		if err != nil {
			return "", "", errors.New("ClouDNS 密码数据损坏")
		}
		plain, err := secret.Unprotect(enc)
		if err != nil {
			return "", "", errors.New("ClouDNS 密码解密失败，请重新添加")
		}
		return a.AuthID, string(plain), nil
	}
	return "", "", errors.New("ClouDNS 账号不存在")
}

func newID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return time.Now().Format("20060102150405")
	}
	return hex.EncodeToString(b[:])
}