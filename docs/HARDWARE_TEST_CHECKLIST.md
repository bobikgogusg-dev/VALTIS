# VALTIS_NEXT Hardware & Live Infrastructure Verification Checklist

This checklist lists every check that could **NOT** be executed automatically inside a non-elevated Windows shell without Docker/Python/live VDS access. Run each section in order and paste the raw output back to verify production readiness.

---

## 1. Live WFP Kernel Integration Test (Administrator PowerShell)

Verifies real `FwpmEngineOpen0`, `FwpmSubLayerAdd0`, `FwpmFilterAdd0`, loopback preservation (`127.0.0.1`), real TCP block of `1.1.1.1:443`, and clean traffic restoration after `RemoveKillSwitch()`.

```powershell
# Run in PowerShell as Administrator
cd C:\Projects\VALTIS\VALTIS_NEXT
$env:PATH = "C:\Projects\VALTIS\_build_tools\go\bin;$env:PATH"
go test -tags "windows integration" ./backend/platform/windows/ -run TestWFPIntegration -v
```

Expected: `--- PASS: TestWFPIntegration` (NOT `SKIP`), with logs showing `1.1.1.1:443` blocked and then restored.

---

## 2. Elevation-Free Windows SCM Service (`ValtisNext`)

Installs `ValtisNext` under `LocalSystem` so daily GUI launches require zero Administrator elevation.

```powershell
# Run in PowerShell as Administrator (one-time setup)
powershell -ExecutionPolicy Bypass -File C:\Projects\VALTIS\VALTIS_NEXT\scripts\install_service.ps1
sc.exe query ValtisNext
```

Expected: `STATE : 4 RUNNING`.

Then verify stopping the service cleanly removes all WFP filters:

```powershell
sc.exe stop ValtisNext
sc.exe start ValtisNext
```

---

## 3. End-to-End Kill Switch Browser Test (Normal User GUI)

1. Launch `C:\Projects\VALTIS\VALTIS_Builds\windows-x64\ValtisNext.exe` **WITHOUT** Administrator privileges.
2. Open `Advanced` -> verify green banner: `Служба ValtisNext активна (LocalSystem)`.
3. Ensure `WFP Kill Switch` is checked and click **Connect** to a dummy/unreachable server profile (tunnel stays down).
4. Open `https://google.com` in a browser. Expected: **blocked / cannot load**.
5. Click **Disconnect** in `VALTIS_NEXT`.
6. Reload `https://google.com`. Expected: **loads immediately**.

---

## 4. Live RU -> EU Cascade Deployment (Your RU + EU VDS)

Requires two clean Linux VDS nodes (RU entry + EU exit, e.g., Warsaw):

```bash
cd server
cp .env.example .env
# Fill RU_HOST, EU_HOST, SSH_KEY_PATH, SINGBOX_CONFIG_PATH in .env
docker compose -f docker-compose.yml config
bash scripts/deploy.sh
bash scripts/smoke_test.sh
```

Expected:
- External egress shows EU IP (`EGRESS:EU-PL-WARSAW` or your EU node IP).
- RU-entry contains 0 matches for `sing-box|vless|hysteria|xray` in processes and filesystem.

---

## 5. Real PCAP Capture & ML Verification (`tests/ml-sim/train.py`)

After Step 4 is live:

```bash
# On RU-VDS (capture real GHOST/ANCHOR/APEX flows over 24h)
sudo tcpdump -i any -w /tmp/valtis_live.pcap "port 443"

# On a Linux/Windows machine with Python 3 + numpy/torch installed
python3 tests/ml-sim/train.py --pcap /tmp/valtis_live.pcap
```

Expected:
- Baseline HTTPS vs HTTPS: `~50% +/- 2%`.
- GHOST / ANCHOR / APEX held-out accuracy: `<= 52.00%` (if `> 55%`, report top feature weights for another shaping iteration).
