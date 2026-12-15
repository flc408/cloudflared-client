package proxy

import (
	"context"
	"fmt"

	"cloudflared-client/internal/runner"
	"cloudflared-client/internal/store"
)

func BuildAccessArgs(hostname string) []string {
	return []string{"access", "ssh", "--hostname", hostname}
}

func BuildAccessEnv(id, secret string) []string {
	return []string{
		"TUNNEL_SERVICE_TOKEN_ID=" + id,
		"TUNNEL_SERVICE_TOKEN_SECRET=" + secret,
	}
}

func Run(ctx context.Context, r runner.Runner, exe, hostname string, st store.Store) error {
	id, secret, err := st.LoadServiceToken()
	if err != nil {
		return fmt.Errorf("读取 Service Token 失败：%w", err)
	}
	return r.Inherit(ctx, exe, BuildAccessArgs(hostname), BuildAccessEnv(id, secret))
}
