# VALTIS_NEXT Tunnel Modes Guide

VALTIS_NEXT supports **6 dedicated tunnel delivery modes** so users and providers can balance full system-wide protection, compatibility with existing VPN adapters, and unprivileged execution.

## 1. Mode Comparison Matrix

| Mode | Default Port | Admin Required | Kill Switch Support | Best Use Case |
|---|---|---|---|---|
| **TUN** (`tun`) | Virtual NIC (`valtis-tun0`) | Yes (or LocalSystem SCM service) | **Full** (TCP + UDP + ICMP + DNS) | Daily primary VPN protection with zero leaks |
| **TProxy** (`tproxy`) | `1081` | Yes | **Partial** (redirected TCP/UDP) | Transparent routing without adding a virtual TUN interface |
| **SOCKS5** (`socks5`) | `1080` | No | **None** | Telegram Desktop, Firefox, torrent/SSH clients, or running alongside another VPN |
| **HTTP** (`http`) | `8080` | No | **None** | Browsers, `curl`, git, IDEs, CI terminals |
| **System Proxy** (`system_proxy`) | `8080` (WinINET) | No | **None** | Quick browser-wide proxy on Windows with automatic WinINET restore on disconnect/exit |
| **Mixed** (`mixed`) | `TUN + 1080 + 8080` | Only if TUN checked | **Full** (when TUN enabled) / **None** (proxy-only) | Running system TUN alongside local SOCKS5/HTTP listeners for specific apps |

## 2. Quick Setup Examples

### Telegram Desktop via SOCKS5
1. Open **Advanced -> Туннель**, choose **SOCKS5** (or **Mixed** with SOCKS5 checked).
2. Keep `Bind: 127.0.0.1`, port `1080` (optionally set `Username` / `Password`).
3. In Telegram: *Settings -> Advanced -> Connection type -> Use custom proxy -> SOCKS5*, host `127.0.0.1`, port `1080`.

### Chrome / Edge via System Proxy (No Admin)
1. Open **Advanced -> Туннель**, select **Системный прокси (WinINET)**, port `8080`.
2. VALTIS_NEXT snapshots your existing Windows `Internet Settings` (`ProxyEnable`, `ProxyServer`, `ProxyOverride`), activates `127.0.0.1:8080`, and broadcasts `INTERNET_OPTION_SETTINGS_CHANGED`.
3. On disconnect or app exit (`defer CleanupTunnelOnExit()`), your exact prior Windows proxy settings are restored automatically.

### Terminal / `curl` via HTTP Proxy
```powershell
curl.exe -x http://127.0.0.1:8080 https://ifconfig.me
```

## 3. Conflict Resolution & Safety

- **Port Already In Use:** Before starting `sing-box`, VALTIS_NEXT probes all required ports. If port `1080` or `8080` is occupied, it surfaces `ConflictKind="port"` with a verified free `SuggestedPort` and a one-click fix button in the UI.
- **External TUN Adapter Collision:** Before starting `TUN` (or `Mixed` with TUN), VALTIS_NEXT inspects active OS adapters (`happ-xray`, `wintun`, `wireguard`, `sing-tun`, `nekobox`). If another VPN TUN is active, it prevents routing table corruption and offers one-click switching to **SOCKS5**.
- **Kill Switch Honesty:** Switching from `TUN` to `SOCKS5`/`HTTP`/`System Proxy` triggers an explicit confirmation dialog (*"Kill Switch будет отключён. Продолжить?"*), and the main screen badge immediately turns amber (`SOCKS5 · No kill switch`).

## 4. Provider Remote Config Override (Invariant #20)

Signed provider manifests can restrict available modes or lock the active tunnel mode:
```json
{
  "allowed_tunnel_modes": ["tun", "socks5", "mixed"],
  "default_tunnel_mode": "tun",
  "locked_settings": {
    "tunnel_mode": true
  }
}
```
Disallowed modes are disabled in UI with the tooltip `"Ограничено провайдером"` and rejected at the Go backend.
