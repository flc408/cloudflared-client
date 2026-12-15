//go:build windows

package store

import (
	"os"
	"path/filepath"
	"testing"

	"cloudflared-client/internal/browser"
)

func TestSettingsDefaultsWhenMissing(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	got, err := s.LoadSettings()
	if err != nil {
		t.Fatalf("missing settings must not error: %v", err)
	}
	if got.CloudflaredExe != DefaultCloudflaredExe() {
		t.Fatalf("CloudflaredExe = %q, want default %q", got.CloudflaredExe, DefaultCloudflaredExe())
	}
	if got.LoginBrowser != browser.KindDefault {
		t.Fatalf("LoginBrowser = %q, want %q", got.LoginBrowser, browser.KindDefault)
	}
	if got.CustomBrowserExe != "" {
		t.Fatalf("CustomBrowserExe = %q, want empty", got.CustomBrowserExe)
	}
}

func TestSettingsSaveDesktopFlags(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	in := Settings{
		CloudflaredExe:  DefaultCloudflaredExe(),
		LoginBrowser:    browser.KindDefault,
		MinimizeToTray:  true,
		LaunchAtStartup: true,
	}
	if err := s.SaveSettings(in); err != nil {
		t.Fatal(err)
	}
	out, err := s.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !out.MinimizeToTray || !out.LaunchAtStartup {
		t.Fatalf("desktop flags lost: %+v", out)
	}
}

func TestSettingsSaveThenLoad(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	in := Settings{
		CloudflaredExe:   `D:\tools\cloudflared.exe`,
		LoginBrowser:     browser.KindCustom,
		CustomBrowserExe: `D:\tools\browser.exe`,
	}
	if err := s.SaveSettings(in); err != nil {
		t.Fatal(err)
	}
	out, err := s.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if out != in {
		t.Fatalf("got %+v, want %+v", out, in)
	}
}

func TestBundledCloudflaredExePrefersAppDirectory(t *testing.T) {
	dir := t.TempDir()
	bundled := filepath.Join(dir, "cloudflared.exe")
	if err := os.WriteFile(bundled, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := bundledCloudflaredExe(dir)
	if got != bundled {
		t.Fatalf("bundledCloudflaredExe = %q, want %q", got, bundled)
	}
}
