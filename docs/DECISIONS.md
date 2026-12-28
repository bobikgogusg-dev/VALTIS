# Architecture Decision Records (ADR)

Template for all entries:
- **Context:** Problem statement and constraints.
- **Decision:** Selected option and rationale.
- **Consequences:** Tradeoffs, risks (`⚠️ Risk`), and mitigations.

---

## ADR-001: Wails v3.1.0 (`react` template) as Desktop Shell

- **Context:** `VALTIS_NEXT` requires strongly typed Go-to-TypeScript bindings, low binary overhead compared to Electron, and native Windows WebView2 rendering without Qt/C++ build friction. In `wails3 v3.1.0`, the built-in React + TypeScript + Vite template is named `react` (not `react-ts`).
- **Decision:** Initialize with `wails3 init -n valtis-next -t react` on `github.com/wailsapp/wails/v3 v3.1.0`, flatten the generated project into `VALTIS_NEXT/`, remove all `build/ios` artifacts per Invariant #9, and configure binding generation into `frontend/wailsjs/`.
- **Consequences:** Native typed Go services (`application.NewService(...)`) with zero CGo requirement on Windows.
- **⚠️ Risk:** On Windows machines running Kaspersky or strict EDR hooks, WebView2 renderer code integrity can trigger `0x8000ffff` crashes on startup. Mitigation: configure dedicated `WebviewUserDataPath` and disable renderer code integrity flag in Windows WebView2 options when packaging production builds, matching lessons learned in `VALTIS 1.1`.

## ADR-002: Tailwind CSS over CSS Modules for Frontend Styling

- **Context:** `VALTIS_NEXT` uses a strict dark-first design system (`#050505` canvas, `#121212` glass cards, `#00FFFF` cyan primary, `#00FFAA` mint secondary, Inter + JetBrains Mono) with high visual consistency across Main, Settings, and Advanced screens.
- **Decision:** Use **Tailwind CSS** with explicit design tokens (CSS custom properties in `src/styles/tokens.css`) rather than CSS Modules.
- **Consequences:** Faster component iteration, zero dead CSS classes via JIT tree-shaking, unified spacing/color discipline, and straightforward dark/accent theming without maintaining dozens of parallel `.module.css` files.

## ADR-003: Zustand over Jotai for Frontend UI Store

- **Context:** Invariant #5 enforces Go as the single source of truth for connection state, profiles, and routing. React only mirrors backend snapshots and manages lightweight local UI state (active view, search filter, open modals).
- **Decision:** Use **Zustand** rather than Jotai.
- **Consequences:** A single flat store (`frontend/src/stores/appStore.ts`) maps 1:1 to Go event payloads (`state:status`, `state:metrics`), allows subscription outside React components (e.g. inside Wails event listeners), and avoids atom-graph boilerplate for state that is already normalized in Go.

## ADR-004: SVG-Only Country Flags (Zero Emoji Flags)

- **Context:** Windows 10/11 WebView2 (`Segoe UI Emoji`) does not render Unicode regional-indicator country flags (U+1F1E6..U+1F1FF pairs for DE, NL, US), degrading them into monochrome two-letter ISO strings (`DE`, `NL`, `US`).
- **Decision:** Forbid emoji flags across the entire UI. Render offline vector SVG flags (`frontend/src/assets/`) and support user-uploaded custom icons (`128x128` normalized data URIs / local assets).
- **Consequences:** Crisp, consistent visuals across all Windows builds and DPI scales with zero external CDN requests that could leak telemetry.

## ADR-005: `GHOST` Polymorphic Shaping & `APEX` Anti-Probing Hysteresis

- **Context:** Russian TSPU and modern ML-based DPI classifiers combine payload signature matching, packet size/IAT statistics, active probing, and mobile operator allowlists.
- **Decision:** Separate responsibilities into three composable protocols: `GHOST` (polymorphic UDP-first + Reality-like camouflage + deterministic GMM shaping within <=15% throughput budget), `ANCHOR` (Noise_NK low-power TCP/QUIC with uniform jitter and closed-port probe response), and `APEX` (deterministic adaptive meta-controller with delayed anti-probing fallback).
- **⚠️ Risk:** Custom wire formats carry higher cryptographic implementation risk than battle-tested VLESS+Reality / Hysteria2. Mitigation: reuse audited primitives only (`crypto/ecdh` X25519, `golang.org/x/crypto/chacha20poly1305`, `crypto/aes`, `golang.org/x/crypto/hkdf`, Noise_NK specification), require >=80% unit coverage + determinism tests, and maintain `compat` mode fallback to standard VLESS+Reality / Hysteria2 in `APEX`.

## ADR-006: Direct 32-Byte X25519 Key Derivation for Strict Determinism on Go 1.24+

- **Context:** In Go 1.24+ (verified on Go 1.27.4), `crypto/ecdh.X25519().GenerateKey(r)` invokes `randutil.MaybeReadByte(r)`, consuming an extra byte with 50% probability and breaking deterministic test transcripts even with a seeded PRNG.
- **Decision:** Introduce `generateX25519Key(r io.Reader)` reading exactly 32 bytes via `io.ReadFull` and calling `ecdh.X25519().NewPrivateKey(raw[:])`. Production dials still pass `crypto/rand.Reader`; determinism tests pass `rand.New(rand.NewSource(42))`.
- **Consequences:** Byte-for-byte deterministic transcripts across repeated `seed=42` runs without sacrificing production cryptographic entropy.

## ADR-007: Mode-Aware GMM Shaping, ABI-Verified WFP Kill Switch & Elevation-Free SCM Service

- **Context:** Initial ML-sim evaluation scored `79.00%` distinguishing `VALTIS-GHOST` from HTTPS because blind padding inflated already-conforming HTTPS packet sizes upward. Separately, the initial desktop prototype used a `DryRunFirewallBackend` stub instead of real Windows Filtering Platform kernel rules, and running the desktop GUI as Administrator is unacceptable UX.
- **Decision:**
  1. Refactor `ghost.GMMShaper` to conditional session-regime shaping (and strengthen `tests/ml-sim` with dual-head 1D-CNN + LSTM timing analysis and adversarial training) so GHOST/ANCHOR/APEX achieve `<= 52.00%` accuracy within the `<= 15%` overhead cap.
  2. Verify every WFP struct (`FWPM_FILTER0` = 200B on x64 / 152B on x86, `FWPM_FILTER_CONDITION0`, `FWP_VALUE0`, `FWP_V4_ADDR_MASK = 256`, `FWP_V6_ADDR_MASK = 257`) against MinGW `<fwpmu.h>` / `<fwpmtypes.h>` with compile-time/unit `unsafe.Sizeof` and `unsafe.Offsetof` assertions (`wfp_abi_windows_test.go`), permitting loopback (`IS_LOOPBACK`, `127.0.0.0/8`, `::1/128`), local RFC1918 DNS (UDP/TCP 53), VPN endpoint V4/V6, and TUN adapter LUID.
  3. Move WFP execution out of the GUI into the `ValtisNext` Windows Service (`ValtisNext.exe --service`, running under `LocalSystem` via SCM) exposing a Named Pipe (`\\.\pipe\valtis-next-wfp`, SDDL `D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GRGW;;;AU)`). The desktop GUI runs without Administrator elevation and sends JSON `enable`/`disable`/`status` commands over `ServiceFirewallBackend`. Stopping the service (`sc stop ValtisNext`) deletes all WFP filters and restores traffic cleanly.
  4. Enforce strict **fail-closed** startup: if the `ValtisNext` service is not installed/running while Kill Switch is enabled, `SingBoxEngine.Start` stays `IDLE` and surfaces an actionable Russian error in `Advanced` and `CoreService.GetState()` without requesting GUI elevation.
  5. Exclude dry-run stubs completely from `-tags production` builds (`wfp_prod.go` vs `wfp_dev.go`); dev dry-run is available only in non-production builds with the explicit `--dry-run-firewall` flag.
- **Consequences:** Elevation-free daily GUI UX (`ValtisNext.exe`), zero silent kill-switch no-ops in production, ABI-verified WFP structs for both x64 and x86, and one-time SCM service setup via `scripts/install_service.ps1`.
- **⚠️ Risk:** Live elevated execution of `TestWFPIntegration` (`FwpmEngineOpen0` + TCP block of `1.1.1.1:443`) and `scripts/install_service.ps1` requires an Administrator PowerShell on the target Windows host; non-elevated CI verifies ABI offsets, unit/rollback logic, Named Pipe IPC, and integration-test compilation.

## ADR-008: Multi-Mode Ping & Latency Engine with Mandatory Jitter (PHASE B)

- **Context:** Relying only on `sing-box` internal metrics gave no independent pre-connect latency, TLS handshake timing, or throughput visibility, while fixed-interval polling would violate Invariant #4 (no fixed heartbeat).
- **Decision:** Implement `backend/ping/` supporting Windows `IcmpSendEcho` (elevation-free), TCP handshake, TLS SNI handshake, custom `vltis-ghost`/`vltis-anchor`/`vltis-apex` protocol handshake probes, and 100 KB HTTP throughput probes, with a 5-minute ring buffer (`median / p95 / p99`, warning when `p95 > 200ms`) and deterministic seeded jitter (`>= 15%`) over `[5s..300s]`.
- **Consequences:** Providers can disable disallowed probe types (e.g., ICMP) or lock endpoints via Remote Config without recompiling.
- **⚠️ Risk:** Host EDR/firewall policies may return `Access is denied` on raw `IcmpSendEcho` for non-elevated users; the engine surfaces the exact OS error cleanly and allows TCP/TLS/protocol probes instead.

## ADR-009: Packet-Level Tuning with Hot Reload and Provider Bounds (PHASE C)

- **Context:** Operators and power users need runtime control over MTU, TCP MSS clamping, GHOST fragmentation/padding/jitter, ANCHOR keep-alive windows, uTLS fingerprints, SNI pools, and ALPN without rebuilding binaries.
- **Decision:** Introduce `backend/packet/tuning.go` enforcing Invariant #11 (`defaults < provider remote config < user override`), emitting explicit danger warnings when `MTU < 1000` or `padding > 20%`, injecting only strict-schema-valid fields into `sing-box` outbounds/TUN, and triggering `SingBoxEngine.Reload` on save.
- **Consequences:** Immediate hot reload without restarting the desktop app and full parity between user UI and provider constraints.

## ADR-010: Signed Whitelabel Provider Mode (PHASE D)

- **Context:** VPN service owners want to distribute branded clients with locked network defaults, `{uuid}` subscription templates, and custom colors/logos without maintaining separate forks.
- **Decision:** Build `backend/provider/` with Ed25519 signature verification over canonical JSON, local cache + deterministic `24h +/- 2h` jittered refresh, live CSS custom-property rebranding (`frontend/src/components/BrandingProvider.tsx`), OS window/tray title rebranding in `main.go`, and build-time embedding via `scripts/build_provider.ps1` (auto-restoring vanilla `embedded_config.json` in `finally`).
- **Consequences:** Zero-fork whitelabel distribution (`AcmeVPN.exe`) while keeping vanilla `VALTIS_NEXT` clean when no provider is configured.

## ADR-011: Whitelist-Gated Custom Protocol Registry over sing-box CustomOutbound (PHASE E)

- **Context:** Providers need proprietary protocol profiles (`acme-vpn://`, custom SNI pools, cipher/MTU/fragmentation presets) without shipping unverified third-party binaries or breaking crypto invariants.
- **Decision:** Add `backend/protocols/registry/` restricting plugin protocols to audited built-in bases (`valtis-ghost`, `valtis-anchor`, `valtis-apex`), rejecting unsafe crypto overrides (`cipher: "none"`, invalid KEX, padding `> 15%`, reserved scheme collisions), requiring a trusted Ed25519 provider ID, and registering validated plugin protocols directly onto `sing-box`'s `outbound.Registry`.
- **Consequences:** Safe extensibility without arbitrary code execution or cryptographic downgrades.

## ADR-013: Six Dedicated Tunnel Delivery Modes & Mixed Mode Trade-Offs (PHASE T1-T3)
- **Context:** Users run VALTIS_NEXT under wildly different constraints: unprivileged corporate laptops (cannot open Wintun), machines running another VPN client (`happ-xray` TUN active), Telegram/IDE per-app proxy workflows, and full-system leak-free VPN setups.
- **Decision:** Introduce `backend/tunnel/` separating six explicit modes (`TUN`, `TProxy`, `SOCKS5`, `HTTP`, `System Proxy`, `Mixed`), registering `socks`, `http`, `tproxy`, `mixed`, and `tun` inbounds directly inside embedded `sing-box`. Enforce pre-start TCP port checks (with free-port suggestion), active external TUN detection (suggesting `SOCKS5`), snapshot-and-restore WinINET management on disconnect/exit, explicit UI warnings when Kill Switch drops, and signed Provider Remote Config `allowed_tunnel_modes` / `default_tunnel_mode` enforcement.
- **Consequences:** Mixed mode requires port uniqueness validation (`SOCKS5Port != HTTPPort`) and exposes a clear Kill Switch boundary (`Full` only when TUN is enabled); unprivileged users never hit opaque Wintun crashes.

## ADR-014: Composite GenUp Protocol Architecture (PHASE C6)
- **Context:** Passive DPI signatures (such as static nonce counter prefixes) and dual-head ML classifiers (1D-CNN sizes + LSTM timings) rapidly adapt to fixed wire formats.
- **Decision:** Implement `backend/protocols/genup/` (`valtis-genup` / `genup://`) by composing audited building blocks (Chameleon HKDF polymorphic headers + tag-keyed nonce masking, UDPN adaptive `UDP -> TCP -> TLS` carrier, deterministic UPGen Markov-regime shaper with lognormal AR(1) IAT, and adaptive fallback ladder `GenUp -> GHOST -> ANCHOR -> APEX -> Cascade`) registered as a sing-box `CustomOutbound`.
- **Consequences:** Zero static bytes across 250 wire frames, deterministic verification at `seed=42`, dual-head ML accuracy at coin-flip baseline (`51.30% <= 52%`), and clean interoperability via URI and sing-box JSON.
