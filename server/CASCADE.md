# VALTIS_NEXT RU-EU Cascade Architecture

Status: Production Deployment Blueprint (Part 2)
Topology: `Client -> RU-VDS:443 (Clean SSH Relay) -> Reverse SSH Tunnel (ssh -R) -> EU-VDS (VALTIS-Aegis: XHTTP+REALITY / Vision / AnyTLS) -> Internet`

---

## 1. Core Security Principle: Zero-Trace RU Entry

1. **RU-VDS (Entry Hop):**
   - Strictly a clean Linux VM running only `openssh-server`.
   - Contains **ZERO** VPN binaries, configs, subscriptions, or private tunnel keys (zero files matching `sing-box|vless|hysteria|xray`).
   - Externally indistinguishable from an idle developer jumpbox / empty VM.
   - Only accepts incoming SSH from the EU-VDS IP with `GatewayPorts clientspecified` (or `yes`) and a locked-down `tunnel` user (`ForceCommand /usr/sbin/nologin`, `AllowTcpForwarding remote`, `PermitTTY no`).
2. **EU-VDS (Exit & Control Plane):**
   - Hosts the entire VPN stack (`sing-box` + `Xray-core` serving `VALTIS-Aegis`: `VLESS+XHTTP+REALITY`, `VLESS+Vision+REALITY`, and `AnyTLS`) and all private keys.
   - Actively **initiates** the outbound SSH connection to RU-VDS (`ssh -N -T -R 0.0.0.0:443:127.0.0.1:8443 tunnel@<RU_VDS_IP>`).
   - If RU-VDS is inspected or seized, zero VPN binaries, zero user keys, and zero outbound EU credentials are present on RU-VDS (only the public SSH key in `authorized_keys`).

```mermaid
flowchart LR
    C["VALTIS_NEXT Client\n(RU Mobile / ISP)"] -->|"TCP 443\n(VALTIS-Aegis Adaptive)"| RU["RU-VDS Entry\n(Clean OpenSSH Only\n0 VPN files)"]
    EU["EU-VDS Exit\n(Poland Primary / France Backup\nVALTIS-Aegis XHTTP / Vision / AnyTLS)"] -->|"Initiates ssh -R\n(Keys live on EU only)"| RU
    RU -->|"Forwarded via\nReverse SSH Tunnel"| EU
    EU -->|"Encrypted Egress"| NET["Open Internet\n(EU IP visible)"]
```

---

## 2. Region & Provider Selection

### EU Exit Nodes
- **Primary EU: Poland (Warsaw)**
  - Typical RTT from Moscow/SPb: `30-50 ms`
  - Target uptime SLA: `99.99%`
  - Clean residential/datacenter IP reputation and direct peering to Western Europe.
- **Backup EU: France (Paris / Gravelines)**
  - Typical RTT from Moscow/SPb: `45-65 ms`
  - Automatic failover target in the `VALTIS-Aegis` 5-gear adaptive ladder when Primary Poland degrades.

### RU Entry Providers & Whitelist AS Verification
Domestic RU mobile operators increasingly enforce strict AS/IP allowlists during regional throttling. Before deploying an RU entry VM, verify the allocated IP belongs to a whitelisted domestic autonomous system:

| Provider | Typical ASNs | Strengths | Pre-Deploy Check |
|---|---|---|---|
| **Yandex Cloud** | `AS200350` | Strongest domestic mobile whitelist resilience, high bandwidth | Verify IP prefix via RIPEstat / BGP and test TCP 443 from RU mobile SIM |
| **VK Cloud** | `AS47764` | Broad domestic peering and mobile operator reachability | Confirm clean inbound 443 policy and non-throttled EU egress |
| **Selectel** | `AS49505` | Reliable bare-metal/VDS SLA, clean routing to Warsaw | Verify AS49505 prefix reachability under mobile whitelist test |
| **Timeweb Cloud** | `AS210756`, `AS9123` | Fast provisioning, low cost, good Poland peering | Test packet loss to EU-PL over 24h before promoting to primary |
| **Beget** | `AS198610` | Stable domestic connectivity, simple firewall controls | Verify clean SSH keep-alive stability to EU-PL |

Whitelist AS verification command (run from EU/operator workstation):
```bash
curl -fsSL "https://stat.ripe.net/data/prefix-overview/data.json?resource=<RU_VDS_IP>" | jq '.data.asns'
```

---

## 3. Reverse SSH Watchdog (Systemd)

- Never rely on an unsupervised manual `ssh -R` session.
- `server/eu-exit/valtis-cascade-tunnel.service` runs on **EU-VDS** with:
  - `ExitOnForwardFailure=yes` (immediately exits if port 443 binding fails on RU-VDS).
  - `ServerAliveInterval=25` and `ServerAliveCountMax=3` (fast dead-peer detection on the internal SSH management channel; never exposed to client-facing DPI as a VPN heartbeat).
  - `Restart=always` and `RestartSec=5s` managed by systemd.
- Companion check `server/scripts/healthcheck.sh` verifies both SSH control liveness and end-to-end reachability through `RU:443 -> EU` and exits non-zero on failure for external monitoring or systemd `OnFailure` hooks.
