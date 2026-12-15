//go:build windows

package services

import (
	"os"

	"cloudflared-client/internal/accounts"
)

type AccountView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CertPath   string `json:"certPath"`
	ConfigPath string `json:"configPath"`
	Legacy     bool   `json:"legacy"`
	Active     bool   `json:"active"`
	CertReady  bool   `json:"certReady"`
}

type AccountService struct {
	Profiles *accounts.Store
}

func (s *AccountService) view(a accounts.Account, activeID string) AccountView {
	certReady := false
	if a.CertPath != "" {
		if _, err := os.Stat(a.CertPath); err == nil {
			certReady = true
		}
	}
	return AccountView{
		ID:         a.ID,
		Name:       a.Name,
		CertPath:   a.CertPath,
		ConfigPath: a.ConfigPath,
		Legacy:     a.Legacy,
		Active:     a.ID == activeID,
		CertReady:  certReady,
	}
}

func (s *AccountService) List() ([]AccountView, error) {
	list, err := s.Profiles.List()
	if err != nil {
		return nil, err
	}
	active, err := s.Profiles.Active()
	if err != nil {
		return nil, err
	}
	out := make([]AccountView, 0, len(list))
	for _, a := range list {
		out = append(out, s.view(a, active.ID))
	}
	return out, nil
}

func (s *AccountService) Active() (AccountView, error) {
	a, err := s.Profiles.Active()
	if err != nil {
		return AccountView{}, err
	}
	return s.view(a, a.ID), nil
}

func (s *AccountService) SetActive(id string) error {
	return s.Profiles.SetActive(id)
}

func (s *AccountService) Import(certPath, name string) (AccountView, error) {
	a, err := s.Profiles.Import(certPath, name)
	if err != nil {
		return AccountView{}, err
	}
	return s.view(a, a.ID), nil
}