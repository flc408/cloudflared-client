//go:build windows

package services

import (
	"errors"
	"os"
	"path/filepath"

	"cloudflared-client/internal/sshcfg"
	"cloudflared-client/internal/store"
)

type CredentialService struct {
	Store     store.Store
	ClientExe string
	ScriptDir string
}

func (s *CredentialService) SaveServiceToken(id, secret string) error {
	if id == "" || secret == "" {
		return errors.New("Client ID 与 Secret 都不能为空")
	}
	return s.Store.SaveServiceToken(id, secret)
}

func (s *CredentialService) HasServiceToken() (bool, error) {
	_, err := os.Stat(filepath.Join(s.Store.Dir, "service-token.json"))
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func (s *CredentialService) MaskedID() (string, error) {
	id, _, err := s.Store.LoadServiceToken()
	if err != nil {
		return "", err
	}
	if len(id) <= 4 {
		return "****", nil
	}
	return id[:4] + "…", nil
}

func (s *CredentialService) SSHConfigPreview(alias, hostname, user string) (string, error) {
	script := filepath.Join(s.ScriptDir, "cloudflared-access.ps1")
	return sshcfg.SSHConfigBlock(sshcfg.Host{
		Alias:    alias,
		Hostname: hostname,
		User:     user,
		Script:   script,
	}), nil
}

func (s *CredentialService) WriteWrapper() (string, error) {
	if err := os.MkdirAll(s.ScriptDir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(s.ScriptDir, "cloudflared-access.ps1")
	if err := os.WriteFile(path, []byte(sshcfg.WrapperScript(s.ClientExe)), 0o600); err != nil {
		return "", err
	}
	return path, nil
}
