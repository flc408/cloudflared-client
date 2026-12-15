//go:build windows

package services

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"cloudflared-client/internal/frpstore"
	"cloudflared-client/internal/store"
)

type FrpServerView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Addr     string `json:"addr"`
	Port     int    `json:"port"`
	HasToken bool   `json:"hasToken"`
}

type FrpProxyView struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	ServerID     string    `json:"serverId"`
	ServerName   string    `json:"serverName"`
	ServerAddr   string    `json:"serverAddr"`
	Type         string    `json:"type"`
	LocalIP      string    `json:"localIp"`
	LocalPort    int       `json:"localPort"`
	RemotePort   int       `json:"remotePort"`
	CustomDomain string    `json:"customDomain"`
	Link         string    `json:"link"`
	Running      bool      `json:"running"`
	StartedAt    time.Time `json:"startedAt"`
	ExitError    string    `json:"exitError"`
	ConfigPath   string    `json:"configPath"`
}

type FrpService struct {
	Store    *frpstore.Store
	Settings store.Store
	FrpcExe  string

	mu      sync.Mutex
	procs   map[string]*frpProcess
	newProc func(proxyID, configPath string) (*exec.Cmd, error)
}

type frpProcess struct {
	id        string
	cmd       *exec.Cmd
	startedAt time.Time
	done      chan struct{}
	logs      *lineRing

	mu      sync.Mutex
	exited  bool
	exitErr error
}

func (p *frpProcess) running() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.exited
}

func (p *frpProcess) markExited(err error) {
	p.mu.Lock()
	p.exited = true
	p.exitErr = err
	p.mu.Unlock()
}

func (p *frpProcess) exitMessage() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.exitErr != nil {
		return p.exitErr.Error()
	}
	if p.exited {
		return "frpc 进程已退出"
	}
	return ""
}

func (p *frpProcess) scan(scanner *bufio.Scanner) {
	scanner.Buffer(make([]byte, 64*1024), 64*1024)
	for scanner.Scan() {
		p.logs.add(scanner.Text())
	}
}

func (s *FrpService) configDir() string {
	return filepath.Join(s.Store.DataDir, "frp")
}

func (s *FrpService) configPath(proxyID string) string {
	return filepath.Join(s.configDir(), proxyID+".toml")
}

func (s *FrpService) ListServers() ([]FrpServerView, error) {
	list, err := s.Store.ListServers()
	if err != nil {
		return nil, err
	}
	out := make([]FrpServerView, 0, len(list))
	for _, srv := range list {
		out = append(out, FrpServerView{ID: srv.ID, Name: srv.Name, Addr: srv.Addr, Port: srv.Port, HasToken: srv.TokenEnc != ""})
	}
	return out, nil
}

func (s *FrpService) SaveServer(id, name, addr string, port int, token string) error {
	if id != "" && s.serverUsedByRunningProxy(id) {
		return errors.New("该服务器正被运行中的映射使用，请先停止映射再修改")
	}
	_, err := s.Store.SaveServer(id, name, addr, port, token)
	return err
}

func (s *FrpService) serverUsedByRunningProxy(serverID string) bool {
	s.mu.Lock()
	running := map[string]bool{}
	for id, p := range s.procs {
		if p != nil && p.running() {
			running[id] = true
		}
	}
	s.mu.Unlock()
	if len(running) == 0 {
		return false
	}
	proxies, err := s.Store.ListProxies()
	if err != nil {
		return false
	}
	for _, p := range proxies {
		if p.ServerID == serverID && running[p.ID] {
			return true
		}
	}
	return false
}

func (s *FrpService) proxyRunning(proxyID string) bool {
	s.mu.Lock()
	p := s.procs[proxyID]
	s.mu.Unlock()
	return p != nil && p.running()
}

func (s *FrpService) DeleteServer(id string) error {
	return s.Store.DeleteServer(id)
}

func (s *FrpService) ListProxies() ([]FrpProxyView, error) {
	servers, err := s.Store.ListServers()
	if err != nil {
		return nil, err
	}
	byID := map[string]frpstore.Server{}
	for _, srv := range servers {
		byID[srv.ID] = srv
	}
	proxies, err := s.Store.ListProxies()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	procs := make(map[string]*frpProcess, len(s.procs))
	for id, p := range s.procs {
		procs[id] = p
	}
	s.mu.Unlock()
	out := make([]FrpProxyView, 0, len(proxies))
	for _, p := range proxies {
		srv := byID[p.ServerID]
		link := ""
		if p.Type == "tcp" {
			link = fmt.Sprintf("%s:%d", srv.Addr, p.RemotePort)
		} else if p.CustomDomain != "" {
			link = p.Type + "://" + p.CustomDomain
		}
		view := FrpProxyView{
			ID: p.ID, Name: p.Name, ServerID: p.ServerID, ServerName: srv.Name, ServerAddr: srv.Addr,
			Type: p.Type, LocalIP: p.LocalIP, LocalPort: p.LocalPort, RemotePort: p.RemotePort,
			CustomDomain: p.CustomDomain, Link: link, ConfigPath: s.configPath(p.ID),
		}
		if proc := procs[p.ID]; proc != nil {
			view.Running = proc.running()
			view.StartedAt = proc.startedAt
			view.ExitError = proc.exitMessage()
		}
		out = append(out, view)
	}
	return out, nil
}

func (s *FrpService) SaveProxy(p frpstore.Proxy) (frpstore.Proxy, error) {
	if p.ID != "" && s.proxyRunning(p.ID) {
		return frpstore.Proxy{}, errors.New("该映射正在运行，请先停止再修改配置")
	}
	return s.Store.SaveProxy(p)
}

func (s *FrpService) DeleteProxy(id string) error {
	if err := s.Stop(id); err != nil {
		return err
	}
	_ = os.Remove(s.configPath(id))
	return s.Store.DeleteProxy(id)
}

func (s *FrpService) renderConfig(p frpstore.Proxy) (string, error) {
	srv, token, err := s.Store.ServerCredentials(p.ServerID)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "serverAddr = %q\n", srv.Addr)
	fmt.Fprintf(&b, "serverPort = %d\n\n", srv.Port)
	if token != "" {
		b.WriteString("auth.method = \"token\"\n")
		fmt.Fprintf(&b, "auth.token = %q\n\n", token)
	}
	b.WriteString("[[proxies]]\n")
	fmt.Fprintf(&b, "name = %q\n", p.Name)
	fmt.Fprintf(&b, "type = %q\n", p.Type)
	if p.Type == "tcp" || p.Type == "udp" {
		fmt.Fprintf(&b, "localIP = %q\n", p.LocalIP)
		fmt.Fprintf(&b, "localPort = %d\n", p.LocalPort)
		fmt.Fprintf(&b, "remotePort = %d\n", p.RemotePort)
	} else {
		fmt.Fprintf(&b, "localIP = %q\n", p.LocalIP)
		fmt.Fprintf(&b, "localPort = %d\n", p.LocalPort)
		fmt.Fprintf(&b, "customDomains = [%q]\n", p.CustomDomain)
	}
	return b.String(), nil
}

func (s *FrpService) WriteConfig(proxyID string) (string, error) {
	p, err := s.Store.ProxyByID(proxyID)
	if err != nil {
		return "", err
	}
	text, err := s.renderConfig(p)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.configDir(), 0o700); err != nil {
		return "", err
	}
	path := s.configPath(proxyID)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return path, nil
}

func (s *FrpService) Start(proxyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	exe := strings.TrimSpace(s.FrpcExe)
	if exe == "" {
		return errors.New("请先在 FRP 页面设置 frpc.exe 路径")
	}
	if _, err := os.Stat(exe); err != nil {
		return fmt.Errorf("frpc.exe 不可用：%w", err)
	}
	if s.procs == nil {
		s.procs = map[string]*frpProcess{}
	}
	if p := s.procs[proxyID]; p != nil && p.running() {
		return errors.New("该映射已在运行")
	}
	configPath, err := s.WriteConfig(proxyID)
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	if s.newProc != nil {
		cmd, err = s.newProc(proxyID, configPath)
	} else {
		cmd = exec.Command(exe, "-c", configPath)
	}
	if err != nil {
		return err
	}
	hideConsole(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动 frpc 失败：%w", err)
	}
	p := &frpProcess{id: proxyID, cmd: cmd, startedAt: time.Now(), done: make(chan struct{}), logs: newLineRing(logLinesPerTunnel)}
	s.procs[proxyID] = p
	var readers sync.WaitGroup
	readers.Add(2)
	go func() { defer readers.Done(); p.scan(bufio.NewScanner(stdout)) }()
	go func() { defer readers.Done(); p.scan(bufio.NewScanner(stderr)) }()
	go func() {
		readers.Wait()
		err := cmd.Wait()
		p.markExited(err)
		close(p.done)
	}()
	return nil
}

func (s *FrpService) Stop(proxyID string) error {
	s.mu.Lock()
	p := s.procs[proxyID]
	s.mu.Unlock()
	if p == nil || !p.running() {
		return nil
	}
	if err := p.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("停止 frpc 失败：%w", err)
	}
	select {
	case <-p.done:
		return nil
	case <-time.After(stopTimeout):
		return errors.New("停止 frpc 超时")
	}
}

func (s *FrpService) Runtime() []FrpProxyView {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]FrpProxyView, 0, len(s.procs))
	for _, p := range s.procs {
		out = append(out, FrpProxyView{ID: p.id, Running: p.running(), StartedAt: p.startedAt, ExitError: p.exitMessage()})
	}
	return out
}

func (s *FrpService) Logs(proxyID string) (string, error) {
	s.mu.Lock()
	p := s.procs[proxyID]
	s.mu.Unlock()
	if p == nil {
		return "", nil
	}
	return p.logs.tail(), nil
}

func (s *FrpService) ServiceShutdown() error {
	s.mu.Lock()
	ids := make([]string, 0, len(s.procs))
	for id, p := range s.procs {
		if p.running() {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	for _, id := range ids {
		_ = s.Stop(id)
	}
	return nil
}

func (s *FrpService) SetFrpcExe(path string) error {
	path = strings.Trim(strings.TrimSpace(path), `"`)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Settings.Dir != "" {
		st, err := s.Settings.LoadSettings()
		if err != nil {
			return fmt.Errorf("读取 FRP 设置失败：%w", err)
		}
		st.FrpcExe = path
		if err := s.Settings.SaveSettings(st); err != nil {
			return fmt.Errorf("保存 frpc 路径失败：%w", err)
		}
	}
	s.FrpcExe = path
	return nil
}

func (s *FrpService) FrpcStatus() (string, bool) {
	s.mu.Lock()
	path := strings.TrimSpace(s.FrpcExe)
	s.mu.Unlock()
	if path == "" {
		return "", false
	}
	_, err := os.Stat(path)
	return path, err == nil
}

func (s *FrpService) ConfigPreview(proxyID string) (string, error) {
	p, err := s.Store.ProxyByID(proxyID)
	if err != nil {
		return "", err
	}
	text, err := s.renderConfig(p)
	if err != nil {
		return "", err
	}
	if lines := strings.Split(text, "\n"); len(lines) > 0 {
		for i, line := range lines {
			if strings.HasPrefix(line, "auth.token = ") {
				lines[i] = "auth.token = \"******\""
			}
		}
		text = strings.Join(lines, "\n")
	}
	return text, nil
}

var _ = strconv.Itoa
