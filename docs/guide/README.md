# VALTIS User Guide (A to Z)

**English** | [Русский](README.ru.md) | [AI Agent Technical Specs (llms.txt)](../../llms.txt)

Concise, plain-language handbook covering installation, fast first connection, LTE tuning, protocols, and every setting in VALTIS.

## Contents

1. **Quickstart** (this page): MSI setup, elevation-free TUN service, first connect, LTE tips.
2. [Protocols: VALTIS-Aegis (XHTTP) & All Supported Protocols](PROTOCOLS.md): Why our tuned XHTTP + REALITY + ML-KEM + AnyTLS + RU-Bridge profile matters, plus every other supported protocol.
3. [Settings & Locations Handbook (A to Z)](SETTINGS_AND_LOCATIONS.md): Every tab, traffic counters (main + up to 3 custom named counters), IP hiding & owner IP lock, mandatory HWID, client identity/UA spoofing, unlimited descriptions, animations, window size, ping, and background refresh.

---

## 1. Installing on Windows

1. Download the native Windows Installer **`VALTIS-1.2.0-x64.msi`** (or `arm64.msi` / `x86.msi`).
2. Run the `.msi`: installed directly by Microsoft `msiexec.exe` with custom installation path selection and zero `%TEMP%` self-extractors.
3. The installer registers the **`ValtisNext`** Windows Service (LocalSystem). You then launch VALTIS as a standard user **without UAC prompts**, with full system Wintun TUN (`valtis-tun0`) and WFP Kill Switch ready out of the box.
4. Portable ZIP/folder users can install the TUN service later via **Settings -> Tunnel -> Install TUN Service**, or run in zero-admin **Mixed** mode.

Verify file integrity before running:
```powershell
Get-FileHash .\VALTIS-1.2.0-x64.msi -Algorithm SHA256
```

---

## 2. First Connection in 30 Seconds

1. Copy your subscription link (`https://...`, `happ://add/...`, `valtis://crypt/...`) or direct key (`valtis-aegis://`, `vless://`, `anytls://`, `hy2://`, `wg://`, etc.).
2. Click **Paste from Clipboard** (or **+ Key** / **QR**).
3. Click **Ping** (default: honest **Cloudflare 204** through the tunnel, checked top-to-bottom) or click **Availability** for a fast 1-click alive/dead check; switch between all 8 ping modes directly from the server toolbar or Settings.
4. Pick a location (or **Auto-Select** at the top) and click **Connect**.
5. Click **Test** inside the Exit IP & Services card on the left to verify your real exit IP and service reachability.

---

## 3. LTE & Strict Network Tips

- **Automatic LTE MTU Clamping:** On cellular/WWAN uplinks, VALTIS automatically clamps TUN MTU to `<= 1360` to avoid fragmentation stalls.
- **Anti-DPI Resilience:** Use **VALTIS-Aegis** (`Gear 1 XHTTP + REALITY + xmux` defeats 16 KB TCP stalls; `Gear 5 RU-Bridge` survives strict mobile ASN whitelists).
- **Smart Routing by Default:** Local banks/services stay direct, blocked platforms route through VPN, and ads plus spyware/telemetry trackers are blocked automatically.
- **1-Click Maximum Privacy:** Available under **Settings -> VALTIS-Aegis** (Global routing, DoH, ad + anti-spyware blocking, IPv6/WebRTC/STUN/mDNS reject, hidden server IPs, TUN + Kill Switch).
