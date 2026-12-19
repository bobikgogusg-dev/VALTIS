# VALTIS_NEXT Packet-Level Tuning Specification

All packet parameters obey **Invariant #11** (`defaults < provider remote config < user override`, unless locked by provider) and apply live via `CoreService.UpdatePacketTuning` hot reload without restarting the desktop client.

## Parameter Reference

| Parameter | JSON Key | Description | Valid Range / Values | Default | Who Can Change | Danger Threshold |
|---|---|---|---|---|---|---|
| **MTU** | `mtu` | Maximum Transmission Unit for the `sing-box` TUN interface and GHOST frame caps | `576..1500` | `1420` | Both (Provider can lock or bound `[minMtu..maxMtu]`) | `< 1000`: lowers throughput and creates unusual packet size fingerprint |
| **TCP MSS Clamping** | `tcpMssClamping` / `tcpMssValue` | Controls TCP Maximum Segment Size clamping over the tunnel | `auto`, `fixed` (`536..1460`), `off` | `auto` (`MTU - 40`) | Both (Provider can lock) | `off` on PPPoE/LTE links may trigger PMTUD blackholes |
| **Fragmentation** | `fragmentation` | ClientHello and initial record segmentation strategy for `VALTIS-GHOST` | `off`, `stealth`, `aggressive` | `stealth` | Both (Provider can lock) | `aggressive` increases handshake overhead on lossy links |
| **Padding Budget** | `paddingBudget` | Maximum cumulative padding overhead ratio for GHOST GMM shaping | `0.00..0.15` safe (`0.00..0.30` hard cap) | `0.12` (12%) | Both (Provider can lock or cap `maxPadding`) | `> 0.20` (20%): lowers speed and increases ML detectability |
| **Jitter Budget** | `jitterBudgetMs` | Upper bound for deterministic AR(1) inter-packet timing jitter | `0..100` ms | `15` ms | Both (Provider can lock or cap `maxJitterMs`) | High jitter (`> 60 ms`) adds interactive latency |
| **Keep-Alive Interval** | `keepAliveMinSec` / `keepAliveMaxSec` | Uniform jittered keep-alive window for `VALTIS-ANCHOR` (never fixed interval) | `10..90` s (min), `min+10..180` s (max) | `22..58` s | Both (Provider can lock) | Narrow windows risk periodic heartbeat clustering |
| **uTLS Fingerprint** | `utlsFingerprint` | TLS ClientHello fingerprint mimicry for GHOST camouflage and VLESS/Trojan | `chrome`, `firefox`, `safari`, `randomized` | `chrome` | Both (Provider can lock) | Avoid mismatching ALPN with selected browser profile |
| **SNI Pool** | `sniPool` | List of SNI camouflage donor hostnames selected deterministically by seed | Hostname list | `www.microsoft.com`, `www.apple.com`, `cloudflare.com` | Both (Provider base always preserved; user extension controlled by `allowUserSniExtend`) | Using unreachable or blocked SNI donors degrades active-probe camouflage |
| **ALPN** | `alpn` | Application-Layer Protocol Negotiation list for TLS handshakes | `h2`, `http/1.1`, `h3`, custom | `["h2", "http/1.1"]` | Both (Provider can lock) | Custom non-standard ALPN values stand out to passive DPI |

## Ping Probe Modes & Windows ICMP Fallback

- **Default Mode (Windows):** `TCP Handshake` (port `443` by default), works cleanly without Administrator privileges.
- **Optional ICMP Echo:** On Windows hosts with strict EDR/firewall policies or restricted tokens, `IcmpSendEcho` can return `Access is denied`. When `icmp` is selected and OS access is denied, `backend/ping/engine.go` automatically falls back to `TCP Handshake` (`port 443`) and surfaces a clear banner in `Advanced -> Пинг` (`FallbackFrom: "icmp"`), provided the provider allows `tcp`.

## Hot Reload Flow

1. UI (`Advanced` -> `Пакеты`) dispatches `UpdatePacketTuning(cfg)` via Wails v3 bindings.
2. Go backend resolves `defaults < provider < user` under `Constraints` (`backend/packet/tuning.go`).
3. Tuning is persisted to `valtis_next_data.json` and, if currently connected, `SingBoxEngine.Reload` hot-applies the updated TUN MTU and outbound parameters without closing the desktop application.
