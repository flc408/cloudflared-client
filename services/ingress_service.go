//go:build windows

package services

import (
	"context"
	"errors"
	"os"

	"cloudflared-client/internal/accounts"
	"cloudflared-client/internal/cfd"
	"cloudflared-client/internal/runner"
)

type IngressService struct {
	Path     string
	Exe      string
	R        runner.Runner
	Profiles *accounts.Store
}

func (s *IngressService) configPath() (string, error) {
	if s.Profiles != nil {
		acc, err := s.Profiles.Active()
		if err != nil {
			return "", err
		}
		return acc.ConfigPath, nil
	}
	return s.Path, nil
}

func (s *IngressService) Load() (cfd.Config, error) {
	path, err := s.configPath()
	if err != nil {
		return cfd.Config{}, err
	}
	c, err := cfd.LoadConfig(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfd.Config{}, nil
	}
	return c, err
}

func (s *IngressService) Save(c cfd.Config) error {
	path, err := s.configPath()
	if err != nil {
		return err
	}
	return cfd.SaveConfig(path, c)
}

func (s *IngressService) Validate() error {
	path, err := s.configPath()
	if err != nil {
		return err
	}
	c := cfd.Client{Exe: s.Exe, ConfigPath: path, R: s.R}
	return c.ValidateIngress(context.Background(), path)
}
