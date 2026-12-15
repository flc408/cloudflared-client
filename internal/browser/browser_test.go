//go:build windows

package browser

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

func TestNormalizeKindEmptyDefaultsToDefault(t *testing.T) {
	if got := NormalizeKind(""); got != KindDefault {
		t.Fatalf("NormalizeKind(\"\") = %q, want %q", got, KindDefault)
	}
	if got := NormalizeKind(" Edge "); got != KindEdge {
		t.Fatalf("NormalizeKind(\" Edge \") = %q, want %q", got, KindEdge)
	}
}

func TestValidateSelection(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "browser.exe")
	if err := os.WriteFile(fake, []byte("test"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, kind := range []string{KindDefault, KindEdge, KindChrome, KindFirefox, ""} {
		if err := ValidateSelection(kind, ""); err != nil {
			t.Errorf("ValidateSelection(%q) unexpectedly failed: %v", kind, err)
		}
	}
	if err := ValidateSelection(KindCustom, fake); err != nil {
		t.Fatalf("valid custom exe rejected: %v", err)
	}

	bad := map[string]string{
		"empty":     "",
		"relative":  "browser.exe",
		"non-exe":   filepath.Join(dir, "notes.txt"),
		"missing":   filepath.Join(dir, "missing.exe"),
		"directory": dir,
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, path := range bad {
		if err := ValidateSelection(KindCustom, path); err == nil {
			t.Errorf("%s custom path was accepted: %q", name, path)
		}
	}
	if err := ValidateSelection("safari", ""); err == nil {
		t.Fatal("unknown browser kind was accepted")
	}
}

func TestLoginURLOverride(t *testing.T) {
	cases := map[string]string{
		KindDefault: "",
		KindEdge:    "cloudflared-client-auth:https://dash.cloudflare.com/argotunnel",
		KindChrome:  "cloudflared-client-auth:https://dash.cloudflare.com/argotunnel",
		KindFirefox: "cloudflared-client-auth:https://dash.cloudflare.com/argotunnel",
		KindCustom:  "cloudflared-client-auth:https://dash.cloudflare.com/argotunnel",
	}
	for kind, want := range cases {
		if got := LoginURLOverride(kind); got != want {
			t.Errorf("LoginURLOverride(%q) = %q, want %q", kind, got, want)
		}
	}
}

func TestNeedsProtocolHandler(t *testing.T) {
	if NeedsProtocolHandler(KindDefault) {
		t.Fatal("default browser must not use the custom protocol handler")
	}
	for _, kind := range []string{KindEdge, KindChrome, KindFirefox, KindCustom} {
		if !NeedsProtocolHandler(kind) {
			t.Errorf("%s must use the custom protocol handler", kind)
		}
	}
}

func TestParseAuthURL(t *testing.T) {
	raw := "cloudflared-client-auth:https://dash.cloudflare.com/argotunnel?callback=https://login.cloudflareaccess.org/PUBKEY"
	got, err := ParseAuthURL(raw)
	if err != nil {
		t.Fatalf("ParseAuthURL: %v", err)
	}
	if got != "https://dash.cloudflare.com/argotunnel?callback=https://login.cloudflareaccess.org/PUBKEY" {
		t.Fatalf("got %q", got)
	}
	if _, err := ParseAuthURL("CLOUDFLARED-CLIENT-AUTH:https://dash.cloudflare.com/argotunnel?callback=https://login.cloudflareaccess.org/PUBKEY"); err != nil {
		t.Fatalf("scheme must be case-insensitive: %v", err)
	}
	encoded := "cloudflared-client-auth:https://dash.cloudflare.com/argotunnel?callback=https%3A%2F%2Flogin.cloudflareaccess.org%2FPUBKEY"
	if _, err := ParseAuthURL(encoded); err != nil {
		t.Fatalf("encoded callback should be accepted: %v", err)
	}

	bad := []string{
		"",
		"https://dash.cloudflare.com/argotunnel?callback=https://login.cloudflareaccess.org/PUBKEY",
		"cloudflared-client-auth:http://dash.cloudflare.com/argotunnel?callback=https://login.cloudflareaccess.org/PUBKEY",
		"cloudflared-client-auth:https://evil.example/argotunnel?callback=https://login.cloudflareaccess.org/PUBKEY",
		"cloudflared-client-auth:https://dash.cloudflare.com/other?callback=https://login.cloudflareaccess.org/PUBKEY",
		"cloudflared-client-auth:https://dash.cloudflare.com/argotunnel",
		"cloudflared-client-auth:https://dash.cloudflare.com/argotunnel?callback=https://evil.example/PUBKEY",
	}
	for _, raw := range bad {
		if _, err := ParseAuthURL(raw); err == nil {
			t.Errorf("ParseAuthURL(%q) should fail", raw)
		}
	}
}

func TestProtocolCommand(t *testing.T) {
	got := ProtocolCommand(`C:\Program Files\Test Client\client.exe`)
	want := `"C:\Program Files\Test Client\client.exe" open-auth "%1"`
	if got != want {
		t.Fatalf("ProtocolCommand = %q, want %q", got, want)
	}
}

func TestRegisterProtocolRoundTripIsolated(t *testing.T) {
	keyPath := fmt.Sprintf(`Software\Classes\cloudflared-client-authtest%x`, time.Now().UnixNano())
	t.Cleanup(func() { _ = unregisterProtocolAt(keyPath) })

	client := `C:\Program Files\Test Client\client.exe`
	if err := registerProtocolAt(keyPath, client); err != nil {
		t.Fatalf("registerProtocolAt: %v", err)
	}

	key, err := registry.OpenKey(registry.CURRENT_USER, keyPath+`\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf("open command key: %v", err)
	}
	cmd, _, err := key.GetStringValue("")
	key.Close()
	if err != nil {
		t.Fatalf("read command: %v", err)
	}
	if cmd != ProtocolCommand(client) {
		t.Fatalf("command = %q, want %q", cmd, ProtocolCommand(client))
	}

	parent, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf("open protocol key: %v", err)
	}
	proto, _, err := parent.GetStringValue("URL Protocol")
	parent.Close()
	if err != nil || proto != "" {
		t.Fatalf("URL Protocol value = %q, err=%v", proto, err)
	}

	if err := unregisterProtocolAt(keyPath); err != nil {
		t.Fatalf("unregisterProtocolAt: %v", err)
	}
	if _, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE); err == nil {
		t.Fatal("test protocol key still exists after cleanup")
	}
}

func TestLaunchURLCustomUsesConfiguredExeAndUrl(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "browser.exe")
	if err := os.WriteFile(fake, []byte("test"), 0o600); err != nil {
		t.Fatal(err)
	}

	old := startProcess
	defer func() { startProcess = old }()
	var gotExe string
	var gotArgs []string
	startProcess = func(exe string, args []string) error {
		gotExe, gotArgs = exe, args
		return nil
	}

	target := "https://dash.cloudflare.com/argotunnel?callback=https://login.cloudflareaccess.org/PUBKEY"
	if err := LaunchURL(KindCustom, `"`+fake+`"`, target); err != nil {
		t.Fatalf("LaunchURL: %v", err)
	}
	if gotExe != fake {
		t.Fatalf("exe = %q, want %q", gotExe, fake)
	}
	if len(gotArgs) != 1 || gotArgs[0] != target {
		t.Fatalf("args = %v, want [%q]", gotArgs, target)
	}
}

func TestLaunchURLDefaultUsesFileProtocolHandler(t *testing.T) {
	old := startProcess
	defer func() { startProcess = old }()
	var gotExe string
	var gotArgs []string
	startProcess = func(exe string, args []string) error {
		gotExe, gotArgs = exe, args
		return nil
	}
	target := "https://dash.cloudflare.com/argotunnel?aud=&callback=https://login.cloudflareaccess.org/x"
	if err := LaunchURL(KindDefault, "", target); err != nil {
		t.Fatalf("LaunchURL default: %v", err)
	}
	if gotExe != "rundll32.exe" || len(gotArgs) != 2 || gotArgs[0] != "url.dll,FileProtocolHandler" || gotArgs[1] != target {
		t.Fatalf("exe=%q args=%v", gotExe, gotArgs)
	}
}

func TestParseLoginURLAcceptsCloudflaredURLWithQuery(t *testing.T) {
	raw := `https://dash.cloudflare.com/argotunnel?aud=&callback=https%3A%2F%2Flogin.cloudflareaccess.org%2FPUBKEY%3D`
	got, err := ParseLoginURL(raw)
	if err != nil {
		t.Fatalf("ParseLoginURL: %v", err)
	}
	if got != raw {
		t.Fatalf("got %q", got)
	}
	if _, err := ParseAuthURL("cloudflared-client-auth:" + raw); err != nil {
		t.Fatalf("ParseAuthURL wrapped: %v", err)
	}
}

func TestCandidatePathsForPresets(t *testing.T) {
	env := func(name string) string {
		return map[string]string{
			"ProgramFiles":      `C:\PF`,
			"ProgramFiles(x86)": `C:\PF86`,
			"LocalAppData":      `C:\Local`,
		}[name]
	}
	for _, kind := range []string{KindEdge, KindChrome, KindFirefox} {
		paths := candidatePaths(kind, env)
		if len(paths) < 2 {
			t.Errorf("%s candidate paths too short: %v", kind, paths)
		}
		for _, p := range paths {
			if !filepath.IsAbs(p) {
				t.Errorf("%s candidate is not absolute: %q", kind, p)
			}
		}
	}
	chrome := strings.ToLower(strings.Join(candidatePaths(KindChrome, env), "|"))
	if !strings.Contains(chrome, `google\chrome\application\chrome.exe`) {
		t.Fatalf("chrome candidates missing chrome.exe: %s", chrome)
	}
}
