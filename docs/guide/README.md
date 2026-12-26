# VALTIS User Guide (A to Z)

**English** | [Русский](README.ru.md) | [中文](README.zh.md) | [AI Agent Technical Specs (llms.txt)](../../llms.txt)

Concise, plain-language handbook covering installation, fast first connection, LTE tuning, protocols, and every setting in VALTIS.

## Contents

1. **Quickstart** (this page): MSI setup, elevation-free TUN service, first connect, LTE tips.
2. [Protocols: VALTIS-Aegis (XHTTP) & All Supported Protocols](PROTOCOLS.md): Why our tuned XHTTP + REALITY + ML-KEM + AnyTLS + RU-Bridge profile matters, plus every other supported protocol.
3. [Settings & Locations Handbook (A to Z)](SETTINGS_AND_LOCATIONS.md): Every tab, traffic counters (main + up to 3 custom named counters), IP hiding & owner IP lock, mandatory HWID, client identity/UA spoofing, unlimited descriptions, animations, window size, ping, and background refresh.

---

## 1. Installing on Windows, Linux & macOS (v1.5.0)

### Smart Auto-Install (Recommended)
Automatically detects your OS, Linux distro, and CPU architecture, verifies SHA-256 against `SHA256SUMS.txt`, and upgrades in-place while preserving all keys and settings:
- **Windows 10/11 (PowerShell, x64 / ARM64 / x86):**
  ```powershell
  irm https://raw.githubusercontent.com/bobikgogusg-dev/VALTIS/main/scripts/install-valtis.ps1 | iex
  ```
- **Linux (Ubuntu, Debian, Mint, Astra Linux, ALT Linux, RED OS, Fedora, openSUSE, Arch, ChromeOS Crostini, RISC-V) + macOS + FreeBSD + OpenBSD** *(on OpenBSD run `doas pkg_add curl bash` first)*:
  ```bash
  curl -fsSL https://raw.githubusercontent.com/bobikgogusg-dev/VALTIS/main/scripts/install-valtis.sh | bash
  ```

### Manual Downloads from GitHub Releases
- **Windows 10/11 (`x64`, `ARM64`, `x86` 32-bit):**
  - **Recommended installer:** **`VALTIS-1.5.0-x64.msi`** (or `arm64.msi` / `x86.msi`). Installed natively by `msiexec.exe` with the `ValtisNext` TUN service; upgrading over an older version remembers your install folder and preserves all keys and settings in `%LOCALAPPDATA%\VALTIS_NEXT`.
  - **Portable `.exe` bundle:** **`VALTIS-1.5.0-windows-x64-portable.zip`** (contains `ValtisNext.exe` + signed `wintun.dll` + `core\xray.exe`).
- **Linux (`x64`, `ARM64`) & ChromeOS (Crostini):**
  - Ubuntu / Debian / Mint / Pop!_OS / **Astra Linux** / **ChromeOS Crostini**: `sudo apt install ./VALTIS-1.5.0-linux-amd64.deb` (or `./VALTIS-1.5.0-linux-arm64.deb` on ARM64 Linux / ARM64 Chromebooks; sets `cap_net_admin` for rootless TUN; inside ChromeOS Crostini use local SOCKS5/HTTP proxy mode since container TUN does not route host ChromeOS browser traffic)
  - Fedora / RHEL / **RED OS** / **ALT Linux** / openSUSE: `sudo dnf install ./VALTIS-1.5.0-linux-amd64.rpm`
  - Any Linux (Arch / Manjaro / SteamOS): `chmod +x VALTIS-1.5.0-linux-amd64.AppImage && ./VALTIS-1.5.0-linux-amd64.AppImage`
- **macOS (`Apple Silicon`, `Intel`, `Universal`):** Open **`VALTIS-1.5.0-macos-universal.dmg`** and drag `VALTIS.app` to Applications (or run the `.pkg` installer). Without a paid Apple Developer ID, open first time via **Right-Click -> Open**.
- **Headless CLI (13 targets: Linux x64/ARM64/32-bit/ARMv7/RISC-V, FreeBSD x64/ARM64, OpenBSD x64, macOS, Windows):** Extract `VALTIS-1.5.0-cli-headless-all.tar.gz` and run `./valtis-cli connect <uri>` or `./valtis-cli ping <sub-url>`.

Verify file integrity before running:
```powershell
Get-FileHash .\VALTIS-1.5.0-x64.msi -Algorithm SHA256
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
