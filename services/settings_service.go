//go:build windows

package services

import (
	"fmt"
	"os"
	"strings"

	"cloudflared-client/internal/autostart"
	"cloudflared-client/internal/browser"
	"cloudflared-client/internal/store"
)

type BrowserSettings struct {
	LoginBrowser     string `json:"loginBrowser"`
	CustomBrowserExe string `json:"customBrowserExe"`
	FrpcExe          string `json:"frpcExe"`
}

type DesktopSettings struct {
	MinimizeToTray  bool `json:"minimizeToTray"`
	LaunchAtStartup bool `json:"launchAtStartup"`
}

type SettingsService struct {
	Store   store.Store
	ExePath string
}

var (
	applyAutoStart = autostart.Set
	queryAutoStart = autostart.Enabled
	// DesktopTraySync notifies the desktop shell when the tray preference changes.
	DesktopTraySync func(bool)
)

func (s *SettingsService) executablePath() (string, error) {
	if strings.TrimSpace(s.ExePath) != "" {
		return strings.Trim(strings.TrimSpace(s.ExePath), `"`), nil
	}
	return os.Executable()
}

func (s *SettingsService) GetDesktopSettings() (DesktopSettings, error) {
	settings, err := s.Store.LoadSettings()
	if err != nil {
		return DesktopSettings{}, err
	}
	out := DesktopSettings{MinimizeToTray: settings.MinimizeToTray, LaunchAtStartup: settings.LaunchAtStartup}
	if exe, exeErr := s.executablePath(); exeErr == nil && exe != "" {
		if enabled, queryErr := queryAutoStart(exe); queryErr == nil {
			out.LaunchAtStartup = enabled
		}
	}
	return out, nil
}

func (s *SettingsService) SaveDesktopSettings(minimizeToTray, launchAtStartup bool) error {
	settings, err := s.Store.LoadSettings()
	if err != nil {
		return err
	}
	exe, err := s.executablePath()
	if err != nil {
		return fmt.Errorf("获取程序路径失败：%w", err)
	}
	if err := applyAutoStart(exe, launchAtStartup); err != nil {
		return fmt.Errorf("设置开机自启失败：%w", err)
	}
	previousLaunch := settings.LaunchAtStartup
	settings.MinimizeToTray = minimizeToTray
	settings.LaunchAtStartup = launchAtStartup
	if err := s.Store.SaveSettings(settings); err != nil {
		if previousLaunch != launchAtStartup {
			if rollbackErr := applyAutoStart(exe, previousLaunch); rollbackErr != nil {
				return fmt.Errorf("保存设置失败：%w（恢复开机自启状态失败：%v）", err, rollbackErr)
			}
		}
		return err
	}
	if DesktopTraySync != nil {
		DesktopTraySync(minimizeToTray)
	}
	return nil
}

func (s *SettingsService) GetBrowser() (BrowserSettings, error) {
	settings, err := s.Store.LoadSettings()
	if err != nil {
		return BrowserSettings{}, err
	}
	return BrowserSettings{
		LoginBrowser:     browser.NormalizeKind(settings.LoginBrowser),
		CustomBrowserExe: settings.CustomBrowserExe,
		FrpcExe:          settings.FrpcExe,
	}, nil
}

func (s *SettingsService) SaveBrowser(kind, customExe string) error {
	kind = browser.NormalizeKind(kind)
	customExe = strings.Trim(strings.TrimSpace(customExe), `"`)
	if err := browser.ValidateSelection(kind, customExe); err != nil {
		return err
	}
	settings, err := s.Store.LoadSettings()
	if err != nil {
		return err
	}
	settings.LoginBrowser = kind
	settings.CustomBrowserExe = customExe
	return s.Store.SaveSettings(settings)
}

func (s *SettingsService) SaveFrpcExe(path string) error {
	settings, err := s.Store.LoadSettings()
	if err != nil {
		return err
	}
	settings.FrpcExe = strings.Trim(strings.TrimSpace(path), `"`)
	return s.Store.SaveSettings(settings)
}
