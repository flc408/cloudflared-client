//go:build windows

package store

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"cloudflared-client/internal/browser"
)

func DefaultCloudflaredExe() string {
	exe, err := os.Executable()
	if err != nil {
		return "cloudflared.exe"
	}
	return bundledCloudflaredExe(filepath.Dir(exe))
}

func bundledCloudflaredExe(dir string) string {
	candidate := filepath.Join(dir, "cloudflared.exe")
	if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
		return candidate
	}
	if path, err := exec.LookPath("cloudflared.exe"); err == nil {
		return path
	}
	return "cloudflared.exe"
}

type Settings struct {
	CloudflaredExe   string `json:"cloudflaredExe"`
	LoginBrowser     string `json:"loginBrowser"`
	CustomBrowserExe string `json:"customBrowserExe"`
	FrpcExe          string `json:"frpcExe"`
	MinimizeToTray   bool   `json:"minimizeToTray"`
	LaunchAtStartup  bool   `json:"launchAtStartup"`
}

func (s Store) settingsPath() string {
	return filepath.Join(s.Dir, "settings.json")
}

func (s Store) LoadSettings() (Settings, error) {
	def := Settings{CloudflaredExe: DefaultCloudflaredExe(), LoginBrowser: browser.KindDefault}
	b, err := os.ReadFile(s.settingsPath())
	if errors.Is(err, os.ErrNotExist) {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	var got Settings
	if err := json.Unmarshal(b, &got); err != nil {
		return def, err
	}
	if got.CloudflaredExe == "" {
		got.CloudflaredExe = DefaultCloudflaredExe()
	}
	if got.LoginBrowser == "" {
		got.LoginBrowser = browser.KindDefault
	}
	return got, nil
}

func (s Store) SaveSettings(st Settings) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.settingsPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.settingsPath())
}
