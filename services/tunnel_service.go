//go:build windows

package services

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"cloudflared-client/internal/accounts"
	"cloudflared-client/internal/browser"
	"cloudflared-client/internal/cfd"
	"cloudflared-client/internal/runner"
	"cloudflared-client/internal/store"
)

const loginTimeout = 5 * time.Minute

const tunnelOpTimeout = 45 * time.Second

var launchLoginBrowser = browser.LaunchURL

func loginArgs(kind string) []string {
	args := []string{"tunnel", "login"}
	if override := browser.LoginURLOverride(kind); override != "" {
		args = append(args, "--loginURL", override)
	}
	return args
}

type LoginState struct {
	Running     bool   `json:"running"`
	Error       string `json:"error"`
	CertReady   bool   `json:"certReady"`
	Mode        string `json:"mode"`
	AccountID   string `json:"accountId"`
	AccountName string `json:"accountName"`
}

type TunnelRoute struct {
	Hostname string `json:"hostname"`
	Path     string `json:"path"`
	Service  string `json:"service"`
	DNSBound bool   `json:"dnsBound"`
}

type TunnelView struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	CreatedAt time.Time     `json:"createdAt"`
	Conns     []any         `json:"conns"`
	Routes    []TunnelRoute `json:"routes"`
}

type TunnelList struct {
	AccountID   string       `json:"accountId"`
	Tunnels     []TunnelView `json:"tunnels"`
	RoutesError string       `json:"routesError"`
}

type TunnelService struct {
	Exe        string
	CertPath   string
	ConfigPath string
	APIBase    string
	R          runner.Runner
	Store      store.Store
	Profiles   *accounts.Store

	mu               sync.Mutex
	loginRunning     bool
	loginError       string
	loginMode        string
	loginAccountID   string
	loginAccountName string
	loginCancel      context.CancelFunc
	loginDone        chan struct{}

	procMu     sync.Mutex
	procs      map[string]*managedTunnel
	newCommand func(name string) (*exec.Cmd, error)
}

func NewTunnelService(exe string, st store.Store) *TunnelService {
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".cloudflared")
	return &TunnelService{
		Exe:        exe,
		CertPath:   filepath.Join(dir, "cert.pem"),
		ConfigPath: filepath.Join(dir, "config.yml"),
		R:          runner.Local{},
		Store:      st,
		procs:      map[string]*managedTunnel{},
	}
}

type activePaths struct {
	AccountID  string
	CertPath   string
	ConfigPath string
	Legacy     bool
}

func (s *TunnelService) activePaths() (activePaths, error) {
	if s.Profiles != nil {
		acc, err := s.Profiles.Active()
		if err != nil {
			return activePaths{}, err
		}
		return activePaths{AccountID: acc.ID, CertPath: acc.CertPath, ConfigPath: acc.ConfigPath, Legacy: acc.Legacy}, nil
	}
	return activePaths{CertPath: s.CertPath, ConfigPath: s.ConfigPath, Legacy: true}, nil
}

func ensureNeutralCLIConfig(base string) (string, error) {
	if base == "" {
		return "", errors.New("未配置客户端数据目录")
	}
	dir := filepath.Join(base, "cli")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	const neutral = "ingress:\n  - service: http_status:404\n"
	path := filepath.Join(dir, "isolated-config.yml")
	if b, err := os.ReadFile(path); err == nil && string(b) == neutral {
		return path, nil
	}
	tmp, err := os.CreateTemp(dir, "isolated-*.tmp")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	if _, err := tmp.WriteString(neutral); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return "", err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return "", err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		if _, statErr := os.Stat(path); statErr == nil {
			return path, nil
		}
		return "", err
	}
	return path, nil
}

func (s *TunnelService) isolatedCLIConfig(paths activePaths) (string, error) {
	base := s.Store.Dir
	if base == "" && paths.CertPath != "" {
		base = filepath.Dir(paths.CertPath)
	}
	if base == "" {
		return "", errors.New("未配置客户端数据目录")
	}
	return ensureNeutralCLIConfig(base)
}

func (s *TunnelService) clientForPaths(paths activePaths) (cfd.Client, error) {
	if _, err := os.Stat(paths.CertPath); err != nil {
		if os.IsNotExist(err) {
			return cfd.Client{}, errors.New("未找到 cert.pem，请先执行「登录授权」或导入账号")
		}
		return cfd.Client{}, err
	}
	cliConfig, err := s.isolatedCLIConfig(paths)
	if err != nil {
		return cfd.Client{}, fmt.Errorf("准备账号隔离配置失败：%w", err)
	}
	return cfd.Client{Exe: s.Exe, CertPath: paths.CertPath, ConfigPath: cliConfig, APIBase: s.APIBase, R: s.R}, nil
}

func (s *TunnelService) client() (cfd.Client, error) {
	paths, err := s.activePaths()
	if err != nil {
		return cfd.Client{}, err
	}
	return s.clientForPaths(paths)
}

func (s *TunnelService) Version() (string, error) {
	c := cfd.Client{Exe: s.Exe, R: s.R}
	return c.Version(context.Background())
}

func (s *TunnelService) List() (TunnelList, error) {
	paths, err := s.activePaths()
	if err != nil {
		return TunnelList{}, err
	}
	c, err := s.clientForPaths(paths)
	if err != nil {
		return TunnelList{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), tunnelOpTimeout)
	defer cancel()
	ctx, cancelRoutes := context.WithCancel(ctx)
	defer cancelRoutes()
	type dnsRoutes struct {
		domains map[string][]string
		err     error
	}
	dnsCh := make(chan dnsRoutes, 1)
	go func() {
		domains, dnsErr := c.RouteHostnames(ctx)
		dnsCh <- dnsRoutes{domains: domains, err: dnsErr}
	}()
	infos, err := c.ListTunnels(ctx)
	if err != nil {
		cancelRoutes()
		return TunnelList{}, err
	}
	dnsRes := <-dnsCh
	domains, dnsErr := dnsRes.domains, dnsRes.err
	out := TunnelList{AccountID: paths.AccountID, Tunnels: make([]TunnelView, 0, len(infos))}
	var warnings []string
	if dnsErr != nil {
		warnings = append(warnings, dnsErr.Error())
	}
	var defaultCfg cfd.Config
	var defaultExists bool
	var defaultErr error
	if paths.ConfigPath != "" {
		defaultCfg, defaultExists, defaultErr = loadConfigOptional(paths.ConfigPath)
		if defaultErr != nil {
			warnings = append(warnings, "本地端口规则读取失败："+defaultErr.Error())
		}
	}
	for _, t := range infos {
		view := TunnelView{ID: t.ID, Name: t.Name, CreatedAt: t.CreatedAt, Conns: t.Conns, Routes: make([]TunnelRoute, 0)}
		var cfg cfd.Config
		if paths.ConfigPath != "" && defaultErr == nil {
			cfgPath, pathErr := resolveTunnelConfigPath(paths.ConfigPath, defaultCfg, defaultExists, t.Name, t.ID)
			if pathErr != nil {
				warnings = append(warnings, fmt.Sprintf("读取 %s 配置失败：%v", t.Name, pathErr))
			} else if cfgPath == paths.ConfigPath {
				if defaultExists && configOwnedBy(defaultCfg, t.Name, t.ID) {
					cfg = defaultCfg
				}
			} else {
				perCfg, exists, perr := loadConfigOptional(cfgPath)
				if perr != nil {
					warnings = append(warnings, fmt.Sprintf("读取 %s 配置失败：%v", t.Name, perr))
				} else if exists {
					if configOwnedBy(perCfg, t.Name, t.ID) {
						cfg = perCfg
					} else {
						warnings = append(warnings, fmt.Sprintf("配置文件 %s 不属于隧道 %s", filepath.Base(cfgPath), t.Name))
					}
				}
			}
		}
		view.Routes = buildTunnelRoutes(cfg, domains[strings.ToLower(t.ID)])
		out.Tunnels = append(out.Tunnels, view)
	}
	out.RoutesError = strings.Join(warnings, "；")
	return out, nil
}

func loadConfigOptional(path string) (cfd.Config, bool, error) {
	if path == "" {
		return cfd.Config{}, false, nil
	}
	cfg, err := cfd.LoadConfig(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfd.Config{}, false, nil
	}
	if err != nil {
		return cfd.Config{}, false, err
	}
	return cfg, true, nil
}

func configOwnedBy(cfg cfd.Config, name, id string) bool {
	configured := strings.TrimSpace(cfg.Tunnel)
	if configured == "" {
		return false
	}
	if name != "" && strings.EqualFold(configured, name) {
		return true
	}
	return id != "" && strings.EqualFold(configured, id)
}

func resolveTunnelConfigPath(defaultPath string, defaultCfg cfd.Config, defaultExists bool, name, id string) (string, error) {
	if defaultPath == "" {
		return "", errors.New("未配置 config.yml 路径")
	}
	if defaultExists && configOwnedBy(defaultCfg, name, id) {
		return defaultPath, nil
	}
	perPath := filepath.Join(filepath.Dir(defaultPath), "tunnels", safeFileName(name)+".yml")
	if !defaultExists {
		if _, err := os.Stat(perPath); err == nil {
			return perPath, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		return defaultPath, nil
	}
	return perPath, nil
}

func routeRuleKey(host, path string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".") + "\x00" + strings.TrimSpace(path)
}

func buildTunnelRoutes(cfg cfd.Config, dnsHosts []string) []TunnelRoute {
	routes := make([]TunnelRoute, 0)
	seen := map[string]bool{}
	dnsBound := map[string]bool{}
	for _, host := range dnsHosts {
		dnsBound[strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")] = true
		matched := false
		for _, r := range cfg.Ingress {
			if r.Hostname == "" || isCatchAllRule(r) || !strings.EqualFold(strings.TrimSuffix(r.Hostname, "."), host) {
				continue
			}
			key := routeRuleKey(r.Hostname, r.Path)
			if seen[key] {
				continue
			}
			routes = append(routes, TunnelRoute{Hostname: r.Hostname, Path: r.Path, Service: r.Service, DNSBound: true})
			seen[key] = true
			matched = true
		}
		if !matched {
			key := routeRuleKey(host, "")
			if !seen[key] {
				routes = append(routes, TunnelRoute{Hostname: host, DNSBound: true})
				seen[key] = true
			}
		}
	}
	for _, r := range cfg.Ingress {
		if r.Hostname == "" || isCatchAllRule(r) {
			continue
		}
		key := routeRuleKey(r.Hostname, r.Path)
		if seen[key] {
			continue
		}
		routes = append(routes, TunnelRoute{
			Hostname: r.Hostname,
			Path:     r.Path,
			Service:  r.Service,
			DNSBound: dnsBound[strings.TrimSuffix(strings.ToLower(strings.TrimSpace(r.Hostname)), ".")],
		})
		seen[key] = true
	}
	return routes
}

func isCatchAllRule(r cfd.Rule) bool {
	return r.Hostname == "" && strings.TrimSpace(r.Service) == "http_status:404"
}

func normalizeService(service string) string {
	service = strings.TrimSpace(service)
	if service == "" {
		return ""
	}
	if _, err := strconv.Atoi(service); err == nil {
		return "http://127.0.0.1:" + service
	}
	if !strings.Contains(service, "://") {
		if _, _, err := net.SplitHostPort(service); err == nil {
			return "http://" + service
		}
	}
	return service
}

func (s *TunnelService) BindRoute(tunnel, hostname, service string) error {
	return s.bindRoute(tunnel, hostname, "", service)
}

func (s *TunnelService) BindRoutePath(tunnel, hostname, path, service string) error {
	return s.bindRoute(tunnel, hostname, path, service)
}

func (s *TunnelService) bindRoute(tunnel, hostname, path, service string) error {
	tunnel = strings.TrimSpace(tunnel)
	hostname = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(hostname)), ".")
	path = strings.TrimSpace(path)
	service = normalizeService(service)
	if tunnel == "" {
		return errors.New("缺少隧道名称")
	}
	if hostname == "" {
		return errors.New("请填写要绑定的域名")
	}
	if strings.ContainsAny(hostname, " /\\:") {
		return errors.New("域名格式不正确，请只填写主机名，例如 app.example.com")
	}
	if path != "" && (!strings.HasPrefix(path, "/") || strings.ContainsAny(path, " \t\r\n")) {
		return errors.New("路径格式不正确，请以 / 开头且不含空白，例如 /api")
	}
	if service == "" {
		return errors.New("请填写本地服务地址或端口")
	}
	paths, err := s.activePaths()
	if err != nil {
		return err
	}
	if paths.ConfigPath == "" {
		return errors.New("未配置 config.yml 路径")
	}
	c, err := s.clientForPaths(paths)
	if err != nil {
		return err
	}
	ctx := context.Background()
	infos, err := c.ListTunnels(ctx)
	if err != nil {
		return err
	}
	var target *cfd.TunnelInfo
	for i := range infos {
		if strings.EqualFold(infos[i].Name, tunnel) || strings.EqualFold(infos[i].ID, tunnel) {
			target = &infos[i]
			break
		}
	}
	if target == nil {
		return fmt.Errorf("未找到隧道 %s", tunnel)
	}
	tunnelName := target.Name
	if tunnelName == "" {
		tunnelName = tunnel
	}
	alreadyBound := false
	if domains, dnsErr := c.RouteHostnames(ctx); dnsErr == nil {
		for _, h := range domains[strings.ToLower(target.ID)] {
			if strings.EqualFold(h, hostname) {
				alreadyBound = true
				break
			}
		}
	}
	if !alreadyBound {
		dnsTarget := target.ID
		if dnsTarget == "" {
			dnsTarget = tunnelName
		}
		if err := c.RouteDNS(ctx, dnsTarget, hostname, false); err != nil {
			return err
		}
	}
	defaultCfg, defaultExists, err := loadConfigOptional(paths.ConfigPath)
	if err != nil {
		return fmt.Errorf("读取本地配置失败：%w", err)
	}
	configPath, err := resolveTunnelConfigPath(paths.ConfigPath, defaultCfg, defaultExists, tunnelName, target.ID)
	if err != nil {
		return err
	}
	var cfg cfd.Config
	if configPath == paths.ConfigPath {
		if defaultExists {
			if strings.TrimSpace(defaultCfg.Tunnel) != "" && !configOwnedBy(defaultCfg, tunnelName, target.ID) {
				return errors.New("config.yml 属于其他隧道，已取消写入")
			}
			cfg = defaultCfg
		}
	} else {
		perCfg, exists, perr := loadConfigOptional(configPath)
		if perr != nil {
			return fmt.Errorf("读取隧道配置失败：%w", perr)
		}
		if exists {
			if strings.TrimSpace(perCfg.Tunnel) != "" && !configOwnedBy(perCfg, tunnelName, target.ID) {
				return errors.New("隧道配置文件属于其他隧道，已取消写入")
			}
			cfg = perCfg
		}
	}
	cfg.Tunnel = tunnelName
	if cfg.CredentialsFile == "" && target.ID != "" {
		cfg.CredentialsFile = filepath.Join(filepath.Dir(paths.CertPath), target.ID+".json")
	}
	ingress := make([]cfd.Rule, 0, len(cfg.Ingress)+2)
	replaced := false
	for _, r := range cfg.Ingress {
		if isCatchAllRule(r) {
			continue
		}
		if r.Hostname != "" && strings.EqualFold(strings.TrimSuffix(r.Hostname, "."), hostname) && strings.TrimSpace(r.Path) == path {
			if !replaced {
				r.Hostname = hostname
				r.Path = path
				r.Service = service
				ingress = append(ingress, r)
				replaced = true
			}
			continue
		}
		ingress = append(ingress, r)
	}
	if !replaced {
		newRule := cfd.Rule{Hostname: hostname, Path: path, Service: service}
		if path != "" {
			insertAt := len(ingress)
			for i, r := range ingress {
				if r.Hostname != "" && strings.EqualFold(strings.TrimSuffix(r.Hostname, "."), hostname) && strings.TrimSpace(r.Path) == "" {
					insertAt = i
					break
				}
			}
			ingress = append(ingress, cfd.Rule{})
			copy(ingress[insertAt+1:], ingress[insertAt:])
			ingress[insertAt] = newRule
		} else {
			ingress = append(ingress, newRule)
		}
	}
	cfg.Ingress = append(ingress, cfd.Rule{Service: "http_status:404"})
	return cfd.SaveConfig(configPath, cfg)
}

func (s *TunnelService) Create(name string) (cfd.TunnelInfo, error) {
	paths, err := s.activePaths()
	if err != nil {
		return cfd.TunnelInfo{}, err
	}
	c, err := s.clientForPaths(paths)
	if err != nil {
		return cfd.TunnelInfo{}, err
	}
	dir := filepath.Dir(paths.CertPath)
	if paths.ConfigPath != "" {
		dir = filepath.Dir(paths.ConfigPath)
	}
	tempCred := filepath.Join(dir, safeFileName(name)+".json")
	ctx, cancel := context.WithTimeout(context.Background(), tunnelOpTimeout)
	defer cancel()
	t, err := c.CreateTunnelWithCredential(ctx, name, tempCred)
	if err != nil {
		return cfd.TunnelInfo{}, err
	}
	if t.ID != "" {
		desired := filepath.Join(dir, t.ID+".json")
		if tempCred != desired {
			if _, statErr := os.Stat(tempCred); statErr == nil {
				_ = os.Rename(tempCred, desired)
			}
		}
	}
	return t, nil
}

func safeFileName(name string) string {
	name = strings.TrimSpace(name)
	replacer := strings.NewReplacer("\\", "_", "/", "_", ":", "_", "*", "_", "?", "_", `"`, "_", "<", "_", ">", "_", "|", "_")
	name = replacer.Replace(name)
	if name == "" {
		return "tunnel"
	}
	return name
}

func (s *TunnelService) Delete(name string, force bool) error {
	c, err := s.client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), tunnelOpTimeout)
	defer cancel()
	return c.DeleteTunnel(ctx, name, force)
}

func (s *TunnelService) DomainSuffixes() ([]string, error) {
	paths, err := s.activePaths()
	if err != nil {
		return nil, err
	}
	c, err := s.clientForPaths(paths)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), tunnelOpTimeout)
	defer cancel()
	return c.ZoneNames(ctx)
}

func (s *TunnelService) RouteDNS(tunnel, hostname string, overwrite bool) error {
	c, err := s.client()
	if err != nil {
		return err
	}
	return c.RouteDNS(context.Background(), tunnel, hostname, overwrite)
}

func (s *TunnelService) loginBrowserSelection() (kind, customExe string, err error) {
	settings, err := s.Store.LoadSettings()
	if err != nil {
		return "", "", err
	}
	kind = browser.NormalizeKind(settings.LoginBrowser)
	customExe = settings.CustomBrowserExe
	if kind != browser.KindDefault {
		if _, err := browser.ResolveExe(kind, customExe); err != nil {
			return "", "", err
		}
	}
	return kind, customExe, nil
}

func runLoginStream(r runner.Runner, ctx context.Context, exe string, args, env []string, onLine func(string)) (runner.Result, error) {
	if sr, ok := r.(runner.StreamRunner); ok {
		return sr.RunStream(ctx, exe, args, env, onLine)
	}
	return r.Run(ctx, exe, args, env)
}

func (s *TunnelService) StartLogin() error {
	s.mu.Lock()
	if s.loginRunning {
		s.mu.Unlock()
		return errors.New("登录授权正在进行中")
	}
	paths, err := s.activePaths()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if _, err := os.Stat(paths.CertPath); err == nil {
		s.mu.Unlock()
		return errors.New("当前账号已有授权证书 cert.pem，无需重复登录")
	}
	if !paths.Legacy {
		s.mu.Unlock()
		return errors.New("该账号请使用「导入证书文件」选择已有的 cert.pem；浏览器登录只写入默认账号目录")
	}
	kind, customExe, err := s.loginBrowserSelection()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	args := loginArgs(kind)
	s.loginRunning = true
	s.loginError = ""
	s.loginMode = "default"
	s.loginAccountID = ""
	s.loginAccountName = ""
	ctx, cancel := context.WithTimeout(context.Background(), loginTimeout)
	done := make(chan struct{})
	s.loginCancel = cancel
	s.loginDone = done
	exe, certPath, r := s.Exe, paths.CertPath, s.R
	s.mu.Unlock()

	go func() {
		defer cancel()
		defer func() {
			s.mu.Lock()
			s.loginRunning = false
			s.loginCancel = nil
			s.loginDone = nil
			s.mu.Unlock()
			close(done)
		}()
		var launchErr error
		launched := false
		onLine := func(line string) {
			if launched || browser.LoginURLOverride(kind) == "" {
				return
			}
			target, parseErr := browser.ParseAuthURL(line)
			if parseErr != nil {
				return
			}
			launched = true
			if err := launchLoginBrowser(kind, customExe, target); err != nil {
				launchErr = fmt.Errorf("打开登录浏览器失败：%w", err)
				cancel()
			}
		}
		res, err := runLoginStream(r, ctx, exe, args, nil, onLine)
		var message string
		switch {
		case launchErr != nil:
			message = launchErr.Error()
		case err != nil:
			if ctx.Err() == context.DeadlineExceeded {
				message = "登录授权超时，请重新发起"
			} else if errors.Is(ctx.Err(), context.Canceled) {
				message = "登录授权已取消"
			} else {
				message = "启动 cloudflared 失败：" + err.Error()
			}
		case res.ExitCode != 0:
			message = strings.TrimSpace(res.Stderr)
			if message == "" {
				message = fmt.Sprintf("登录授权失败（退出码 %d）", res.ExitCode)
			}
		default:
			if _, statErr := os.Stat(certPath); statErr != nil {
				message = "cloudflared 已退出，但未生成 cert.pem"
			}
		}
		s.mu.Lock()
		if message != "" {
			s.loginError = message
		}
		s.mu.Unlock()
	}()
	return nil
}

func (s *TunnelService) StartNewAccountLogin(name string) error {
	if s.Profiles == nil {
		return errors.New("账号存储未初始化")
	}
	name = strings.TrimSpace(name)
	s.mu.Lock()
	if s.loginRunning {
		s.mu.Unlock()
		return errors.New("登录授权正在进行中")
	}
	baseDir := s.Store.Dir
	if baseDir == "" {
		baseDir = s.Profiles.DataDir
	}
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		s.mu.Unlock()
		return err
	}
	tempRoot, err := os.MkdirTemp(baseDir, "login-")
	if err != nil {
		s.mu.Unlock()
		return fmt.Errorf("创建登录临时目录失败：%w", err)
	}
	kind, customExe, err := s.loginBrowserSelection()
	if err != nil {
		_ = os.RemoveAll(tempRoot)
		s.mu.Unlock()
		return err
	}
	args := loginArgs(kind)
	s.loginRunning = true
	s.loginError = ""
	s.loginMode = "add"
	s.loginAccountID = ""
	s.loginAccountName = ""
	ctx, cancel := context.WithTimeout(context.Background(), loginTimeout)
	done := make(chan struct{})
	s.loginCancel = cancel
	s.loginDone = done
	exe, r := s.Exe, s.R
	s.mu.Unlock()

	go func() {
		defer cancel()
		defer func() {
			_ = os.RemoveAll(tempRoot)
			s.mu.Lock()
			s.loginRunning = false
			s.loginCancel = nil
			s.loginDone = nil
			s.mu.Unlock()
			close(done)
		}()
		env := []string{"HOME=" + tempRoot, "USERPROFILE=" + tempRoot}
		var launchErr error
		launched := false
		onLine := func(line string) {
			if launched || browser.LoginURLOverride(kind) == "" {
				return
			}
			target, parseErr := browser.ParseAuthURL(line)
			if parseErr != nil {
				return
			}
			launched = true
			if err := launchLoginBrowser(kind, customExe, target); err != nil {
				launchErr = fmt.Errorf("打开登录浏览器失败：%w", err)
				cancel()
			}
		}
		res, err := runLoginStream(r, ctx, exe, args, env, onLine)
		certPath := filepath.Join(tempRoot, ".cloudflared", "cert.pem")
		var message string
		var imported accounts.Account
		switch {
		case launchErr != nil:
			message = launchErr.Error()
		case err != nil:
			if ctx.Err() == context.DeadlineExceeded {
				message = "登录授权超时，请重新发起"
			} else if errors.Is(ctx.Err(), context.Canceled) {
				message = "登录授权已取消"
			} else {
				message = "启动 cloudflared 失败：" + err.Error()
			}
		case res.ExitCode != 0:
			message = strings.TrimSpace(res.Stderr)
			if message == "" {
				message = fmt.Sprintf("登录授权失败（退出码 %d）", res.ExitCode)
			}
		default:
			acc, importErr := s.Profiles.Import(certPath, name)
			if importErr != nil {
				message = "浏览器授权完成，但导入账号失败：" + importErr.Error()
			} else {
				imported = acc
			}
		}
		s.mu.Lock()
		if message != "" {
			s.loginError = message
		} else {
			s.loginAccountID = imported.ID
			s.loginAccountName = imported.Name
		}
		s.mu.Unlock()
	}()
	return nil
}

func (s *TunnelService) CancelLogin() error {
	s.mu.Lock()
	if !s.loginRunning {
		s.mu.Unlock()
		return nil
	}
	cancel := s.loginCancel
	done := s.loginDone
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			return errors.New("取消授权超时，请重试")
		}
	}
	return nil
}

func (s *TunnelService) LoginStatus() LoginState {
	s.mu.Lock()
	state := LoginState{
		Running:     s.loginRunning,
		Error:       s.loginError,
		Mode:        s.loginMode,
		AccountID:   s.loginAccountID,
		AccountName: s.loginAccountName,
	}
	s.mu.Unlock()
	if state.Mode != "add" {
		if paths, err := s.activePaths(); err == nil && paths.CertPath != "" {
			if _, err := os.Stat(paths.CertPath); err == nil {
				state.CertReady = true
			}
		}
	}
	return state
}
