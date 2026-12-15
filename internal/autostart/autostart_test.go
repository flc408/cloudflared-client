//go:build windows

package autostart

import (
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestCommandLineQuotesExecutablePath(t *testing.T) {
	got := commandLine(`C:\Apps\cloudflared-client.exe`)
	if got != `"C:\Apps\cloudflared-client.exe"` {
		t.Fatalf("commandLine = %q", got)
	}
	trimmed := commandLine(` "C:\Apps\cloudflared client.exe" `)
	if trimmed != `"C:\Apps\cloudflared client.exe"` {
		t.Fatalf("quoted input = %q", trimmed)
	}
	if commandLine("  ") != "" {
		t.Fatal("empty path must produce empty command line")
	}
}

func TestSetAndEnabledUseRegistry(t *testing.T) {
	oldPath, oldValue := runKeyPath, valueName
	runKeyPath = fmt.Sprintf(`Software\cloudflared-client-autostart-test-%d`, os.Getpid())
	valueName = "test-entry"
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, runKeyPath)
		runKeyPath, valueName = oldPath, oldValue
	})
	exe := `C:\Apps\cloudflared client.exe`
	if err := Set(exe, true); err != nil {
		t.Fatalf("Set(true): %v", err)
	}
	enabled, err := Enabled(exe)
	if err != nil || !enabled {
		t.Fatalf("Enabled = %v, %v", enabled, err)
	}
	other, err := Enabled(`C:\Other\app.exe`)
	if err != nil || other {
		t.Fatalf("Enabled(other) = %v, %v", other, err)
	}
	if err := Set(exe, false); err != nil {
		t.Fatalf("Set(false): %v", err)
	}
	enabled, err = Enabled(exe)
	if err != nil || enabled {
		t.Fatalf("after disable Enabled = %v, %v", enabled, err)
	}
}
