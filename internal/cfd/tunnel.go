package cfd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"cloudflared-client/internal/runner"
)

type Client struct {
	Exe        string
	ConfigPath string
	CertPath   string
	APIBase    string
	HTTPClient *http.Client
	R          runner.Runner
}

type TunnelInfo struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	Conns     []any     `json:"conns"`
}

func (t *TunnelInfo) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID          string    `json:"id"`
		Name        string    `json:"name"`
		CreatedAt   time.Time `json:"created_at"`
		CreatedAlt  time.Time `json:"createdAt"`
		Connections []any     `json:"connections"`
		Conns       []any     `json:"conns"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	t.ID = raw.ID
	t.Name = raw.Name
	if !raw.CreatedAt.IsZero() {
		t.CreatedAt = raw.CreatedAt
	} else {
		t.CreatedAt = raw.CreatedAlt
	}
	if raw.Connections != nil {
		t.Conns = raw.Connections
	} else {
		t.Conns = raw.Conns
	}
	return nil
}

type CommandError struct {
	Args     []string
	ExitCode int
	Stderr   string
}

func (e *CommandError) Error() string {
	return e.Stderr
}

var createdRe = regexp.MustCompile(`Created tunnel (\S+) with id ([0-9a-f-]{36})`)

func (c Client) globalArgs(includeJSON bool) []string {
	args := []string{"tunnel"}
	if includeJSON {
		args = append(args, "--output", "json")
	}
	if c.CertPath != "" {
		args = append(args, "--origincert", c.CertPath)
	}
	if c.ConfigPath != "" {
		args = append(args, "--config", c.ConfigPath)
	}
	args = append(args, "--no-autoupdate")
	return args
}

func (c Client) execWithOutput(ctx context.Context, includeJSON bool, sub ...string) (runner.Result, error) {
	args := append(c.globalArgs(includeJSON), sub...)
	res, err := c.R.Run(ctx, c.Exe, args, nil)
	if err != nil {
		return res, err
	}
	if res.ExitCode != 0 {
		return res, &CommandError{Args: args, ExitCode: res.ExitCode, Stderr: res.Stderr}
	}
	return res, nil
}

func (c Client) exec(ctx context.Context, sub ...string) (runner.Result, error) {
	return c.execWithOutput(ctx, true, sub...)
}

func (c Client) ListTunnels(ctx context.Context) ([]TunnelInfo, error) {
	res, err := c.exec(ctx, "list")
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(res.Stdout)
	if trimmed == "" {
		return nil, nil
	}
	var out []TunnelInfo
	if err := json.Unmarshal([]byte(trimmed), &out); err == nil {
		return out, nil
	}
	out = nil
	sc := bufio.NewScanner(strings.NewReader(trimmed))
	for sc.Scan() {
		var t TunnelInfo
		if json.Unmarshal(sc.Bytes(), &t) != nil || t.ID == "" {
			continue
		}
		out = append(out, t)
	}
	return out, sc.Err()
}

func parseCreatedTunnel(stdout string) (TunnelInfo, bool) {
	if start := strings.IndexByte(stdout, '{'); start >= 0 {
		var t TunnelInfo
		dec := json.NewDecoder(strings.NewReader(stdout[start:]))
		if err := dec.Decode(&t); err == nil && t.ID != "" {
			return t, true
		}
	}
	if m := createdRe.FindStringSubmatch(stdout); m != nil {
		return TunnelInfo{Name: m[1], ID: m[2], CreatedAt: time.Now()}, true
	}
	return TunnelInfo{}, false
}

func (c Client) CreateTunnel(ctx context.Context, name string) (TunnelInfo, error) {
	return c.CreateTunnelWithCredential(ctx, name, "")
}

func (c Client) CreateTunnelWithCredential(ctx context.Context, name, credentialFile string) (TunnelInfo, error) {
	sub := []string{"create"}
	if credentialFile != "" {
		sub = append(sub, "--credentials-file", credentialFile)
	}
	sub = append(sub, name)
	res, err := c.execWithOutput(ctx, false, sub...)
	if err != nil {
		return TunnelInfo{}, err
	}
	t, ok := parseCreatedTunnel(res.Stdout)
	if !ok {
		return TunnelInfo{}, errors.New("cloudflared create 未返回可解析的隧道信息")
	}
	return t, nil
}

func (c Client) DeleteTunnel(ctx context.Context, name string, force bool) error {
	sub := []string{"delete"}
	if force {
		sub = append(sub, "-f")
	}
	sub = append(sub, name)
	_, err := c.exec(ctx, sub...)
	return err
}

func (c Client) RouteDNS(ctx context.Context, tunnel, hostname string, overwrite bool) error {
	sub := []string{"route", "dns"}
	if overwrite {
		sub = append(sub, "-f")
	}
	sub = append(sub, tunnel, hostname)
	_, err := c.exec(ctx, sub...)
	return err
}

func (c Client) RunTunnel(ctx context.Context, name string) (runner.Result, error) {
	return c.exec(ctx, "run", name)
}

func (c Client) Version(ctx context.Context) (string, error) {
	res, err := c.R.Run(ctx, c.Exe, []string{"--version"}, nil)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(res.Stdout), nil
}
