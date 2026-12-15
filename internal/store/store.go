//go:build windows

package store

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"cloudflared-client/internal/secret"
)

type Store struct {
	Dir string
}

type tokenFile struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

func Default() (Store, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return Store{}, errors.New("LOCALAPPDATA 未设置")
	}
	return Store{Dir: filepath.Join(base, "cloudflared-client")}, nil
}

func (s Store) path() string {
	return filepath.Join(s.Dir, "service-token.json")
}

func (s Store) SaveServiceToken(id, sec string) error {
	enc, err := secret.Protect([]byte(sec))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(tokenFile{ID: id, Secret: base64.StdEncoding.EncodeToString(enc)})
	if err != nil {
		return err
	}
	tmp := s.path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path())
}

func (s Store) LoadServiceToken() (string, string, error) {
	b, err := os.ReadFile(s.path())
	if err != nil {
		return "", "", err
	}
	var f tokenFile
	if err := json.Unmarshal(b, &f); err != nil {
		return "", "", err
	}
	enc, err := base64.StdEncoding.DecodeString(f.Secret)
	if err != nil {
		return "", "", err
	}
	plain, err := secret.Unprotect(enc)
	if err != nil {
		return "", "", errors.New("Service Token 解密失败，请重新录入")
	}
	return f.ID, string(plain), nil
}

func (s Store) DeleteServiceToken() error {
	err := os.Remove(s.path())
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
