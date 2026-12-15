//go:build windows

package browser

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	KindDefault = "default"
	KindEdge    = "edge"
	KindChrome  = "chrome"
	KindFirefox = "firefox"
	KindCustom  = "custom"

	LoginBaseURL = "https://dash.cloudflare.com/argotunnel"
	AuthScheme   = "cloudflared-client-auth:"
	protocolKey  = `Software\Classes\cloudflared-client-auth`
)

var startProcess = func(exe string, args []string) error {
	return exec.Command(exe, args...).Start()
}

func NormalizeKind(kind string) string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		return KindDefault
	}
	return kind
}

func cleanCustomExe(path string) string {
	path = strings.TrimSpace(path)
	return strings.Trim(path, `"`)
}

func ValidateSelection(kind, customExe string) error {
	switch NormalizeKind(kind) {
	case KindDefault, KindEdge, KindChrome, KindFirefox:
		return nil
	case KindCustom:
		path := cleanCustomExe(customExe)
		if path == "" {
			return errors.New("请填写自定义浏览器 exe 路径")
		}
		if !filepath.IsAbs(path) {
			return errors.New("自定义浏览器路径必须是绝对路径")
		}
		if !strings.EqualFold(filepath.Ext(path), ".exe") {
			return errors.New("自定义浏览器必须是 .exe 文件")
		}
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("自定义浏览器不存在：%s", path)
		}
		if info.IsDir() {
			return errors.New("自定义浏览器路径不能是目录")
		}
		return nil
	default:
		return fmt.Errorf("不支持的登录浏览器：%s", kind)
	}
}

func LoginURLOverride(kind string) string {
	switch NormalizeKind(kind) {
	case KindEdge, KindChrome, KindFirefox, KindCustom:
		return AuthScheme + LoginBaseURL
	default:
		return ""
	}
}

func NeedsProtocolHandler(kind string) bool {
	switch NormalizeKind(kind) {
	case KindEdge, KindChrome, KindFirefox, KindCustom:
		return true
	default:
		return false
	}
}

func candidatePaths(kind string, getenv func(string) string) []string {
	pf := getenv("ProgramFiles")
	pf86 := getenv("ProgramFiles(x86)")
	local := getenv("LocalAppData")

	var rel []string
	switch NormalizeKind(kind) {
	case KindEdge:
		rel = []string{`Microsoft\Edge\Application\msedge.exe`}
	case KindChrome:
		rel = []string{`Google\Chrome\Application\chrome.exe`}
	case KindFirefox:
		rel = []string{`Mozilla Firefox\firefox.exe`}
	default:
		return nil
	}

	var paths []string
	for _, base := range []string{pf86, pf, local} {
		if base == "" {
			continue
		}
		for _, r := range rel {
			paths = append(paths, filepath.Join(base, r))
		}
	}
	return paths
}

func ResolveExe(kind, customExe string) (string, error) {
	kind = NormalizeKind(kind)
	switch kind {
	case KindEdge, KindChrome, KindFirefox:
		for _, path := range candidatePaths(kind, os.Getenv) {
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				return path, nil
			}
		}
		lookup := map[string]string{
			KindEdge:    "msedge.exe",
			KindChrome:  "chrome.exe",
			KindFirefox: "firefox.exe",
		}[kind]
		if path, err := exec.LookPath(lookup); err == nil {
			return path, nil
		}
		names := map[string]string{
			KindEdge:    "Microsoft Edge",
			KindChrome:  "Google Chrome",
			KindFirefox: "Mozilla Firefox",
		}
		return "", fmt.Errorf("未找到 %s 可执行文件", names[kind])
	case KindCustom:
		path := cleanCustomExe(customExe)
		if err := ValidateSelection(KindCustom, path); err != nil {
			return "", err
		}
		return path, nil
	case KindDefault:
		return "", errors.New("系统默认浏览器由 Windows 启动")
	default:
		return "", fmt.Errorf("不支持的登录浏览器：%s", kind)
	}
}

func ParseLoginURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("授权地址无效：%w", err)
	}
	if !strings.EqualFold(u.Scheme, "https") ||
		!strings.EqualFold(u.Host, "dash.cloudflare.com") ||
		strings.TrimRight(u.Path, "/") != "/argotunnel" {
		return "", errors.New("授权地址不是 Cloudflare 登录页")
	}
	if u.Query().Get("callback") == "" {
		return "", errors.New("授权地址缺少 callback 参数")
	}
	callback, err := url.Parse(u.Query().Get("callback"))
	if err != nil ||
		!strings.EqualFold(callback.Scheme, "https") ||
		!strings.EqualFold(callback.Host, "login.cloudflareaccess.org") ||
		callback.Path == "" || callback.Path == "/" {
		return "", errors.New("授权地址缺少有效的 callback 参数")
	}
	return u.String(), nil
}

func ParseAuthURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) < len(AuthScheme) || !strings.EqualFold(raw[:len(AuthScheme)], AuthScheme) {
		return "", errors.New("不支持的授权协议")
	}
	return ParseLoginURL(raw[len(AuthScheme):])
}

func ProtocolCommand(clientExe string) string {
	return fmt.Sprintf(`"%s" open-auth "%%1"`, clientExe)
}

func registerProtocolAt(keyPath, clientExe string) error {
	clientExe = strings.TrimSpace(clientExe)
	if clientExe == "" {
		return errors.New("客户端路径为空")
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, keyPath, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if err := key.SetStringValue("", "URL:"+strings.TrimSuffix(AuthScheme, ":")); err != nil {
		return err
	}
	if err := key.SetStringValue("URL Protocol", ""); err != nil {
		return err
	}
	cmdKey, _, err := registry.CreateKey(key, `shell\open\command`, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer cmdKey.Close()
	return cmdKey.SetStringValue("", ProtocolCommand(clientExe))
}

func unregisterProtocolAt(keyPath string) error {
	for _, path := range []string{
		keyPath + `\shell\open\command`,
		keyPath + `\shell\open`,
		keyPath + `\shell`,
		keyPath,
	} {
		if err := registry.DeleteKey(registry.CURRENT_USER, path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func RegisterProtocol(clientExe string) error {
	return registerProtocolAt(protocolKey, clientExe)
}

func UnregisterProtocol() error {
	return unregisterProtocolAt(protocolKey)
}

func LaunchURL(kind, customExe, targetURL string) error {
	kind = NormalizeKind(kind)
	if kind == KindDefault {
		return startProcess("rundll32.exe", []string{"url.dll,FileProtocolHandler", targetURL})
	}
	exe, err := ResolveExe(kind, customExe)
	if err != nil {
		return err
	}
	return startProcess(exe, []string{targetURL})
}
