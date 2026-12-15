//go:build windows

package services

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"cloudflared-client/internal/browser"
	"cloudflared-client/internal/store"
)

const quickStartTimeout = 30 * time.Second

var quickTunnelURLRe = regexp.MustCompile(`(?i)https://[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.trycloudflare\.com`)

type QuickTunnelState struct {
	Running      bool      `json:"running"`
	Starting     bool      `json:"starting"`
	URL          string    `json:"url"`
	LocalService string    `json:"localService"`
	StartedAt    time.Time `json:"startedAt"`
	Error        string    `json:"error"`
}

type QuickTunnelService struct {
	Exe        string
	Store      store.Store
	newCommand func(ctx context.Context, exe string, args []string) *exec.Cmd

	mu           sync.Mutex
	seq          uint64
	cancel       context.CancelFunc
	done         chan struct{}
	running      bool
	starting     bool
	stopping     bool
	publicURL    string
	localService string
	startedAt    time.Time
	exitError    string
	logs         *lineRing
}

func (s *QuickTunnelService) resolveExe() string {
	if exe := strings.TrimSpace(s.Exe); exe != "" {
		return exe
	}
	if s.Store.Dir != "" {
		if settings, err := s.Store.LoadSettings(); err == nil && strings.TrimSpace(settings.CloudflaredExe) != "" {
			return strings.TrimSpace(settings.CloudflaredExe)
		}
	}
	return store.DefaultCloudflaredExe()
}

func normalizeQuickService(service string) (string, error) {
	service = normalizeService(service)
	parsed, err := url.Parse(service)
	if err != nil || parsed.Host == "" {
		return "", errors.New("请填写有效的本地服务地址，例如 http://127.0.0.1:8080")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("临时隧道目前支持 HTTP/HTTPS 本地服务")
	}
	if parsed.Hostname() == "" || parsed.Port() == "" {
		return "", errors.New("请填写完整的本地地址和端口，例如 http://127.0.0.1:8080")
	}
	parsed.Scheme = scheme
	return parsed.String(), nil
}

func (s *QuickTunnelService) Start(service string) (QuickTunnelState, error) {
	normalized, err := normalizeQuickService(service)
	if err != nil {
		return s.Status(), err
	}
	s.mu.Lock()
	if s.running || s.starting {
		state := s.stateLocked()
		s.mu.Unlock()
		return state, errors.New("临时隧道已在运行")
	}
	exe := s.resolveExe()
	if exe == "" {
		s.mu.Unlock()
		return s.Status(), errors.New("未找到 cloudflared，请检查安装包是否完整")
	}
	base := s.Store.Dir
	if base == "" {
		base = os.TempDir()
	}
	configPath, cfgErr := ensureNeutralCLIConfig(base)
	if cfgErr != nil {
		s.mu.Unlock()
		return s.Status(), fmt.Errorf("准备 cloudflared 配置失败：%w", cfgErr)
	}
	ctx, cancel := context.WithCancel(context.Background())
	args := []string{"tunnel", "--no-autoupdate", "--config", configPath, "--url", normalized}
	var cmd *exec.Cmd
	if s.newCommand != nil {
		cmd = s.newCommand(ctx, exe, args)
	} else {
		cmd = exec.CommandContext(ctx, exe, args...)
	}
	hideConsole(cmd)
	env := cmd.Env
	if env == nil {
		env = os.Environ()
	}
	cmd.Env = append(append([]string(nil), env...), "NO_AUTOUPDATE=true")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		s.mu.Unlock()
		return s.Status(), err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		s.mu.Unlock()
		return s.Status(), err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		s.mu.Unlock()
		return s.Status(), fmt.Errorf("启动临时隧道失败：%w", err)
	}
	s.seq++
	seq := s.seq
	done := make(chan struct{})
	s.cancel = cancel
	s.done = done
	s.running = true
	s.starting = true
	s.stopping = false
	s.publicURL = ""
	s.localService = normalized
	s.startedAt = time.Now()
	s.exitError = ""
	s.logs = newLineRing(logLinesPerTunnel)
	s.mu.Unlock()

	var readers sync.WaitGroup
	readers.Add(2)
	scan := func(reader io.Reader) {
		defer readers.Done()
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, 64*1024), 64*1024)
		for scanner.Scan() {
			s.handleLine(seq, scanner.Text())
		}
	}
	go scan(stdout)
	go scan(stderr)
	go func() {
		readers.Wait()
		waitErr := cmd.Wait()
		s.finish(seq, cancel, done, waitErr)
	}()
	go func() {
		timer := time.NewTimer(quickStartTimeout)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
			s.mu.Lock()
			if s.seq == seq && s.starting && s.publicURL == "" {
				s.starting = false
				s.stopping = true
				s.exitError = "创建临时隧道超时，请检查网络后重试"
				cancel()
			}
			s.mu.Unlock()
		}
	}()
	return s.Status(), nil
}

func (s *QuickTunnelService) handleLine(seq uint64, line string) {
	line = strings.TrimRight(line, "\r\n")
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seq != seq {
		return
	}
	if s.logs != nil {
		s.logs.add(line)
	}
	if s.publicURL == "" {
		if found := quickTunnelURLRe.FindString(line); found != "" {
			s.publicURL = found
			s.starting = false
		}
	}
}

func (s *QuickTunnelService) finish(seq uint64, cancel context.CancelFunc, done chan struct{}, waitErr error) {
	cancel()
	s.mu.Lock()
	if s.seq == seq {
		s.running = false
		s.starting = false
		s.cancel = nil
		s.done = nil
		if !s.stopping && s.exitError == "" {
			if s.publicURL == "" {
				if msg := lastQuickLog(s.logs); msg != "" {
					s.exitError = msg
				} else if waitErr != nil {
					s.exitError = "临时隧道启动失败：" + waitErr.Error()
				} else {
					s.exitError = "临时隧道未返回公网地址"
				}
			} else if waitErr != nil {
				s.exitError = "临时隧道已退出：" + waitErr.Error()
			} else {
				s.exitError = "临时隧道已退出"
			}
		}
		s.stopping = false
	}
	s.mu.Unlock()
	close(done)
}

func lastQuickLog(logs *lineRing) string {
	if logs == nil {
		return ""
	}
	lines := strings.Split(logs.tail(), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "+---") || strings.HasPrefix(line, "|") {
			continue
		}
		runes := []rune(line)
		if len(runes) > 300 {
			return string(runes[:300]) + "…"
		}
		return line
	}
	return ""
}

func (s *QuickTunnelService) Stop() error {
	s.mu.Lock()
	if !s.running && !s.starting {
		s.mu.Unlock()
		return nil
	}
	s.stopping = true
	s.starting = false
	s.publicURL = ""
	cancel := s.cancel
	done := s.done
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(stopTimeout):
			return errors.New("停止临时隧道超时")
		}
	}
	return nil
}

func (s *QuickTunnelService) ServiceShutdown() error {
	return s.Stop()
}

func (s *QuickTunnelService) stateLocked() QuickTunnelState {
	return QuickTunnelState{
		Running:      s.running,
		Starting:     s.starting,
		URL:          s.publicURL,
		LocalService: s.localService,
		StartedAt:    s.startedAt,
		Error:        s.exitError,
	}
}

func (s *QuickTunnelService) Status() QuickTunnelState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stateLocked()
}

func (s *QuickTunnelService) Logs() (string, error) {
	s.mu.Lock()
	logs := s.logs
	s.mu.Unlock()
	if logs == nil {
		return "", nil
	}
	return logs.tail(), nil
}

func (s *QuickTunnelService) OpenURL() error {
	s.mu.Lock()
	publicURL := s.publicURL
	s.mu.Unlock()
	if publicURL == "" {
		return errors.New("临时隧道尚未生成公网地址")
	}
	parsed, err := url.Parse(publicURL)
	if err != nil || parsed.Scheme != "https" || !strings.HasSuffix(strings.ToLower(parsed.Hostname()), ".trycloudflare.com") {
		return errors.New("临时隧道公网地址无效")
	}
	return browser.LaunchURL(browser.KindDefault, "", publicURL)
}
