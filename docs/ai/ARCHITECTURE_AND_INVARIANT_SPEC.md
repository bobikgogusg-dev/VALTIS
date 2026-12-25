# VALTIS Architecture & Invariant Specification (AI Agent Reference)

> Target audience: AI coding agents, security auditors, and automated maintainers.
> Version: `1.1.9` | Platform scope: Windows Desktop (`amd64`, `arm64`, `386`). **iOS is excluded.**

## 1. Authoritative Architecture & Process Topology

```
+-----------------------------------------------------------------------+
| ValtisNext.exe (Unprivileged User Process, Wails v3 + WebView2)       |
|  - React 18 / TypeScript UI (pure view + command dispatcher)          |
|  - Go CoreService (single source of truth, mutex-serialized connect)  |
|  - Embedded sing-box 1.14.9 (with_gvisor, with_utls, with_quic, wg)   |
|  - Encrypted DPAPI store (%LOCALAPPDATA%\VALTIS_NEXT\valtis_next_data.json) |
|  - Background Subscription Refresher (jittered, VPN-aware, non-drop)  |
+-------------------+-----------------------------------+---------------+
                    | Authenticated loopback SOCKS5     | Named Pipe IPC
                    | (per-launch random user:pass)     | \\.\pipe\valtis-next-wfp
                    v                                   v (SDDL IU+ML + PID/PE/OwnerSID)
+-----------------------------------+   +----------------------------------------+
| core\xray.exe (Bundled Sidecar)   |   | ValtisNext Windows Service (LocalSystem)|
|  - XHTTP / SplitHTTP / ML-KEM-768 |   |  - Hosts Wintun TUN (valtis-tun0)      |
|  - PE Machine verified pre-launch |   |  - Manages Windows WFP Kill Switch     |
|  - Broadcast exit watchdog        |   |  - Rejects log path/0.0.0.0 injection  |
+-----------------------------------+   +----------------------------------------+
```

### Non-Negotiable Engineering Invariants (Summary)
1. **Determinism under seed:** PRNG-driven shaper, jitter schedules, and ML/DPI tests reproduce identically for a given `Seed` (`CryptoRandSeed()` used on live user sessions to prevent fleet-wide fingerprints).
2. **Zero behavioral outliers:** All padding stays `<= 15%` (default `12%`); MTU clamped `576..1500` (auto-clamped `<= 1360` on LTE/5G).
3. **State machine completeness:** `IDLE -> CONNECTING -> CONNECTED -> RECONNECTING -> IDLE`; all start/switch/stop transitions serialized under `CoreService.connectMu`.
4. **No fixed heartbeat intervals:** Every periodic mechanism (Wave Autopilot 90-240s, background subscription refresh `intervalHours +/- 2h`, Xray `xmux` `hKeepAlivePeriod: -1`) avoids constant-period traffic beacons.
5. **Single source of truth (Go backend):** React never mutates authoritative state directly; all settings, subscriptions, traffic counters, and security policies persist atomically via `.tmp + Sync() + Close() + os.Rename()` encrypted with Windows DPAPI (`VALTIS_DPAPI_V1:`).
6. **Fail-closed transitions:** Failed WFP hook, failed WinINET `ApplyPostStart`, failed Multi-Hop entry resolution, or unreadable DPAPI storage (`.unreadable-<ts>.bak` guard) fail closed without leaving dangling proxies or overwriting user data.
7. **Policy hierarchy:** `defaults < provider remote config (Ed25519) < user overrides` (unless locked by provider or subscription owner).
8. **Mandatory HWID & Per-Subscription IP Lock:** `ClientSettings.SendHWID` is unconditionally coerced to `true` in `DefaultClientSettings()`, `UpdateSettings()`, `loadFromDisk()`, and `buildFetchOptions()`. Per-subscription `Subscription.HideServerIP` (set via `hide-server-ip: 1`) cannot be bypassed by the user UI toggle and masks raw IPs in `ServerList`, `Main`, `SubscriptionLocationsTab`, and `buildKeyAndLocationSummary()`.

---

## 2. Critical Subsystems & Exact Contracts

### 2.1 Dual-Core Lifecycle (`backend/core/lifecycle.go`, `backend/core/xray_runner.go`)
- `RequiresXrayCore(p)` returns `true` for VLESS `xhttp`/`splithttp`, non-`none` VLESS encryption (`mlkem768`), and `valtis-aegis` XHTTP/CDN gears when bundled `core\xray.exe` exists.
- `FindXrayBinary()` restricts production builds (`!dev`, `allowDevXrayLookup=false`) strictly to `<exeDir>\core\xray.exe` and `<exeDir>\xray.exe`, verifying PE machine header via `VerifyPEArchMatch()` before execution.
- `StartXraySidecar()` allocates an ephemeral `127.0.0.1` port, generates random 12-char user + 32-char hex password, feeds JSON via `stdin:` (`CREATE_NO_WINDOW`), and monitors unexpected crashes via broadcast `done chan struct{}` -> `handleXrayUnexpectedExit()` -> tears down sing-box + restores WinINET proxy.
- `SingBoxEngine.BeginReload()` / `EndReload()` keeps WFP Kill Switch filters armed across server switches and hot-reloads so zero plaintext packets leak during transition.

### 2.2 Background Subscription Auto-Refresh While VPN Connected (`backend/core/sub_background.go`, `backend/core/fetch.go`)
- Started in `main.go` (`coreSvc.StartBackgroundSubRefresh()`) and stopped cleanly on shutdown.
- Uses `automation.Manager.NextSubRefreshDelay(lastFailed)` (jittered `SubIntervalHours +/- 2h`, 15m backoff on failure).
- **VPN-aware transport:** When `engine.Status().State == StateConnected` and tunnel mode is non-TUN (`Mixed`/`Proxy`), `activeLocalSubscriptionProxyURL()` supplies `http://127.0.0.1:<httpPort>` (or `socks5://...`) to `FetchSubscription()`. If the proxy route encounters a network error (e.g. geo-fenced RU panel), `FetchSubscription()` falls back cleanly to direct dial. In TUN mode, OS routing handles the request transparently.
- **Zero disruption:** `replaceSubscriptionProfiles()` preserves `Pinned`, `Collapsed`, `RoutingProfile`, `CustomIcon`, `CardStyle`, `ChainEntryID`, custom name/tags/order, archives removed nodes to 7-day `deleted_cache.json`, and NEVER stops or reconnects the running VPN tunnel. Empty or failing responses preserve the existing cache untouched.

### 2.3 Persistent Traffic Counters (`backend/core/traffic_counters.go`)
- Tracks monotonic session byte deltas from `SingBoxEngine.Metrics()` into `TrafficCountersStore`:
  - Main lifetime totals: `TotalDownloadBytes`, `TotalUploadBytes`, `TotalResetAt`.
  - `Custom []CustomTrafficCounter`: bounded to `MaxCustomTrafficCounters = 3`, each supporting `Create`, `Rename`, `TogglePause`, `Reset`, `Delete`.
  - Flushed to DPAPI disk every >=25s during active transfer and immediately on `Stop()` or CRUD actions.
  - Maintains 24-sample ring buffers (`DownHistoryBps`, `UpHistoryBps`) for the UI sparkline.

### 2.4 Real Per-Protocol Quick Ping (`backend/core/urltest.go`, `backend/core/probe_service.go`)
- Classifies profiles into:
  1. Native `valtis-aegis` -> `RunProtocolHandshake()` (median of 3).
  2. Dual-core Xray (`xhttp`/`splithttp`/`mlkem768`) -> deduplicated by `canonicalRouteKey()` and probed via `ProbeXrayProfileWithEndpoint()` across the 4-endpoint fallback chain (`provider -> cloudflare -> gstatic -> trace -> ipify`), rejecting HTTP >=400.
  3. Standard sing-box outbounds -> single headless `box.Box` (with `Experimental = nil` to avoid `cache.db` lock), `interleaveByHost()`, `hostPacer` (`180ms` shared / `1250ms` heavy >=5 routes), route deduplication via `canonicalRouteKey()`, async DNS pre-flight (t=0ms start), 3s timeout, 2x retries, and direct TCP fallback diagnosis for degraded vs dead nodes.

### 2.5 Windows AV Hygiene & Native MSI (`winres/`, `scripts/build_all.ps1`, `build/windows/msi/Product.wxs`)
- Compiled with `CGO_ENABLED=0`, `-buildvcs=true`, `-H windowsgui`, NO `-s -w`, NO `-trimpath`, NO UPX/packers/obfuscators.
- Full `RT_VERSION` (`CompanyName`, `FileDescription`, `FileVersion`, `ProductVersion`, `LegalCopyright`, `OriginalFilename`), multi-res `icon.ico`, and `asInvoker` `PerMonitorV2` manifest embedded via `go-winres`.
- Packaged via WiX Toolset v5 `.msi` executed by Microsoft `msiexec.exe` (zero `%TEMP%` self-extractors, zero PowerShell/CMD install scripts; native `<ServiceInstall>` / `<ServiceControl>` for `ValtisNext`).
- Automated Authenticode signing pipeline configured for SignPath Foundation in `.github/workflows/release.yml`.
