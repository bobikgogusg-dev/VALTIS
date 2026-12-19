# VALTIS_NEXT Project State

Updated: 2026-12-13 (after PHASE C1 through PHASE C8 completion)

| Component | Path | Status | Verification / Coverage |
|---|---|---|---|
| Desktop Shell, Branding & Tray Logo | `main.go`, `frontend/src/assets/branding/`, `frontend/src/components/BrandingProvider.tsx` | Implemented | Real VALTIS V-globe PNG/SVG/ICO (`build/appicon.png`), unprivileged launch PASS |
| Localization RU/EN (PHASE G) | `frontend/src/i18n/{ru.json,en.json,index.tsx}`, `backend/i18n/` | Implemented | `95.7%` coverage, live RU/EN switcher in Advanced |
| Smart Routing Engine (PHASE N1) | `backend/routing/`, `frontend/src/components/RoutingTab.tsx`, `docs/ROUTING.md` | Implemented | `86.6%` coverage, 1000-entry LRU, 5 presets (`Global/Direct/RU Direct/Smart/Custom`) |
| Split Tunneling (PHASE N2) | `backend/platform/windows/split_tunnel.go`, `frontend/src/components/SplitTunnelTab.tsx` | Implemented | `83.3%` coverage, `FWPM_CONDITION_ALE_APP_ID`, `off/on/bypass` |
| Auto-Select & Auto-Switch (PHASE N3) | `backend/autoswitch/`, `frontend/src/components/AutomationTab.tsx` | Implemented | `91.0%` coverage, 4 modes (`off/push/switch/switch_push`), 1..20s trigger |
| DNS Configuration (PHASE N4) | `backend/dnsconfig/`, `frontend/src/components/DNSTab.tsx`, `docs/DNS.md` | Implemented | `94.7%` coverage, Default/DoH/FakeDNS/Custom + AdBlock DNS sinkhole |
| Automation & Quick Settings (PHASE N5) | `backend/automation/`, `frontend/src/pages/Main.tsx`, `docs/AUTOMATION.md` | Implemented | `86.7%` coverage, OS startup (HKCU + Startup folder fallback), jittered sub refresh |
| Diagnostics & Stats (PHASE N6) | `backend/diagnostics/`, `frontend/src/components/DiagnosticsTab.tsx`, `docs/DIAGNOSTICS.md` | Implemented | `85.1%` coverage, scrubbed ZIP export, 24h traffic stats |
| Speed Test through Tunnel (PHASE N7) | `backend/speedtest/`, `frontend/src/components/SpeedTestModal.tsx`, `docs/SPEEDTEST.md` | Implemented | `89.0%` coverage, 10 MB down / 5 MB up / 10 ping probes, 5-run history |
| Auto-Protocol Network Selector (PHASE N8) | `backend/netselect/` | Implemented | `94.3%` coverage, Wi-Fi->GHOST, LTE/5G->ANCHOR, APEX fallback |
| 5-Layer Probe Engine & WAN Fix | `backend/probe/`, `frontend/src/components/{PingTest,ProbeDetailsModal}.tsx`, `docs/PROBE.md` | Implemented | `85.7%` coverage, parallel Quick ping (`<2s`), streaming Full probe, physical-NIC direct dial |
| Competitor Audit (PHASE C1) | `docs/COMPETITOR_AUDIT.md` | Implemented | 18 audited bugs/CVEs (HAPP, Hiddify, v2rayN, INCY) + VALTIS countermeasures |
| Multi-Platform Adaptation (PHASE C2) | `backend/adapt/`, `backend/core/adapt_service.go` | Implemented | `97.7%` coverage, cross-device differential diagnosis, RU whitelist cascade detector, working cache |
| Location Customization & Modes (PHASE C3-C4) | `backend/custom/`, `frontend/src/components/{LocationMetaModal,CustomizationTab}.tsx`, `docs/CUSTOMIZATION.md` | Implemented | `89.0%` coverage, persistent renames/tags/groups/order, 7-day deleted restore, 3 modes, safe defaults reset |
| Protocol Hardening & Zero-Signature Audit (PHASE C5) | `backend/protocols/{ghost,anchor,apex}/`, `tests/dpi-sim/`, `docs/ML_RESULTS.md` | Implemented | Tag-keyed GHOST nonce masking, 250-frame zero static bytes PASS, ML accuracy `49.3-50.6%` |
| GenUp Protocol (PHASE C6) | `backend/protocols/genup/`, `docs/GENUP.md`, `tests/ml-sim/` | Implemented | `87.5%` coverage, Chameleon+UDPN+UPGen, CustomOutbound `valtis-genup`, ML accuracy `51.30%`, 250-frame zero static bytes PASS |
| Key & Location Info Display (PHASE C7) | `backend/core/subscription_info_service.go`, `frontend/src/components/SubscriptionLocationsTab.tsx` | Implemented | Subscription expiry/quota/count, alive/dead/unknown breakdown, 7-day restore drawer |
| 6-Mode Tunnel Engine & UI (PHASE T1-T3) | `backend/tunnel/`, `frontend/src/components/TunnelTab.tsx`, `tests/tunnel/`, `docs/TUNNEL_MODES.md` | Implemented | `88.2%` coverage, live sing-box SOCKS5/HTTP/Mixed integration PASS, WinINET restore, TUN/port conflict detection, Provider override |
| Leak Protection, Auto-Update, Telemetry, Pool, Self-Heal (G-L) | `backend/{leaks,update,telemetry,pool,subscription}/`, `tests/{leaks,update}/` | Implemented | `80.2-86.1%` coverage, DNS fail-closed, Ed25519 signed update + rollback, privacy opt-in |
| Windows WFP & SCM Service | `backend/platform/windows/`, `docs/HARDWARE_TEST_CHECKLIST.md` | Implemented (Admin run pending) | `81.5%` coverage, x64+x86 ABI PASS, Named Pipe IPC PASS; live kernel run awaits Admin |
| Android Module (PHASE M) | `build/android/` (Wails skeleton only) | Gated | Awaiting user confirmation of live Windows DPI cascade test |
