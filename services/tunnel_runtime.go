//go:build windows

package services

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"cloudflared-client/internal/cfd"
)

const (
	logLinesPerTunnel = 200
	maxLogLineBytes   = 2000
	stopTimeout       = 5 * time.Second
)

type TunnelRuntime struct {
	AccountID string    `json:"accountId"`
	Name      string    `json:"name"`
	Running   bool      `json:"running"`
	StartedAt time.Time `json:"startedAt"`
	ExitError string    `json:"exitError"`
}

type lineRing struct {
	mu    sync.Mutex
	buf   []string
	next  int
	count int
}

func newLineRing(size int) *lineRing {
	return &lineRing{buf: make([]string, size)}
}

func (r *lineRing) add(line string) {
	line = strings.TrimRight(line, "\r\n")
	if len(line) > maxLogLineBytes {
		line = line[:maxLogLineBytes] + "…"
	}
	r.mu.Lock()
	r.buf[r.next] = line
	r.next = (r.next + 1) % len(r.buf)
	if r.count < len(r.buf) {
		r.count++
	}
	r.mu.Unlock()
}

func (r *lineRing) tail() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.count == 0 {
		return ""
	}
	start := (r.next - r.count + len(r.buf)) % len(r.buf)
	lines := make([]string, 0, r.count)
	for i := 0; i < r.count; i++ {
		lines = append(lines, r.buf[(start+i)%len(r.buf)])
	}
	return strings.Join(lines, "\n")
}

type managedTunnel struct {
	accountID string
	name      string
	cmd       *exec.Cmd
	startedAt time.Time
	done      chan struct{}
	logs      *lineRing

	mu       sync.Mutex
	exited   bool
	stopping bool
	exitErr  error
}

func procKey(accountID, name string) string {
	return accountID + "\x00" + name
}

func (p *managedTunnel) markStopping() {
	p.mu.Lock()
	p.stopping = true
	p.mu.Unlock()
}

func (p *managedTunnel) markExited(err error) {
	p.mu.Lock()
	p.exited = true
	if !p.stopping {
		p.exitErr = err
	}
	p.mu.Unlock()
}

func (p *managedTunnel) running() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.exited
}

func (p *managedTunnel) exitMessage() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.exited || p.stopping {
		return ""
	}
	if p.exitErr != nil {
		return p.exitErr.Error()
	}
	return "隧道进程已退出"
}

func (p *managedTunnel) scan(scanner *bufio.Scanner, prefix string) {
	scanner.Buffer(make([]byte, 64*1024), 64*1024)
	for scanner.Scan() {
		p.logs.add(prefix + scanner.Text())
	}
}

func (s *TunnelService) commandForTunnel(name, configPath string) (*exec.Cmd, error) {
	cfg, err := cfd.LoadConfig(configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("请先为隧道 %s 绑定域名和本地端口", name)
		}
		return nil, fmt.Errorf("读取 config.yml 失败：%w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(cfg.Tunnel), name) {
		return nil, fmt.Errorf("config.yml 属于隧道 %q，请先为 %s 绑定域名和本地端口", cfg.Tunnel, name)
	}
	if strings.TrimSpace(cfg.CredentialsFile) == "" {
		return nil, errors.New("config.yml 缺少 credentials-file，请重新绑定域名")
	}
	if _, err := os.Stat(cfg.CredentialsFile); err != nil {
		return nil, fmt.Errorf("隧道凭据文件不可用：%w", err)
	}
	hasHost := false
	for _, r := range cfg.Ingress {
		if r.Hostname != "" {
			hasHost = true
			break
		}
	}
	if !hasHost {
		return nil, errors.New("请先绑定域名和本地端口")
	}
	return exec.Command(s.Exe, "tunnel", "--config", configPath, "--no-autoupdate", "run", name), nil
}

func (s *TunnelService) Start(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("缺少隧道名称")
	}
	paths, err := s.activePaths()
	if err != nil {
		return err
	}
	key := procKey(paths.AccountID, name)
	s.procMu.Lock()
	defer s.procMu.Unlock()
	if s.procs == nil {
		s.procs = map[string]*managedTunnel{}
	}
	if p := s.procs[key]; p != nil && p.running() {
		return errors.New("隧道已在运行")
	}
	var cmd *exec.Cmd
	if s.newCommand != nil {
		cmd, err = s.newCommand(name)
	} else {
		defaultCfg, defaultExists, cfgErr := loadConfigOptional(paths.ConfigPath)
		if cfgErr != nil {
			return fmt.Errorf("读取本地配置失败：%w", cfgErr)
		}
		configPath, pathErr := resolveTunnelConfigPath(paths.ConfigPath, defaultCfg, defaultExists, name, "")
		if pathErr != nil {
			return pathErr
		}
		cmd, err = s.commandForTunnel(name, configPath)
	}
	if err != nil {
		return err
	}
	hideConsole(cmd)
	env := cmd.Env
	if env == nil {
		env = os.Environ()
	}
	cmd.Env = append(env, "NO_AUTOUPDATE=true")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动隧道失败：%w", err)
	}
	p := &managedTunnel{
		accountID: paths.AccountID,
		name:      name,
		cmd:       cmd,
		startedAt: time.Now(),
		done:      make(chan struct{}),
		logs:      newLineRing(logLinesPerTunnel),
	}
	s.procs[key] = p
	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		p.scan(bufio.NewScanner(stdout), "")
	}()
	go func() {
		defer readers.Done()
		p.scan(bufio.NewScanner(stderr), "")
	}()
	go func() {
		readers.Wait()
		err := cmd.Wait()
		p.markExited(err)
		close(p.done)
	}()
	return nil
}

func (s *TunnelService) Stop(name string) error {
	name = strings.TrimSpace(name)
	accountID := ""
	if paths, err := s.activePaths(); err == nil {
		accountID = paths.AccountID
	}
	s.procMu.Lock()
	p := s.procs[procKey(accountID, name)]
	s.procMu.Unlock()
	if p == nil || !p.running() {
		return nil
	}
	p.markStopping()
	if err := p.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("停止隧道失败：%w", err)
	}
	select {
	case <-p.done:
		return nil
	case <-time.After(stopTimeout):
		return errors.New("停止隧道超时")
	}
}

func (s *TunnelService) Restart(name string) error {
	if err := s.Stop(name); err != nil {
		return err
	}
	return s.Start(name)
}

func (s *TunnelService) Runtime() []TunnelRuntime {
	s.procMu.Lock()
	defer s.procMu.Unlock()
	out := make([]TunnelRuntime, 0, len(s.procs))
	for _, p := range s.procs {
		out = append(out, TunnelRuntime{
			AccountID: p.accountID,
			Name:      p.name,
			Running:   p.running(),
			StartedAt: p.startedAt,
			ExitError: p.exitMessage(),
		})
	}
	return out
}

func (s *TunnelService) Logs(name string) (string, error) {
	accountID := ""
	if paths, err := s.activePaths(); err == nil {
		accountID = paths.AccountID
	}
	s.procMu.Lock()
	p := s.procs[procKey(accountID, strings.TrimSpace(name))]
	s.procMu.Unlock()
	if p == nil {
		return "", nil
	}
	return p.logs.tail(), nil
}

func (s *TunnelService) ServiceShutdown() error {
	_ = s.CancelLogin()
	s.procMu.Lock()
	keys := make([]string, 0, len(s.procs))
	for key, p := range s.procs {
		if p.running() {
			keys = append(keys, key)
		}
	}
	s.procMu.Unlock()
	var firstErr error
	for _, key := range keys {
		s.procMu.Lock()
		p := s.procs[key]
		s.procMu.Unlock()
		if p == nil || !p.running() {
			continue
		}
		p.markStopping()
		if err := p.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) && firstErr == nil {
			firstErr = fmt.Errorf("停止隧道失败：%w", err)
			continue
		}
		select {
		case <-p.done:
		case <-time.After(stopTimeout):
			if firstErr == nil {
				firstErr = errors.New("停止隧道超时")
			}
		}
	}
	return firstErr
}

func hideConsole(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
