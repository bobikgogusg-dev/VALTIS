# Deploying the RU-EU Cascade (VALTIS_NEXT)

Architecture reference: [server/CASCADE.md](../server/CASCADE.md).
Target topology: `Client -> RU-VDS:443 (Clean OpenSSH) -> Reverse SSH Tunnel (ssh -R) -> EU-VDS (sing-box + GHOST/ANCHOR) -> Internet`.

---

## 5-Step Production Deployment (From Clean Machine to Working Cascade)

### Step 1: Clone Repository & Generate Cascade SSH Key
```bash
git clone <your-valtis-next-repo-url> VALTIS_NEXT
cd VALTIS_NEXT/server
mkdir -p keys
ssh-keygen -t ed25519 -N "" -f keys/ru_entry_ed25519
```
> Keep `keys/ru_entry_ed25519` strictly on your operator workstation and EU-VDS. Never copy the private key to RU-VDS.

### Step 2: Configure Environment (`server/.env`)
```bash
cp .env.example .env
# Edit .env: set RU_HOST, EU_HOST, SSH_KEY_PATH, SINGBOX_CONFIG_PATH
```
Replace placeholder secrets (`VALTIS_UUID`, `VALTIS_REALITY_PRIVATE_KEY`, `VALTIS_SHORT_ID`, `VALTIS_HY2_PASSWORD`) inside `server/eu-exit/sing-box.json`.

### Step 3: Provision Clean RU-VDS (OpenSSH Only, Zero VPN Files)
On the RU entry VDS (Yandex Cloud / VK Cloud / Selectel / Timeweb / Beget):
```bash
useradd -m -s /usr/sbin/nologin tunnel
mkdir -p /home/tunnel/.ssh && chmod 700 /home/tunnel/.ssh
# Append ONLY the public key (keys/ru_entry_ed25519.pub) into /home/tunnel/.ssh/authorized_keys
# Copy server/ru-entry/sshd_config -> /etc/ssh/sshd_config and restart sshd
systemctl restart sshd
```

### Step 4: Deploy EU-VDS & Start Reverse SSH Tunnel in One Command
From your workstation (`VALTIS_NEXT/server`):
```bash
bash scripts/deploy.sh
```
This uploads `sing-box.json`, installs `valtis-eu-exit.service` and `valtis-cascade-tunnel.service` (`ssh -R 0.0.0.0:443:127.0.0.1:8443`), restarts both units, and runs `healthcheck.sh`.

*(Optional Docker Compose path on a local/staging Docker host: `docker compose --env-file .env config` then `docker compose --env-file .env up --build -d`.)*

### Step 5: Verify End-to-End with Smoke Test
```bash
bash scripts/smoke_test.sh
```
Confirms:
1. External egress IP resolves to your EU-VDS (`Poland` / `France`).
2. `valtis-cascade-tunnel.service` (`ssh -R`) and `valtis-eu-exit.service` are active and `RU_HOST:443` accepts connections.
3. RU-VDS contains **zero** `sing-box|vless|hysteria|xray` processes or config files.
