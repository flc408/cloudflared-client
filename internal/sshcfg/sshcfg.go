package sshcfg

import (
	"fmt"
	"strings"
)

type Host struct {
	Alias    string
	Hostname string
	User     string
	Script   string
}

func SSHConfigBlock(h Host) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Host %s\n", h.Alias)
	fmt.Fprintf(&b, "  HostName %s\n", h.Hostname)
	fmt.Fprintf(&b, "  User %s\n", h.User)
	fmt.Fprintf(&b, "  ProxyCommand pwsh -NoProfile -NonInteractive -File \"%s\" %%h %%p\n", h.Script)
	return b.String()
}

func WrapperScript(clientExe string) string {
	return fmt.Sprintf(`param([string]$TunnelHost)
$ErrorActionPreference = 'Stop'
& '%s' access-proxy --hostname $TunnelHost
exit $LASTEXITCODE
`, clientExe)
}
