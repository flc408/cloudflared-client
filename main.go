package main

import (
	"context"
	"embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"cloudflared-client/internal/accounts"
	"cloudflared-client/internal/browser"
	"cloudflared-client/internal/cloudns"
	"cloudflared-client/internal/frpstore"
	"cloudflared-client/internal/proxy"
	"cloudflared-client/internal/runner"
	"cloudflared-client/internal/store"
	"cloudflared-client/services"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/windows/icon.ico
var trayIcon []byte

func main() {
	if len(os.Args) > 1 && os.Args[1] == "access-proxy" {
		os.Exit(runAccessProxy(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "open-auth" {
		os.Exit(runOpenAuth(os.Args[2:]))
	}

	st := mustDefaultStore()
	exePath := mustExecutable()
	if err := browser.RegisterProtocol(exePath); err != nil {
		log.Printf("注册登录浏览器协议失败: %v", err)
	}
	cloudflaredExe := mustSettings(st).CloudflaredExe
	home, _ := os.UserHomeDir()
	profiles := accounts.New(st.Dir, filepath.Join(home, ".cloudflared"))

	credentials := &services.CredentialService{
		Store:     st,
		ClientExe: exePath,
		ScriptDir: filepath.Join(st.Dir, "bin"),
	}
	tunnels := services.NewTunnelService(cloudflaredExe, st)
	tunnels.Profiles = profiles
	ingress := &services.IngressService{
		Path:     filepath.Join(home, ".cloudflared", "config.yml"),
		Exe:      cloudflaredExe,
		R:        runner.Local{},
		Profiles: profiles,
	}
	settings := &services.SettingsService{Store: st, ExePath: exePath}
	accountService := &services.AccountService{Profiles: profiles}
	cloudDNSService := &services.CloudDNSService{Store: &cloudns.Store{DataDir: st.Dir}}
	appSettings := mustSettings(st)
	frpService := &services.FrpService{Store: &frpstore.Store{DataDir: st.Dir}, Settings: st, FrpcExe: appSettings.FrpcExe}
	quickTunnel := &services.QuickTunnelService{Exe: cloudflaredExe, Store: st}

	app := application.New(application.Options{
		Name:        "cloudflared-client",
		Description: "cloudflared 隧道与服务管理客户端",
		Services: []application.Service{
			application.NewService(tunnels),
			application.NewService(ingress),
			application.NewService(credentials),
			application.NewService(settings),
			application.NewService(accountService),
			application.NewService(cloudDNSService),
			application.NewService(frpService),
			application.NewService(quickTunnel),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "cloudflared 客户端",
		Width:            1000,
		Height:           618,
		BackgroundColour: application.NewRGB(251, 250, 247),
		URL:              "/",
	})

	var (
		trayMu   sync.Mutex
		tray     *application.SystemTray
		quitting atomic.Bool
	)
	showWindow := func() {
		window.Show()
		window.Restore()
		window.Focus()
	}
	ensureTray := func() *application.SystemTray {
		trayMu.Lock()
		defer trayMu.Unlock()
		if tray != nil {
			return tray
		}
		t := app.SystemTray.New()
		menu := application.NewMenu()
		menu.Add("显示主窗口").OnClick(func(*application.Context) {
			showWindow()
		})
		menu.AddSeparator()
		menu.Add("退出").OnClick(func(*application.Context) {
			quitting.Store(true)
			app.Quit()
		})
		t.SetIcon(trayIcon)
		t.SetTooltip("cloudflared 客户端")
		t.SetMenu(menu)
		t.OnClick(showWindow)
		tray = t
		return t
	}
	services.DesktopTraySync = func(enabled bool) {
		if enabled {
			ensureTray().Show()
			return
		}
		trayMu.Lock()
		t := tray
		trayMu.Unlock()
		if t != nil {
			t.Hide()
		}
	}
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if quitting.Load() {
			return
		}
		current, err := st.LoadSettings()
		if err != nil || !current.MinimizeToTray {
			return
		}
		ensureTray()
		window.Hide()
		e.Cancel()
	})
	if appSettings.MinimizeToTray {
		ensureTray()
	}

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

func runOpenAuth(args []string) int {
	if len(args) != 1 {
		return 2
	}
	target, err := browser.ParseAuthURL(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	settings := mustSettings(mustDefaultStore())
	if err := browser.LaunchURL(settings.LoginBrowser, settings.CustomBrowserExe, target); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func runAccessProxy(args []string) int {
	hostname := ""
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--hostname" {
			hostname = args[i+1]
		}
	}
	if hostname == "" {
		fmt.Fprintln(os.Stderr, "缺少 --hostname")
		return 2
	}
	st := mustDefaultStore()
	exe := mustSettings(st).CloudflaredExe
	if err := proxy.Run(context.Background(), runner.Local{}, exe, hostname, st); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func mustDefaultStore() store.Store {
	st, err := store.Default()
	if err != nil {
		log.Fatal(err)
	}
	return st
}

func mustSettings(st store.Store) store.Settings {
	s, err := st.LoadSettings()
	if err != nil {
		log.Fatal(err)
	}
	return s
}

func mustExecutable() string {
	exe, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	return exe
}
