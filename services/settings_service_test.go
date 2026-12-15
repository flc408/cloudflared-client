//go:build windows

package services

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"cloudflared-client/internal/browser"
	"cloudflared-client/internal/store"
)

func TestGetBrowserDefaults(t *testing.T) {
	s := &SettingsService{Store: store.Store{Dir: t.TempDir()}}
	got, err := s.GetBrowser()
	if err != nil {
		t.Fatal(err)
	}
	if got.LoginBrowser != browser.KindDefault || got.CustomBrowserExe != "" {
		t.Fatalf("unexpected defaults: %+v", got)
	}
}

func TestSaveBrowserPreservesCloudflaredExe(t *testing.T) {
	st := store.Store{Dir: t.TempDir()}
	if err := st.SaveSettings(store.Settings{
		CloudflaredExe: `D:\tools\cloudflared.exe`,
		LoginBrowser:   browser.KindDefault,
	}); err != nil {
		t.Fatal(err)
	}
	s := &SettingsService{Store: st}
	if err := s.SaveBrowser("EDGE", ""); err != nil {
		t.Fatalf("SaveBrowser: %v", err)
	}
	got, err := s.GetBrowser()
	if err != nil {
		t.Fatal(err)
	}
	if got.LoginBrowser != browser.KindEdge {
		t.Fatalf("LoginBrowser = %q, want %q", got.LoginBrowser, browser.KindEdge)
	}
	settings, err := st.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.CloudflaredExe != `D:\tools\cloudflared.exe` {
		t.Fatalf("CloudflaredExe changed to %q", settings.CloudflaredExe)
	}
}

func TestSaveBrowserCustomCleansAndValidatesExe(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "browser.exe")
	if err := os.WriteFile(fake, []byte("test"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &SettingsService{Store: store.Store{Dir: t.TempDir()}}
	if err := s.SaveBrowser(browser.KindCustom, ` "`+fake+`" `); err != nil {
		t.Fatalf("SaveBrowser custom: %v", err)
	}
	got, err := s.GetBrowser()
	if err != nil {
		t.Fatal(err)
	}
	if got.LoginBrowser != browser.KindCustom || got.CustomBrowserExe != fake {
		t.Fatalf("got %+v, want custom %q", got, fake)
	}

	if err := s.SaveBrowser(browser.KindCustom, filepath.Join(dir, "missing.exe")); err == nil {
		t.Fatal("missing custom exe was accepted")
	}
	if err := s.SaveBrowser("safari", ""); err == nil {
		t.Fatal("unknown browser kind was accepted")
	}
}

func TestDesktopSettingsDefaultsAndPersist(t *testing.T) {
	oldApply, oldQuery, oldSync := applyAutoStart, queryAutoStart, DesktopTraySync
	t.Cleanup(func() {
		applyAutoStart, queryAutoStart, DesktopTraySync = oldApply, oldQuery, oldSync
	})
	enabled := false
	var calls []bool
	var lastExe string
	applyAutoStart = func(exe string, on bool) error {
		lastExe = exe
		enabled = on
		calls = append(calls, on)
		return nil
	}
	queryAutoStart = func(exe string) (bool, error) { return enabled, nil }
	var syncCalls []bool
	DesktopTraySync = func(on bool) { syncCalls = append(syncCalls, on) }

	st := store.Store{Dir: t.TempDir()}
	s := &SettingsService{Store: st, ExePath: `C:\Apps\cloudflared-client.exe`}
	got, err := s.GetDesktopSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got.MinimizeToTray || got.LaunchAtStartup {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	if err := s.SaveDesktopSettings(true, true); err != nil {
		t.Fatalf("SaveDesktopSettings: %v", err)
	}
	if lastExe != `C:\Apps\cloudflared-client.exe` || len(calls) != 1 || !calls[0] {
		t.Fatalf("autostart call exe=%q calls=%v", lastExe, calls)
	}
	got, err = s.GetDesktopSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !got.MinimizeToTray || !got.LaunchAtStartup {
		t.Fatalf("saved desktop settings = %+v", got)
	}
	saved, err := st.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !saved.MinimizeToTray || !saved.LaunchAtStartup {
		t.Fatalf("persisted settings = %+v", saved)
	}
	if len(syncCalls) != 1 || !syncCalls[0] {
		t.Fatalf("tray sync calls = %v", syncCalls)
	}
	if err := s.SaveDesktopSettings(false, false); err != nil {
		t.Fatalf("disable desktop settings: %v", err)
	}
	got, _ = s.GetDesktopSettings()
	if got.MinimizeToTray || got.LaunchAtStartup {
		t.Fatalf("disabled settings = %+v", got)
	}
	if len(calls) != 2 || calls[1] {
		t.Fatalf("autostart calls = %v", calls)
	}
	if len(syncCalls) != 2 || syncCalls[1] {
		t.Fatalf("tray sync calls = %v", syncCalls)
	}
}

func TestGetDesktopSettingsReflectsRegistryState(t *testing.T) {
	oldApply, oldQuery, oldSync := applyAutoStart, queryAutoStart, DesktopTraySync
	t.Cleanup(func() {
		applyAutoStart, queryAutoStart, DesktopTraySync = oldApply, oldQuery, oldSync
	})
	applyAutoStart = func(string, bool) error { return nil }
	queryAutoStart = func(string) (bool, error) { return false, nil }
	DesktopTraySync = nil
	st := store.Store{Dir: t.TempDir()}
	if err := st.SaveSettings(store.Settings{LaunchAtStartup: true}); err != nil {
		t.Fatal(err)
	}
	s := &SettingsService{Store: st, ExePath: `C:\Apps\cloudflared-client.exe`}
	got, err := s.GetDesktopSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got.LaunchAtStartup {
		t.Fatal("registry state should override stale persisted flag")
	}
}

func TestSaveDesktopSettingsReportsRegistryErrorWithoutPersisting(t *testing.T) {
	oldApply, oldQuery, oldSync := applyAutoStart, queryAutoStart, DesktopTraySync
	t.Cleanup(func() {
		applyAutoStart, queryAutoStart, DesktopTraySync = oldApply, oldQuery, oldSync
	})
	applyAutoStart = func(string, bool) error { return errors.New("registry denied") }
	queryAutoStart = func(string) (bool, error) { return false, nil }
	synced := false
	DesktopTraySync = func(bool) { synced = true }
	st := store.Store{Dir: t.TempDir()}
	s := &SettingsService{Store: st, ExePath: `C:\Apps\cloudflared-client.exe`}
	if err := s.SaveDesktopSettings(true, true); err == nil {
		t.Fatal("SaveDesktopSettings must report autostart failure")
	}
	saved, err := st.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if saved.MinimizeToTray || saved.LaunchAtStartup {
		t.Fatalf("failed save changed settings: %+v", saved)
	}
	if synced {
		t.Fatal("tray sync must not run after failed save")
	}
}
