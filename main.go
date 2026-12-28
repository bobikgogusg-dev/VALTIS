package main

import (
	"embed"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"valtis-next/backend/core"
	winplatform "valtis-next/backend/platform/windows"
	"valtis-next/backend/state"
)

// Build metadata injected via reproducible -ldflags at release time.
var (
	version   = "1.5.0"
	commit    = "dev"
	buildDate = ""
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var trayIconPNG []byte

func init() {
	runtime.LockOSThread()
}

func isWritableDir(dir string) bool {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false
	}
	probe := filepath.Join(dir, ".write_probe")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		return false
	}
	_ = os.Remove(probe)
	return true
}

func resolveAppDataDir() string {
	if base := os.Getenv("LOCALAPPDATA"); base != "" {
		dir := filepath.Join(base, "VALTIS_NEXT")
		if isWritableDir(dir) {
			return dir
		}
	}
	if base, err := os.UserConfigDir(); err == nil && base != "" {
		dir := filepath.Join(base, "VALTIS_NEXT")
		if isWritableDir(dir) {
			return dir
		}
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Join(filepath.Dir(exe), "valtis_next_data")
		if isWritableDir(dir) {
			return dir
		}
	}
	return "."
}

func stripTrayFlagEmojis(name string) string {
	var b strings.Builder
	for _, r := range name {
		// Strip regional indicator symbols (flag emojis) and variation selectors
		if (r >= 0x1F1E6 && r <= 0x1F1FF) || r == 0xFE0F {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func main() {
	runAsService := flag.Bool("service", false, "Run as LocalSystem Windows Service (ValtisNext) hosting Wintun TUN + WFP IPC")
	installService := flag.Bool("install-service", false, "Register and start LocalSystem Windows Service (ValtisNext) and exit")
	uninstallService := flag.Bool("uninstall-service", false, "Stop and uninstall LocalSystem Windows Service (ValtisNext) and exit")
	dryRunFW := flag.Bool("dry-run-firewall", false, "Dev-only flag to simulate firewall rules (ignored in production builds)")
	autoConnect := flag.Bool("auto-connect", false, "Automatically connect active/best profile on startup")
	startMinimized := flag.Bool("minimized", false, "Start hidden in system tray")
	quitRunning := flag.Bool("quit", false, "Gracefully stop any running desktop VALTIS GUI instance and exit")
	showVersion := flag.Bool("version", false, "Print version information and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("VALTIS %s (commit %s, built %s)\n", version, commit, buildDate)
		return
	}

	if *installService {
		if err := winplatform.InstallAndStartWindowsService(winplatform.DefaultServiceConfig()); err != nil {
			log.Fatalf("VALTIS_NEXT service install failed: %v", err)
		}
		return
	}

	if *uninstallService {
		if err := winplatform.StopAndUninstallWindowsService(winplatform.WindowsServiceName); err != nil {
			log.Fatalf("VALTIS_NEXT service uninstall failed: %v", err)
		}
		return
	}

	if *runAsService || winplatform.IsRunningAsWindowsService() {
		debug.SetMemoryLimit(192 << 20) // Soft 192 MiB RAM ceiling for LocalSystem TUN service
		if err := winplatform.RunWindowsService(); err != nil {
			log.Fatalf("VALTIS_NEXT SCM service error: %v", err)
		}
		return
	}
	debug.SetMemoryLimit(256 << 20) // Soft 256 MiB RAM ceiling for desktop Go + embedded sing-box core

	appDir := resolveAppDataDir()
	if f, err := os.OpenFile(filepath.Join(appDir, "startup.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		log.SetOutput(io.MultiWriter(os.Stderr, f))
		defer f.Close()
	}

	wv2DataDir := filepath.Join(appDir, "WebView2")
	_ = os.MkdirAll(wv2DataDir, 0o700)

	stateSvc := state.NewStateService()
	engine := core.NewSingBoxEngine(stateSvc)
	engine.SetRemoteTUNRunner(winplatform.NewServiceTUNRunner(winplatform.DefaultPipePath))
	coreSvc := core.NewCoreService(engine)
	if serr := coreSvc.AttachStorage(filepath.Join(appDir, "valtis_next_data.json")); serr != nil {
		log.Printf("VALTIS_NEXT storage load warning: %v", serr)
	}
	core.AttachTUNServiceHooks(coreSvc, winplatform.IsElevated, winplatform.TriggerElevatedServiceInstall)
	coreSvc.EnableUnprivilegedDesktopDefaults()
	core.AttachProcessLister(coreSvc, func() []core.RunningProcess {
		list := winplatform.ListRunningProcesses()
		out := make([]core.RunningProcess, 0, len(list))
		for _, p := range list {
			out = append(out, core.RunningProcess{Name: p.Name, PID: p.PID})
		}
		return out
	})
	platformMgr := winplatform.NewPlatformManager(coreSvc, winplatform.NewFirewallBackend(*dryRunFW))
	_ = platformMgr.Start()
	defer platformMgr.Stop()
	// Hardened: do NOT start automatic 60s background HealthMonitor scanning every VPS IP over physical Wi-Fi NIC!
	// Probing runs strictly on explicit user action to protect server IPs from TSPU correlation.
	// Start jittered background subscription auto-refresh (safe while VPN connected, zero fixed heartbeats).
	coreSvc.StartBackgroundSubRefresh()
	defer coreSvc.StopBackgroundSubRefresh()
	defer coreSvc.CleanupTunnelOnExit()

	brandTitle := coreSvc.GetProviderState().Brand.Name
	if brandTitle == "" || brandTitle == "VALTIS_NEXT" {
		brandTitle = "VALTIS"
	}
	if st := coreSvc.GetSettings(); st.ClientIdentityMode != "" && st.ClientIdentityMode != "valtis" {
		if aliased := core.ResolveClientDisplayTitle(st.ClientIdentityMode, st.CustomClientName); aliased != "" {
			brandTitle = aliased
		}
	}

	var allowQuit atomic.Bool
	var mainWin *application.WebviewWindow
	var app *application.App
	var brandMu sync.RWMutex
	getBrandTitle := func() string {
		brandMu.RLock()
		defer brandMu.RUnlock()
		return brandTitle
	}
	setBrandTitle := func(next string) {
		if strings.TrimSpace(next) == "" {
			return
		}
		brandMu.Lock()
		brandTitle = strings.TrimSpace(next)
		brandMu.Unlock()
	}

	engine.SetCrashHandler(func(reason string) {
		coreSvc.CleanupTunnelAfterCrash()
		coreSvc.NotifyUser("error", "Соединение прервано", reason)
		if app != nil {
			app.Event.Emit("valtis:state-refresh", nil)
		}
	})

	handleDeepLinks := func(args []string) {
		imported := false
		for _, arg := range args {
			trimmed := strings.TrimSpace(arg)
			if trimmed == "" || strings.HasPrefix(trimmed, "-") {
				continue
			}
			lower := strings.ToLower(trimmed)
			if strings.HasPrefix(lower, "valtis://") {
				payload := trimmed[len("valtis://"):]
				payload = strings.TrimPrefix(payload, "add/")
				payload = strings.TrimPrefix(payload, "import/")
				payload = strings.TrimPrefix(payload, "sub/")
				if payload != "" {
					if _, err := coreSvc.ImportProfiles(payload); err == nil {
						imported = true
					}
				}
			} else if strings.HasPrefix(lower, "valtis-aegis://") || strings.HasPrefix(lower, "aegis://") ||
				strings.HasPrefix(lower, "anytls://") || strings.HasPrefix(lower, "vless://") ||
				strings.HasPrefix(lower, "vmess://") || strings.HasPrefix(lower, "trojan://") ||
				strings.HasPrefix(lower, "ss://") || strings.HasPrefix(lower, "hy2://") ||
				strings.HasPrefix(lower, "hysteria2://") || strings.HasPrefix(lower, "wg://") ||
				strings.HasPrefix(lower, "wireguard://") || strings.HasPrefix(lower, "vpn://") {
				if _, err := coreSvc.ImportProfiles(trimmed); err == nil {
					imported = true
				}
			}
		}
		if imported && app != nil {
			app.Event.Emit("valtis:state-refresh", nil)
		}
	}

	// ON/OFF shutdown safety: trap OS signals so WinINET proxy, Wintun TUN, and WFP filters are ALWAYS restored on exit.
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		allowQuit.Store(true)
		_ = coreSvc.Stop()
		coreSvc.CleanupTunnelOnExit()
		platformMgr.Stop()
		os.Exit(0)
	}()

	app = application.New(application.Options{
		Name:        brandTitle,
		Description: "VALTIS VPN Client (Wails v3 + Go + sing-box)",
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "org.valtis.vpn.desktop.v1",
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				for _, arg := range data.Args {
					if strings.EqualFold(strings.TrimSpace(arg), "--quit") {
						allowQuit.Store(true)
						go func() {
							_ = coreSvc.Stop()
							coreSvc.CleanupTunnelOnExit()
							platformMgr.Stop()
							if app != nil {
								app.Quit()
							}
						}()
						return
					}
				}
				if mainWin != nil {
					mainWin.Show()
					mainWin.Focus()
				}
				if len(data.Args) > 0 {
					go handleDeepLinks(data.Args)
				}
			},
		},
		OnShutdown: func() {
			_ = coreSvc.Stop()
			coreSvc.CleanupTunnelOnExit()
			platformMgr.Stop()
		},
		Services: []application.Service{
			application.NewService(stateSvc),
			application.NewService(coreSvc),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Windows: application.WindowsOptions{
			WebviewUserDataPath: wv2DataDir,
			DisabledFeatures:    []string{"RendererCodeIntegrity"},
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})

	if len(trayIconPNG) > 0 {
		app.SetIcon(trayIconPNG)
	}

	core.AttachEventEmitter(coreSvc, func(name string, data any) {
		app.Event.Emit(name, data)
	})
	core.AttachNativeNotifier(coreSvc, func(_ string, title, body string) error {
		return winplatform.ShowNativeNotification(title, body)
	})
	core.AttachAppQuitHook(coreSvc, func() {
		allowQuit.Store(true)
		_ = coreSvc.Stop()
		coreSvc.CleanupTunnelOnExit()
		platformMgr.Stop()
		app.Quit()
	})

	// Import deep-link URI asynchronously when launched via registered protocol handler.
	if args := flag.Args(); len(args) > 0 {
		go handleDeepLinks(append([]string(nil), args...))
	}

	autoCfg := coreSvc.GetAutomationConfig()

	initSt := coreSvc.GetSettings()
	targetW, targetH := 1120, 740
	if initSt.WindowWidth >= 640 && initSt.WindowWidth <= 3840 {
		targetW = initSt.WindowWidth
	}
	if initSt.WindowHeight >= 460 && initSt.WindowHeight <= 2160 {
		targetH = initSt.WindowHeight
	}
	winW, winH, minW, minH := winplatform.ComputeClampedWindowSize(targetW, targetH, 640, 460)
	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            brandTitle + " " + version,
		Width:            winW,
		Height:           winH,
		MinWidth:         minW,
		MinHeight:        minH,
		Hidden:           *startMinimized || autoCfg.StartMinimized,
		BackgroundColour: application.NewRGB(9, 11, 14),
		URL:              "/",
	})
	mainWin = win
	core.AttachWindowControlHooks(coreSvc, func(w, h int) {
		cw, ch, _, _ := winplatform.ComputeClampedWindowSize(w, h, 640, 460)
		win.SetSize(cw, ch)
	}, func(title string) {
		setBrandTitle(title)
		win.SetTitle(title + " " + version)
	})

	// Allow user to freely resize window width/height and persist exact preference cleanly across launches.
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if w, h := win.Size(); w >= 640 && h >= 460 {
			coreSvc.PersistWindowSizeOnly(w, h)
		}
		if allowQuit.Load() || !coreSvc.IsCloseToTrayEnabled() {
			return
		}
		e.Cancel()
		win.Hide()
	})

	// System tray with custom VALTIS V-globe icon, live tooltip, double-click restore,
	// status header, Connect/Disconnect toggle, Quick Switch (top-5 fastest), Settings, Quit.
	tray := app.SystemTray.New()
	tray.SetLabel(brandTitle)
	if len(trayIconPNG) > 0 {
		tray.SetIcon(trayIconPNG)
	}
	tray.OnDoubleClick(func() {
		win.Show()
		win.Focus()
	})

	var trayMu sync.Mutex
	rebuildTray := func() {
		trayMu.Lock()
		defer trayMu.Unlock()

		st, _ := coreSvc.GetState()
		isConnected := st.State == state.StateConnected
		isConnecting := st.State == state.StateConnecting || st.State == state.StateReconnecting
		activeID := coreSvc.GetActiveProfileID()
		activeName := ""
		for _, p := range coreSvc.GetProfiles() {
			if p.ID == activeID {
				activeName = stripTrayFlagEmojis(p.Name)
				break
			}
		}

		curBrand := getBrandTitle()
		tray.SetLabel(curBrand)
		statusLine := "Отключено"
		tooltip := curBrand + " · Отключено"
		if isConnected {
			if activeName != "" {
				statusLine = "Подключено · " + activeName
				tooltip = curBrand + " · Подключено · " + activeName
			} else {
				statusLine = "Подключено"
				tooltip = curBrand + " · Подключено"
			}
		} else if isConnecting {
			statusLine = "Подключение..."
			tooltip = curBrand + " · Подключение..."
		}
		tray.SetTooltip(tooltip)

		menu := app.NewMenu()
		menu.Add(statusLine).SetEnabled(false)
		menu.AddSeparator()

		if isConnected || isConnecting {
			menu.Add("Отключить").OnClick(func(_ *application.Context) {
				go func() {
					_ = coreSvc.Stop()
					app.Event.Emit("valtis:state-refresh", nil)
				}()
			})
		} else {
			menu.Add("Подключить").OnClick(func(_ *application.Context) {
				go func() {
					if id := coreSvc.GetActiveProfileID(); id != "" {
						_, _ = coreSvc.StartProfile(id)
						app.Event.Emit("valtis:state-refresh", nil)
					}
				}()
			})
		}

		menu.Add("Показать окно").OnClick(func(_ *application.Context) {
			win.Show()
			win.Focus()
		})

		quickSub := menu.AddSubmenu("Быстрое переключение")
		top5 := coreSvc.GetTopFastestProfiles(5)
		if len(top5) == 0 {
			quickSub.Add("Нет добавленных серверов").SetEnabled(false)
		} else {
			for _, prof := range top5 {
				p := prof
				label := stripTrayFlagEmojis(p.Name)
				if label == "" {
					label = p.Address
				}
				if p.LatencyMs > 0 {
					label = fmt.Sprintf("%s · %dms", label, p.LatencyMs)
				}
				quickSub.Add(label).OnClick(func(_ *application.Context) {
					go func() {
						_, _ = coreSvc.StartProfile(p.ID)
						app.Event.Emit("valtis:state-refresh", nil)
					}()
				})
			}
		}

		menu.Add("Настройки").OnClick(func(_ *application.Context) {
			win.Show()
			win.Focus()
			app.Event.Emit("valtis:navigate", map[string]string{
				"page": "advanced",
				"tab":  "security",
			})
		})

		menu.AddSeparator()
		menu.Add("Выход").OnClick(func(_ *application.Context) {
			allowQuit.Store(true)
			_ = coreSvc.Stop()
			coreSvc.CleanupTunnelOnExit()
			platformMgr.Stop()
			app.Quit()
		})

		tray.SetMenu(menu)
	}

	core.AttachTrayRefreshHook(coreSvc, rebuildTray)
	rebuildTray()

	// If launched with --quit and no prior instance existed, exit cleanly without opening a window.
	if *quitRunning {
		allowQuit.Store(true)
		go func() {
			app.Quit()
		}()
	} else if *autoConnect || autoCfg.AutoConnect == "on" {
		// Launch auto-connect AFTER window, tray, and hooks are initialized (zero startup race; strict no-auto-LTE).
		go func() {
			if id := coreSvc.GetAutoConnectProfileID(); id != "" {
				_, _ = coreSvc.StartProfile(id)
				app.Event.Emit("valtis:state-refresh", nil)
			}
		}()
	}

	if err := app.Run(); err != nil {
		log.Fatalf("VALTIS_NEXT startup error: %v", err)
	}
}
