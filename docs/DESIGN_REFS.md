# VALTIS_NEXT Design References (PHASE V3)

## 1. Benchmark Products and What We Borrow

### Mullvad VPN (Desktop)
- **What works:** Utility-first dark mode with zero marketing fluff, zero decorative illustrations, and strict traffic-light status semantics (green connected, amber warning, red disconnected/failure).
- **Applied to VALTIS_NEXT:** Single clear Connect primary action on the main view, crisp status line, inline Kill Switch and leak status rows, subtle surface stepping instead of shadows.

### Linear & Raycast (Desktop Apps)
- **What works:** Near-black neutral canvas (`#0A0A0A`) with stepped opaque surfaces (`#141414`, `#1E1E1E`), ultra-thin 1px borders (`#262626`), zero `backdrop-filter: blur()`, zero decorative gradients, Inter UI typography + monospace numeric alignment (`tabular-nums`), fast 150ms hover/state transitions.
- **Applied to VALTIS_NEXT:** Tabular server list with crisp 1px dividers, compact row context menu (`...`), single accent color (`#00FFFF`) reserved strictly for primary action, active selection, and focus states.

### macOS System Settings, 1Password & Hiddify Desktop
- **What works:** Fixed left sidebar with categorized monochrome icons paired with a clean right scrollable settings pane using flat `Label | Description | Control` rows separated by 1px horizontal rules.
- **Applied to VALTIS_NEXT:** Full two-column Advanced settings workspace (left navigation sidebar + flat right content pane), replacing heavy 3-column card grids and horizontal pill strips.

### Proton VPN (Desktop)
- **What works:** Clean persistent status bar, clear protocol and tunnel indicators, unobtrusive server search and filtering.
- **Applied to VALTIS_NEXT:** Compact bottom tunnel status strip on the main screen (`MIXED :20809 · WinINET` + crisp 8px state dot) and collapsible subscription groups in the tabular server list.

## 2. Anti-AI-Design Rules (Strictly Enforced)

Based on desktop UX critiques (Dribbble, YouTube UI design reviews, Linear/Raycast system guidelines), the following clichés are banned across `frontend/src`:
1. **Zero emojis in UI chrome** (no lock/shield/globe/lightning/warning/checkmark Unicode emojis; Lucide SVG icons `strokeWidth={1.5}` and VALTIS SVG logo only).
2. **Zero glassmorphism** (`backdrop-blur`, translucent frosted cards, `valtis-glass` removed completely).
3. **Zero decorative gradients** (no purple/indigo/cyan-mint `bg-gradient-to-*` backgrounds or text gradients).
4. **Zero neon glow / pulse / breathing loops** (no `box-shadow` glows around buttons or cards, no `animate-pulse` decorative rings).
5. **Zero 3-column AI feature cards** (settings use flat macOS-style rows and radio lists; servers use a clean tabular list).

## 3. VALTIS_NEXT Design Tokens

- **Canvas:** `#0A0A0A`
- **Surface:** `#141414`
- **Elevated / Hover:** `#1E1E1E`
- **Border (1px):** `#262626`
- **Primary Text:** `#EDEDED`
- **Secondary Text:** `#8A8A8A`
- **Muted Text:** `#5A5A5A`
- **Single Accent:** `#00FFFF` (primary action, active focus, active radio/selection)
- **Semantic Status:** Success `#22C55E`, Warning `#F59E0B`, Danger `#EF4444`
- **Typography:** `Inter` (UI) + `JetBrains Mono` (latencies, IP addresses, ports, hashes, logs)
- **Motion:** Functional transitions only (`150ms-200ms`), thin SVG progress ring on connecting.
