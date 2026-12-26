# VALTIS 使用指南（从入门到精通 A-Z）

[English](README.md) | [Русский](README.ru.md) | **中文** | [AI 智能体技术文档 (llms.txt)](../../llms.txt)

简明直观的用户手册：30 秒完成安装和首次连接、移动 LTE 与 GFW/DPI 抗封锁优化、增强协议实战用法以及全部设置项详解。

## 目录

1. **快速上手**（本页）：Windows / Linux / macOS 安装、免管理员权限 TUN 服务、首次连接与 LTE/GFW 建议。
2. [增强协议指南：如何使用 VALTIS-Aegis (XHTTP) 及全部协议](PROTOCOLS.zh.md)：5 档位选择场景、实时波次自动驾驶仪、自定义特性构造器、普通密钥强化、`AUTO / LTE-AUTO` JSON 订阅、第三方客户端导出与单端口 `:443` 部署。
3. [全部设置与节点管理手册 (A-Z)](SETTINGS_AND_LOCATIONS.zh.md)：流量进度条与 3 个自定义计数器、节点 IP 隐藏与所有者锁、强制 HWID、客户端 UA 伪装、Ping 2.0 九种模式、按订阅独立设置、自定义通知音效、外观定制、新手引导和后台静默刷新。

---

## 1. 在 Windows、Linux 和 macOS 上安装 (v1.4.3)

### 智能一键安装（推荐）
自动检测操作系统、Linux 发行版和 CPU 架构，自动校验 `SHA256SUMS.txt`，覆盖升级时完整保留所有密钥和设置：
- **Windows 10/11 (PowerShell, x64 / ARM64 / x86):**
  ```powershell
  irm https://raw.githubusercontent.com/bobikgogusg-dev/VALTIS/main/scripts/install-valtis.ps1 | iex
  ```
- **Linux (Ubuntu, Debian, Mint, Astra Linux, ALT Linux, RED OS, Fedora, openSUSE, Arch, ChromeOS Crostini, RISC-V) + macOS + FreeBSD + OpenBSD** *(OpenBSD 请先运行 `doas pkg_add curl bash`)*:
  ```bash
  curl -fsSL https://raw.githubusercontent.com/bobikgogusg-dev/VALTIS/main/scripts/install-valtis.sh | bash
  ```

### 从 GitHub Releases 手动下载
- **Windows 10/11 (`x64`, `ARM64`, `x86` 32 位):**
  - **推荐安装包：** **`VALTIS-1.4.3-x64.msi`**（或 `arm64.msi` / `x86.msi`）。由系统 `msiexec.exe` 安装并自动注册 `ValtisNext` TUN 服务，无需每次右键管理员运行；覆盖升级会记住原安装路径并保留 `%LOCALAPPDATA%\VALTIS_NEXT` 中的全部密钥与设置。
  - **便携版压缩包：** **`VALTIS-1.4.3-windows-x64-portable.zip`**（内含 `ValtisNext.exe` + 签名 `wintun.dll` + `core\xray.exe`）。
- **Linux (`x64`, `ARM64`) 与 ChromeOS (Crostini):**
  - Ubuntu / Debian / Mint / Pop!_OS / **Astra Linux** / **ChromeOS Crostini**: `sudo apt install ./VALTIS-1.4.3-linux-amd64.deb`（ARM64 请换用 `arm64.deb`；自动配置 `cap_net_admin` 实现免 `sudo` TUN；ChromeOS Crostini 中建议使用本地 SOCKS5/HTTP 代理模式）。
  - Fedora / RHEL / **RED OS** / **ALT Linux** / openSUSE: `sudo dnf install ./VALTIS-1.4.3-linux-amd64.rpm`
  - Arch / Manjaro / SteamOS / 通用 Linux: `chmod +x VALTIS-1.4.3-linux-amd64.AppImage && ./VALTIS-1.4.3-linux-amd64.AppImage`
- **macOS (`Apple Silicon`, `Intel`, `Universal`):** 打开 **`VALTIS-1.4.3-macos-universal.dmg`** 将 `VALTIS.app` 拖入应用程序（或运行 `.pkg`）。未签名的免费开源版本首次启动请使用 **右键 -> 打开**。
- **无头 CLI（13 个架构目标）：** 解压 `VALTIS-1.4.3-cli-headless-all.tar.gz`，运行 `./valtis-cli ping <订阅链接>` 或 `./valtis-cli connect <节点链接>`。

安装前请校验 SHA-256：
```powershell
Get-FileHash .\VALTIS-1.4.3-x64.msi -Algorithm SHA256
```

---

## 2. 30 秒完成首次连接

1. 复制订阅链接（`https://...`、`happ://add/...`、`valtis://crypt/...`）或单个节点链接（`valtis-aegis://`、`vless://`、`anytls://`、`trojan://`、`hy2://`、`wg://` 等）。
2. 在 VALTIS 主界面点击 **从剪贴板导入**（或 **+ 密钥** / **扫码**）。
3. 点击 **测速 (Ping)**（默认 Top #1 **智能通用**，严格按列表从上到下实测真实隧道连通性）或点击 **可用性**（快速检测节点存活）。
4. 选择节点（或顶部的 **自动选择** / 订阅中的 **`AUTO` / `LTE-AUTO`** 节点），点击大按钮 **连接**。
5. 点击左侧「出口 IP 与服务」卡片中的 **测试**，查看当前真实出口 IP 与常用服务可达性。
6. 首次使用可随时点击顶栏 **新手引导** 打开 6 步交互式向导与可搜索 FAQ。

---

## 3. 移动网络 (LTE/5G) 与严苛 DPI/GFW 环境建议

- **LTE 自动 MTU 限幅：** 检测到蜂窝/移动网络时，VALTIS 自动将 TUN MTU 限制在 `<= 1360`，避免分片卡顿。
- **抗封锁协议选择：** 日常与抗 16 KB 断流优先使用 **`VALTIS-Aegis` 档位 1 (`xhttp-reality`)**；中国 GFW 深度包长检测环境推荐 **档位 3 (`anytls-pad`)** 或 **档位 1**；移动白名单环境使用 **档位 5 (`ru-bridge`)** 或订阅自带的 **`LTE-AUTO`** JSON 均衡器节点。
- **一键最高匿名：** 进入 **设置 -> VALTIS-Aegis** 点击一键隐私预设，自动开启全局代理、DoH、广告与间谍拦截、封锁 IPv6/WebRTC/STUN/mDNS、隐藏节点 IP 以及 TUN + WFP Kill Switch。

---

## 4. 常见问题 (FAQ)

- **已开启 VPN 但无法上网：** 检查左侧警告横幅。如果电脑同时运行了其他 VPN（如 Happ 带有 `happ-xray` 虚拟网卡），请先在系统托盘中右键完全退出其他客户端，避免路由冲突。
- **为什么某个订阅无法查看节点 IP，而另一个可以？** 第一条订阅的管理员启用了 `hide-server-ip: 1` 保护节点防泄露，VALTIS 会显示锁定徽章与 `(i)` 说明并禁止导出原始配置；未锁定的其他订阅仍可自由切换显示。
- **如何在不断开 VPN 的情况下更新订阅？** 点击刷新按钮或开启 **设置 -> 自动化** 中的后台自动更新，VALTIS 会通过安全链路静默刷新，不中断当前连接，并保留你自定义的图标、名称、分组与标签。
