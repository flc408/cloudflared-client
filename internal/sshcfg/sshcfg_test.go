package sshcfg

import (
	"strings"
	"testing"
)

const fakeSecret = "SUPER-SECRET-VALUE-9f8e7d"

func TestSSHConfigBlockContainsProxyCommandAndNoSecret(t *testing.T) {
	out := SSHConfigBlock(Host{
		Alias:    "demo-cf",
		Hostname: "ssh-demo.example.net",
		User:     "Administrator",
		Script:   `C:\Users\user\AppData\Local\cloudflared-client\bin\cloudflared-access.ps1`,
	})
	for _, want := range []string{"Host demo-cf", "HostName ssh-demo.example.net", "User Administrator", "ProxyCommand"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, fakeSecret) {
		t.Fatal("ssh config must never contain secret")
	}
	if strings.Contains(out, "%LOCALAPPDATA%") {
		t.Fatal("ssh config must use absolute path, not env var")
	}
}

func TestWrapperScriptDelegatesToClientAndHoldsNoSecret(t *testing.T) {
	out := WrapperScript(`C:\Users\user\AppData\Local\cloudflared-client\cloudflared-client.exe`)
	if strings.Contains(out, fakeSecret) {
		t.Fatal("wrapper must not embed secret")
	}
	if strings.Contains(out, "TUNNEL_SERVICE_TOKEN") {
		t.Fatal("wrapper must not reference token env vars; client sets them")
	}
	if !strings.Contains(out, "access-proxy") {
		t.Fatal("wrapper must delegate to client access-proxy subcommand")
	}
	if strings.Contains(out, "| ") {
		t.Fatal("wrapper must not pipe stdio through PowerShell")
	}
}
