# VALTIS_NEXT Architecture

## 1. High-Level System Diagram

```mermaid
flowchart LR
    UI["React 18 + TypeScript UI\n(Zustand Store + Tailwind + SVG Flags)"]
    Bindings["Wails v3 Typed Bindings\n(frontend/wailsjs/)"]
    State["backend/state\nConnection State Machine\n(Single Source of Truth)"]
    Sub["backend/subscription\nURI & Profile Parser"]
    Routing["backend/routing\nDeterministic Rule Engine\n& Split DNS"]
    Proto["backend/protocols\nGHOST / ANCHOR / APEX\n(CustomOutbound)"]
    Core["backend/core\nsing-box Library Bridge\nstart / stop / status / metrics"]
    Net["OS Network Stack\n(TUN / WFP / System Proxy)"]

    UI <-->|"RPC + Events"| Bindings
    Bindings <--> State
    State --> Sub
    State --> Routing
    State --> Core
    Routing --> Core
    Proto --> Core
    Core <--> Net
```

## 2. Responsibility Boundaries (Invariant #5)

- **Go Backend (`backend/`) is the Single Source of Truth:**
  - `backend/state/`: Owns the finite state machine (`IDLE -> CONNECTING -> CONNECTED -> DEGRADED -> RECONNECTING -> IDLE`), active profile selection, runtime status snapshots, and Wails v3 `StateService` exposed to TypeScript.
  - `backend/core/`: Isolates `sing-box` lifecycle (`start(config)`, `stop()`, `status()`, `metrics()`). No platform UI code imports `sing-box` directly.
  - `backend/protocols/`: Implements `VALTIS-GHOST`, `VALTIS-ANCHOR`, and `VALTIS-APEX` as composable `CustomOutbound` adapters conforming to their `wire-spec.md` specifications.
  - `backend/routing/`: Deterministic priority rule evaluator (`fixed IP > CIDR > fixed domain > domain suffix > geosite > geoip`), split DNS policy, Windows process split-tunneling, and sing-box config exporter.
  - `backend/subscription/`: Multi-scheme parser (`vltis-ghost://`, `vltis-anchor://`, `vltis-apex://`, `vless://`, `vmess://`, `trojan://`, `ss://`, `hy2://`, `tuic://`, `wg://`) and HWID-aware subscription sync.
- **React Frontend (`frontend/`) is Strictly View + Command Dispatch:**
  - Never parses raw VPN URIs, never builds sing-box JSON, and never holds authoritative connection state.
  - Consumes strongly typed Wails v3 bindings from `frontend/wailsjs/` and renders minimal dark-first UI (`#050505` background, `#121212` glass surfaces, `#00FFFF` cyan primary, `#00FFAA` mint secondary, Inter + JetBrains Mono, offline SVG flags only).

## 3. Repository Layout

```text
VALTIS_NEXT/
├── main.go                       # Wails v3 application entrypoint & window setup
├── go.mod / go.sum               # Go 1.23+ module (wails/v3 v3.1.0 + backend pkgs)
├── INVARIANTS.md                 # 10 non-negotiable system invariants
├── ARCHITECTURE.md               # This document
├── LICENSE / NOTICE / README.md  # GPL-3.0, Throne attribution, build guide
├── backend/
│   ├── core/                     # sing-box bridge interface & implementation
│   ├── protocols/
│   │   ├── ghost/                # VALTIS-GHOST wire-spec.md & Go CustomOutbound
│   │   ├── anchor/               # VALTIS-ANCHOR wire-spec.md & Go CustomOutbound
│   │   └── apex/                 # VALTIS-APEX wire-spec.md & Go CustomOutbound
│   ├── routing/                  # Rule models, evaluator, YAML/JSON parser, sing-box export
│   ├── subscription/             # Subscription & URI parser
│   └── state/                    # Connection state machine + Wails StateService
├── frontend/
│   ├── src/
│   │   ├── components/           # ConnectButton, ServerList, IconPicker, SVG Flags
│   │   ├── pages/                # Main, Settings, Advanced
│   │   ├── stores/               # Zustand UI mirror store
│   │   └── assets/               # Offline SVG country flags & brand logo
│   └── wailsjs/                  # Auto-generated Wails v3 TypeScript bindings
├── docs/                         # PROJECT_STATE.md, DECISIONS.md, THREAT_MODEL.md, ROUTING.md
├── scripts/                      # Build & dev helper scripts
└── tests/                        # E2E, DPI-sim, ML-sim, active-probing, determinism
```

## 4. Frontend Stack Justifications

### Tailwind CSS vs CSS Modules -> **Tailwind CSS**
- **Why Tailwind:** The VALTIS_NEXT visual language relies on a tight, consistent token palette (`#050505`, `#121212`, `#00FFFF`, `#00FFAA`, glass borders at 20% opacity) shared across dozens of compact interactive controls. Tailwind v3/v4 JIT eliminates dead CSS automatically, keeps layout/spacing co-located with JSX components, and prevents drift across `Main`, `Settings`, and `Advanced` pages without maintaining parallel `.module.css` boilerplate.
- **Guardrail:** All brand hex colors and fonts (`Inter`, `JetBrains Mono`) are centralized as CSS variables so theme changes never require hunting raw hex codes across components.

### Zustand vs Jotai -> **Zustand**
- **Why Zustand:** Because Go is the single source of truth (Invariant #5), frontend state is not a complex client-side reactive dependency graph (where Jotai's bottom-up atoms shine). Instead, frontend state is a clean read-only mirror of backend snapshots (`status`, `profiles`, `settings`) plus a handful of local UI flags (`activePage`, `searchQuery`, `modalOpen`). Zustand provides a single flat store with zero Provider boilerplate and direct `.getState()` / `.setState()` updates from Wails event callbacks outside React components.

## 5. Platform Notes

- **Windows (Primary):** Wails v3 over Edge WebView2 (`go-webview2`). Production builds avoid bundled kernel `.sys` drivers and disable WebView2 renderer code integrity where EDR hooks conflict (ADR-001).
- **Android:** Planned via dedicated module or Wails v3 mobile target once validated in Part 2.
- **iOS:** Explicitly excluded (Invariant #9). Zero iOS directories, manifests, or code exist in this repository.
