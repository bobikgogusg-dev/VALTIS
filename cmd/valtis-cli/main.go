package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"

	"valtis-next/backend/core"
	"valtis-next/backend/probe"
	"valtis-next/backend/state"
	"valtis-next/backend/tunnel"
)

var (
	version   = "1.5.0"
	commit    = "dev"
	buildDate = ""
)

func usage() {
	fmt.Printf(`VALTIS Headless CLI %s (%s/%s)
Usage:
  valtis-cli version
  valtis-cli parse <uri-or-subscription-url>
  valtis-cli ping <uri-or-subscription-url> [--mode clash_unified|smart_universal|happ_proxy|cloudflare_204|cloudflare_trace|gstatic_204|dual_real|custom_cloudflare|availability_only|protocol_handshake|tcp_only] [--order fast_priority|top_down|bottom_up|fastest_first|interleaved]
  valtis-cli connect <uri-or-subscription-url> [--index 0] [--socks 20808] [--http 20809] [--mode mixed|socks5|http|tun]
`, version, runtime.GOOS, runtime.GOARCH)
}

// reorderFlagsFirst allows flags both before AND after the positional URI argument
// (e.g. `valtis-cli ping <URL> --mode cloudflare_trace` AND `valtis-cli ping --mode cloudflare_trace <URL>`).
func reorderFlagsFirst(args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				flags = append(flags, args[i+1])
				i++
			}
		} else {
			pos = append(pos, a)
		}
	}
	return append(flags, pos...)
}

func main() {
	debug.SetMemoryLimit(192 << 20)
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}
	subcmd := strings.ToLower(strings.TrimSpace(os.Args[1]))
	switch subcmd {
	case "version", "-v", "--version":
		fmt.Printf("VALTIS CLI %s (commit %s, built %s, %s/%s)\n", version, commit, buildDate, runtime.GOOS, runtime.GOARCH)
		return
	case "help", "-h", "--help":
		usage()
		return
	case "parse":
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "error: usage: valtis-cli parse <uri-or-subscription-url>")
			os.Exit(2)
		}
		runParse(os.Args[2])
	case "ping":
		fs := flag.NewFlagSet("ping", flag.ExitOnError)
		mode := fs.String("mode", string(probe.QuickModeClashUnified), "Quick ping mode (default: clash_unified)")
		order := fs.String("order", string(probe.PingOrderFastPriority), "Execution order")
		customURL := fs.String("custom-url", "", "Custom Cloudflare Worker HTTPS URL")
		_ = fs.Parse(reorderFlagsFirst(os.Args[2:]))
		if fs.NArg() != 1 {
			fmt.Fprintln(os.Stderr, "error: provide exactly one URI or subscription URL")
			os.Exit(2)
		}
		runPing(fs.Arg(0), *mode, *order, *customURL)
	case "connect":
		fs := flag.NewFlagSet("connect", flag.ExitOnError)
		idx := fs.Int("index", 0, "Profile index (0-based) to connect")
		socksPort := fs.Int("socks", 20808, "Local SOCKS5 listen port")
		httpPort := fs.Int("http", 20809, "Local HTTP listen port")
		tunMode := fs.String("mode", "mixed", "Tunnel mode: mixed | socks5 | http | tun")
		_ = fs.Parse(reorderFlagsFirst(os.Args[2:]))
		if fs.NArg() != 1 {
			fmt.Fprintln(os.Stderr, "error: provide exactly one URI or subscription URL")
			os.Exit(2)
		}
		runConnect(fs.Arg(0), *idx, *socksPort, *httpPort, *tunMode)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", subcmd)
		usage()
		os.Exit(2)
	}
}

func newHeadlessService() (*core.CoreService, func()) {
	st := state.NewStateService()
	eng := core.NewSingBoxEngine(st)
	svc := core.NewCoreService(eng)
	tmpDir, err := os.MkdirTemp("", "valtis-cli-*")
	if err == nil {
		_ = svc.AttachStorage(filepath.Join(tmpDir, "cli_state.json"))
		return svc, func() { _ = os.RemoveAll(tmpDir) }
	}
	return svc, func() {}
}

func runParse(raw string) {
	svc, cleanup := newHeadlessService()
	defer cleanup()
	profs, err := svc.ImportProfiles(raw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "import error: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Imported %d profile(s):\n", len(profs))
	for i, p := range profs {
		host := p.Address
		if host == "" {
			host = "(hidden by owner)"
		}
		fmt.Printf("  [%d] %-28s  proto=%-12s  target=%s\n", i, p.Name, p.Protocol, host)
	}
}

func runPing(raw, modeRaw, orderRaw, customURL string) {
	svc, cleanup := newHeadlessService()
	defer cleanup()
	profs, err := svc.ImportProfiles(raw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "import error: %v\n", err)
		os.Exit(1)
	}
	mode := probe.NormalizeQuickPingMode(modeRaw)
	order := probe.NormalizePingOrder(orderRaw)
	fmt.Printf("Probing %d location(s) [mode=%s, order=%s]...\n", len(profs), mode, order)
	ps := svc.GetProbeSettings()
	ps.QuickPingMode = mode
	ps.PingOrder = order
	if customURL != "" {
		ps.CustomPingURL = customURL
	}
	svc.UpdateProbeSettings(ps)
	// Use svc.PingAll() so hidden-IP subscriptions probe internally with unredacted endpoints and still redact outputs (20m1)!
	pinged := svc.PingAll()
	resMap := svc.GetAllProbeResults()
	for _, p := range pinged {
		qr, hasRes := resMap[p.ID]
		if p.LatencyMs > 0 {
			extra := ""
			if hasRes {
				extra = qr.EndpointLabel
				if qr.CloudflareColo != "" {
					extra = "CF:" + qr.CloudflareColo
				}
			}
			if hasRes && qr.AvailabilityOnly {
				fmt.Printf("  [OK]   %-30s  Available (%s)\n", p.Name, extra)
			} else {
				fmt.Printf("  [OK]   %-30s  %4dms  (%s)\n", p.Name, p.LatencyMs, extra)
			}
		} else {
			stLabel := "timeout"
			if hasRes && qr.QuickStatus != "" {
				stLabel = string(qr.QuickStatus)
			}
			fmt.Printf("  [FAIL] %-30s  %s\n", p.Name, stLabel)
		}
	}
}

func runConnect(raw string, idx, socksPort, httpPort int, modeStr string) {
	svc, cleanup := newHeadlessService()
	defer cleanup()
	profs, err := svc.ImportProfiles(raw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "import error: %v\n", err)
		os.Exit(1)
	}
	if idx < 0 || idx >= len(profs) {
		fmt.Fprintf(os.Stderr, "error: profile index %d out of range (0..%d)\n", idx, len(profs)-1)
		os.Exit(2)
	}
	tcfg := svc.GetTunnelStatus().Config
	switch strings.ToLower(strings.TrimSpace(modeStr)) {
	case "tun":
		tcfg.Mode = tunnel.ModeTUN
	case "socks5":
		tcfg.Mode = tunnel.ModeSOCKS5
	case "http":
		tcfg.Mode = tunnel.ModeHTTP
	default:
		tcfg.Mode = tunnel.ModeMixed
	}
	tcfg.SOCKS5Port = socksPort
	tcfg.HTTPPort = httpPort
	if _, err := svc.UpdateTunnelConfig(tcfg); err != nil {
		fmt.Fprintf(os.Stderr, "tunnel config warning: %v\n", err)
	}
	target := profs[idx]
	fmt.Printf("Connecting [%d] %s (%s) via %s (SOCKS5 127.0.0.1:%d, HTTP 127.0.0.1:%d)...\n",
		idx, target.Name, target.Protocol, tcfg.Mode, socksPort, httpPort)
	if _, err := svc.StartProfile(target.ID); err != nil {
		fmt.Fprintf(os.Stderr, "connect failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Connected! Press Ctrl+C to disconnect cleanly.")

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh
	fmt.Println("\nStopping VALTIS tunnel...")
	_ = svc.Stop()
	svc.CleanupTunnelOnExit()
	fmt.Println("Disconnected cleanly.")
}
