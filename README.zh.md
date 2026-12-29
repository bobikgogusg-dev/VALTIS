# VALTIS

**Language / Язык / 语言:** [English](README.md) | [Русский](README.ru.md) | **中文**  
**快速入口：** [最新版本 (`v1.5.1 BETA`)](https://github.com/bobikgogusg-dev/VALTIS/releases/latest) | [为何选择 VALTIS（全面对比 EN）](docs/ai/WHY_VALTIS_VS_OTHER_CLIENTS.md) | [关于 VALTIS (RU)](docs/guide/ABOUT_VALTIS.ru.md) | [完整使用指南 (A-Z)](docs/guide/README.zh.md) | [更新日志 (EN/RU/中文)](CHANGELOG.md) | [AI 智能体技术文档 (`llms.txt`)](llms.txt) | [Telegram (`@valtis_proxy`)](https://t.me/valtis_proxy)

开源跨平台桌面 VPN 代理客户端（支持 **Windows 10/11、Linux 含 Astra Linux / ALT Linux / RED OS、macOS 及无头 CLI**），基于 **Wails v3 + Go + React/TypeScript** 构建，内置 **sing-box 1.14** 核心（含原生 **AnyTLS**）与 **Xray-core** 伴生核心（XHTTP + 后量子 ML-KEM-768 + 共享批量测速 + 完整 JSON 多出口均衡器 `AUTO / LTE-AUTO`），集成原生 Windows **Wintun TUN** 服务 / Linux `CAP_NET_ADMIN` TUN / macOS `networksetup` & `utun`、WFP 断网保护（Kill Switch）、**双界面视图（默认极简模式 + 一键切换专业全功能模式）**、智能分流（`.srs` 规则集、多跳 Multi-Hop、应用分流、反间谍/追踪器拦截）、**11 模式真实 Ping 2.0 与可用性引擎**（默认 **Clash #2**、**VALTIS Smart 2.0**、严格自定义测速 URL、6 种延迟样式、点击 `?` 即时单节点复测）、**智能单击选中/热切换**（可自定义）、**极限匿名模式**（自动灰显禁用不隐藏真实 IP 的出口、中转/白名单/LTE、直连代理与全部自动模式，支持一键恢复标准模式）、**默认纯正 `Valtis/1.5.1` 客户端标识**、**订阅所有者公告铃铛 (`!`) 与强制必读通知**、**商业/付费密钥权限与按订阅独立设置**（新增第 2 个密钥绝不会覆盖第 1 个）、**5 套 CC0 工作室级通知音效包**（支持上传 `.wav`/`.mp3`/`.ogg` + 勿扰模式 + 模板）、**Obsidian Glass 深度外观定制**（58 套内置壁纸：43 套 3D + 15 套 2D 8K + 最多 10 张自定义图片，默认关闭并支持面板透明度调节与自动强调色同步、5 套背景主题、3 种圆角风格、密度、字号、协议列/国旗/组件开关）、交互式 **新手引导与 FAQ**、Natural Earth 50m HD 交互式 3D/2D 真实地图（支持连接动画、全屏与昼夜图层）、仅统计代理流量的按节点计数器（支持最多 3 个自定义计数器）、VPN 连接状态下后台静默更新订阅，以及统一抗封锁自适应协议 **`VALTIS-Aegis`** (`valtis-aegis://`)。

> **支持平台：** Windows 10/11 (`x64`、`ARM64`、`x86` 32 位，原生 `.msi` 覆盖升级并保留所有密钥与设置 + 便携 `.zip`)、Linux (`x64`、`ARM64`: `.deb` 适用于 Ubuntu/Debian/Mint/Astra Linux/ChromeOS Crostini，`.rpm` 适用于 Fedora/RHEL/RED OS/ALT Linux/openSUSE，`.AppImage`、`.tar.gz`)、macOS 12+ (`Apple Silicon`、`Intel`、`Universal`: `.dmg`、`.pkg`)，以及无头 `valtis-cli`（13 个架构目标：`linux-x64/arm64/386/armv7/riscv64`、`freebsd-x64/arm64`、`openbsd-x64`、`macos`、`windows`）。**不支持 iOS、Windows 7/8.1、ReactOS、Haiku、NetBSD 和 Solaris/illumos。**

## 为什么 VALTIS 优于其他代理客户端（速览）

- **综合优势：** 100% 开源（**GPLv3**，**零遥测**），同窗口内置 **`sing-box 1.14` + `Xray-core` 双核心**自动调度，内置 **11 种主流客户端测速模式**（Clash #2、VALTIS Smart 2.0、Happ、Karing、v2rayN、Hiddify、Incy、自定义 URL），以及单端口 `:443` 五档自适应抗封锁协议 **`VALTIS-Aegis`**。
- **普通用户的首选理由：** 开箱即用的极简模式（一键「粘贴并连接」、主界面弹出测速选择、14+4 核心设置）与一键切换专业模式（3D/2D 动画地图、流量统计、58 套壁纸）；Windows 原子级 **WFP Kill Switch** + 一键**极限匿名模式**；支持免 UAC 系统 **TUN** 或免管理员**普通代理**；断开不卡顿且不覆盖其他 VPN 代理；严格多订阅隔离且自动模式绝不消耗 **LTE** 流量。
- **VPN 服务商与密钥管理员的首选理由：** 核心级 `hide-server-ip: 1` 与全链路 `lock-export: 1` 防泄露、强制 `x-hwid`、按订阅独立权限锁（`lock-routing/dns/tunnel/tspu/ping/split/customization/speedtest/autoswitch`、`allowed-protocols`）、内置公告铃铛（`valtis-updates` / `mandatory`）、套餐标签与多流量条、Ed25519 白标及单链接 **Smart User-Agent Router**。
- **详细对比与完整说明：** [Why VALTIS vs Other Clients (EN)](docs/ai/WHY_VALTIS_VS_OTHER_CLIENTS.md) | [О VALTIS для пользователей и админов (RU)](docs/guide/ABOUT_VALTIS.ru.md)

## 智能一键安装（自动识别系统、发行版和 CPU 架构 + SHA-256 校验）

- **Windows 10/11 (PowerShell, x64 / ARM64 / x86):**
  ```powershell
  irm https://raw.githubusercontent.com/bobikgogusg-dev/VALTIS/main/scripts/install-valtis.ps1 | iex
  ```
- **Linux (Ubuntu, Debian, Mint, Astra Linux, ALT Linux, RED OS, Fedora, openSUSE, Arch, ChromeOS Crostini, RISC-V) + macOS + FreeBSD + OpenBSD** *(OpenBSD 请先运行 `doas pkg_add curl bash`)*:
  ```bash
  curl -fsSL https://raw.githubusercontent.com/bobikgogusg-dev/VALTIS/main/scripts/install-valtis.sh | bash
  ```

### 各平台支持能力一览

| 平台 | 架构 | 安装包 | 系统代理 | 系统 TUN | Kill Switch | 说明 |
|---|---|---|---|---|---|---|
| **Windows 10 / 11** | `x64`, `ARM64`, `x86` | `.msi`, 便携 `.zip` | 支持 (WinINET) | 支持 (`valtis-tun0` 服务) | 支持 (WFP) | `.msi` 覆盖升级保留全部密钥与配置 |
| **macOS 12+** | `Universal`, `ARM64`, `Intel` | `.dmg`, `.pkg` | 支持 (`networksetup`) | 支持 (`utun`) | 基础 | 无付费 Apple Developer ID 时首次打开请右键 -> 打开 |
| **Linux 桌面版** | `x64`, `ARM64` | `.deb`, `.rpm`, `.AppImage`, `.tar.gz` | 支持 (GNOME/KDE) | 支持 (`CAP_NET_ADMIN`) | 基础 | 支持 Ubuntu/Debian/Mint/Astra/ALT/RED OS/Fedora/Arch |
| **ChromeOS (Chromebook)** | `x64`, `ARM64` | Linux `.deb` (Crostini) | 支持 (本地代理) | 仅容器内 | 否 | Crostini 容器 TUN 不会直接接管宿主浏览器，建议使用本地代理模式 |
| **Linux RISC-V / 32 位 / ARMv7** | `riscv64`, `386`, `armv7` | `valtis-cli` | 支持 (SOCKS5/HTTP) | CLI TUN | 否 | 静态零 CGO 可执行文件，位于 `cli-headless-all.tar.gz` |
| **FreeBSD / OpenBSD** | FreeBSD `x64`/`ARM64`, OpenBSD `x64` | `valtis-cli` | 支持 (SOCKS5/HTTP) | 实验性 | 否 | 官方构建验证 (`CGO_ENABLED=0`)，不计划提供 BSD GUI |
| **不支持的系统** | Win 7/8.1, ReactOS, Haiku, NetBSD, illumos, iOS | 无 | 否 | 否 | 否 | Go 1.21+ 要求 Win 10+；部分小众内核不兼容 `sing-box`；iOS 不在范围内 |

## 文档中心（用户简明指南 vs AI 智能体技术规范）

| 面向人群 | 入口 | 内容涵盖 |
|---|---|---|
| **普通用户（清晰简明）** | [中文使用指南 (A-Z)](docs/guide/README.zh.md) · [English](docs/guide/README.md) · [Русский](docs/guide/README.ru.md) | 快速安装与 LTE 优化、[增强协议使用教程 (`VALTIS-Aegis` / XHTTP / AnyTLS / AUTO JSON + 全部 12+ 协议)](docs/guide/PROTOCOLS.zh.md)、[全部设置与节点说明 (A-Z)](docs/guide/SETTINGS_AND_LOCATIONS.zh.md) |
| **AI 智能体与开发者（深度技术规范）** | [`llms.txt`](llms.txt) · [为何选择 VALTIS（全面对比）](docs/ai/WHY_VALTIS_VS_OTHER_CLIENTS.md) · [`docs/ai/`](docs/ai/ARCHITECTURE_AND_INVARIANT_SPEC.md) | [VALTIS 与其他代理客户端全面技术对比与 FAQ](docs/ai/WHY_VALTIS_VS_OTHER_CLIENTS.md)、[架构与不变量规范](docs/ai/ARCHITECTURE_AND_INVARIANT_SPEC.md)、[VALTIS-Aegis 与 XHTTP 技术规范](docs/ai/VALTIS_AEGIS_XHTTP_SPEC.md)、[协议、请求头与配置矩阵](docs/ai/PROTOCOLS_AND_CONFIG_MATRIX.md)、[核心语言与性能优化审计](docs/CORE_OPTIMIZATION_AUDIT.md) |

---

## VALTIS-Aegis: 统一波次自适应抗封锁协议

现代深度包检测系统（中国 GFW、俄罗斯 TSPU 封锁波次、运营商机器学习流量识别）不会只采用单一手段，而是交替使用：**TCP 16 KB 断流**、**UDP/QUIC 全端口封锁**、**TLS-in-TLS 指纹识别**、**主动探测回放攻击**、**长连接 AI 时序/包长分类**以及**移动网络白名单 (ASN)**。

**`VALTIS-Aegis`** 不采用封闭自研加密（避免无法在其他客户端使用），而是把 **5 个经过实战验证的通用标准传输档位 (Gears)** 整合在同一个 **实时波次自动驾驶仪 (Live Wave Autopilot)** 和安全的 **自定义特性构造器** 下：

### 5 个可互操作传输档位（无单点故障）

| 档位 | 传输与加密栈 | 主要防御目标 | 原生兼容客户端 |
|---|---|---|---|
| **档位 1（默认）** `xhttp-reality` | VLESS + XHTTP (SplitHTTP) + REALITY + 后量子 ML-KEM-768 + `xPaddingObfsMode` + 浏览器 `xmux` 轮换 | 突破 **TCP 16 KB 断流** 与 **长流 ML 分类器**：模拟真实 Chrome 短生命周期 H2/TCP 会话 (60-240 秒)，将随机填充藏入 HTTP 请求头，零固定心跳 | VALTIS, Happ, v2rayN, V2RayTun, Shadowrocket |
| **档位 2（低延迟）** `vision-reality` | VLESS + REALITY + XTLS-Vision + 内置 TLS ClientHello 分片 | 游戏与 4K 观影最低延迟，消除 TLS-in-TLS 特征 | 所有主流客户端 |
| **档位 3（抗 GFW）** `anytls-pad` | 原生 **AnyTLS** (`sing-box 1.14`) + 动态 `padding_scheme` + TLS 分片 | 专攻中国 GFW 与包长分布分析，无需 Xray 伴生进程 | VALTIS, v2rayN, Hiddify, Nekobox, Clash Verge (Mihomo) |
| **档位 4（隐藏源站 IP）** `xhttp-cdn` | VLESS + XHTTP + TLS 1.3（前置 Cloudflare / CDN / 真实域名） | 彻底隐藏 VPS 真实 IP，防止 ASN 封锁与主动扫描 | 所有主流客户端 |
| **档位 5（白名单级联）** `ru-bridge` | 透明白名单入口中转（反向 `ssh -R`，入口机零 VPN 文件）-> 境外出口 | 应对极端移动网络白名单；`BridgeOnly` 模式对客户端完全隐藏出口 IP | 所有主流客户端 |

### 如何快速使用增强协议

- **桌面端直接使用：** 粘贴 `valtis-aegis://`、普通 `vless://`/`anytls://`/`trojan://` 或包含 **`AUTO` / `LTE-AUTO`** 的 Happ/INCY JSON 订阅，在 **设置 -> VALTIS-Aegis** 开启 **实时波次自动驾驶仪 (`auto`)**，或针对任意普通订阅在 **设置 -> 安全** 单独微调抗 16 KB / TLS 分片 / XHTTP 填充参数。
- **跨客户端同步使用：** 一键导出标准 `vless://`（含 `?extra={xmux, xPaddingObfsMode}`）与 `anytls://`，或部署 [server/sub-router/main.go](server/sub-router/main.go) 用一条订阅链接自动适配 VALTIS、Happ、v2rayN、Hiddify、V2RayTun、Shadowrocket 和 Mihomo。
- **单端口 `:443` 服务端部署：** 详见 [增强协议完整使用教程 (中文)](docs/guide/PROTOCOLS.zh.md) 与 [server/eu-exit/docker-compose.aegis.yml](server/eu-exit/docker-compose.aegis.yml)。

---

## 隐私保护、零泄漏与反间谍加固

- **全链路防泄漏：** TUN 接管 IPv6 (`fdfe:dcba:9876::1/126`) + 拦截 `ip_version: 6` 与 AAAA (`ipv4_only`)；`sniff` 与 `hijack-dns` 固定位于规则最前；拦截 WebRTC/STUN UDP、mDNS/LLMNR/NetBIOS/SSDP 和间谍/遥测域名；WFP Kill Switch 在热重载与换挡期间始终保持开启；自动驾驶仪探测严格仅通过本地回环代理执行（禁止直连操作系统路由泄漏）。
- **本地存储与订阅治理：** 本地配置文件通过 Windows **DPAPI** (`CryptProtectData`) 加密存储；Xray 伴生核心每次启动自动生成随机 SOCKS5 账号密码；服务端可通过 `hide-server-ip: 1` 强制隐藏节点 IP 并禁止导出原始配置；支持按订阅独立配置与所有者锁；支持模拟客户端名称与 User-Agent。

## AI 协同开发与审计致谢

- **主架构师与子智能体总协调：** Claude Opus 4.6 (XHigh)
- **协同开发、视觉设计与独立审计：** Gemini 4 Neon (xhigh)、GPT 6.3 Astra (xhigh)
- **官方 Telegram 频道：** [`@valtis_proxy`](https://t.me/valtis_proxy)

## 校验与开源协议

Windows 官方安装包采用 Microsoft 原生 `msiexec.exe` (`.msi`) 打包，并通过 GitHub Actions 可复现构建。安装前请始终核对 `SHA256SUMS.txt`：

```powershell
Get-FileHash .\VALTIS-1.5.1-x64.msi -Algorithm SHA256
```

本项目基于 **GNU General Public License v3.0 (GPLv3)** 开源。详见 [LICENSE](LICENSE) 与 [NOTICE](NOTICE)。
