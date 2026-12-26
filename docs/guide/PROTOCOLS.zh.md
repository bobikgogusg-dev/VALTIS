# VALTIS 协议指南：如何使用 VALTIS-Aegis (XHTTP) 及全部增强协议

[English](PROTOCOLS.md) | [Русский](PROTOCOLS.ru.md) | **中文** | [返回使用指南](README.zh.md) | [AI 技术规范](../ai/VALTIS_AEGIS_XHTTP_SPEC.md)

## 为什么需要 VALTIS-Aegis（深度调优 XHTTP + 5 档位自适应）

单一传输协议在面对动态封锁时很容易失效：
- **TCP 16 KB 断流（TSPU 波次）：** 在每个长 TCP 流传输 16-24 KB 后强制切断。
- **UDP/QUIC 封锁：** 直接导致 Hysteria2、TUIC 和 WireGuard 不可用。
- **AI 机器学习流量识别 (ML)：** 通过长连接持续时间、固定周期心跳包和均匀包长分布识别代理流量。
- **移动网络 ASN 白名单：** 仅放行特定白名单域名与本地自治系统 IP。

**`VALTIS-Aegis`** 不发明封闭私有加密，而是将 **5 个经过安全审计的国际标准协议档位** 整合到同一个 **实时波次自动驾驶仪 (Live Wave Autopilot)** 中：

| 档位 | 内部技术栈 | 核心优势 | 兼容客户端 |
|---|---|---|---|
| **1. `xhttp-reality`（默认）** | VLESS + XHTTP (SplitHTTP) + REALITY + 后量子 ML-KEM-768 + `xPaddingObfsMode` + 浏览器 `xmux` 轮换 | 突破 **TCP 16 KB 断流** 与 **ML 长流识别**：自动轮换类似 Chrome 的短 H2/TCP 会话 (60-240 秒)，将随机填充隐藏在 HTTP 请求头中，无固定心跳 | VALTIS, Happ, v2rayN, V2RayTun, Shadowrocket |
| **2. `vision-reality`** | VLESS + REALITY + XTLS-Vision + 内置 TLS ClientHello 分片 | 游戏与 4K 视频最低延迟，消除 TLS-in-TLS 特征 | 所有主流客户端 |
| **3. `anytls-pad`** | 原生 AnyTLS (`sing-box 1.14`) + 动态 `padding_scheme` + TLS 分片 | 专攻中国 GFW 与包长分布检测，无需启动 Xray 伴生进程 | VALTIS, v2rayN, Hiddify, Nekobox, Clash/Mihomo |
| **4. `xhttp-cdn`** | VLESS + XHTTP + TLS 1.3（前置 Cloudflare / CDN / 真实网站域名） | 彻底隐藏源站 VPS IP，防 ASN 封锁与主动探测 | 所有主流客户端 |
| **5. `ru-bridge`（级联中转）** | 白名单入口机反向隧道 (`ssh -R`) -> 境外出口 | 突破极端移动白名单；`BridgeOnly` 模式对客户端完全隐藏境外出口 IP | 所有主流客户端 |

---

## 如何使用增强协议（分步实战教程）

### 场景 1：根据你的网络环境选择最佳档位

| 你的网络场景 | 推荐配置 | 原因 |
|---|---|---|
| **家庭 Wi-Fi / 遭遇 TCP 16 KB 断流** | **`VALTIS-Aegis` -> 档位 1 (`xhttp-reality`) + 自动驾驶 `auto`** | 短生命周期 `xmux` + HTTP 头填充混淆可同时绕过 16 KB 阻断和 AI 分类器 |
| **中国 GFW / 严苛包长与 TLS-in-TLS 检测** | **档位 3 (`anytls-pad`)** 或 **档位 1 (`xhttp-reality`)** | AnyTLS 动态填充方案 + 严格校验的 `uTLS Chrome` 可有效抵抗 GFW Ex1-Ex5 过滤 |
| **在线游戏 / 4K 直播（追求极限低延迟）** | **档位 2 (`vision-reality`)** | 直接运行在内置 `sing-box` 中，无 HTTP 多路复用额外开销 |
| **移动 4G/5G LTE 与白名单运营商** | **档位 5 (`ru-bridge`)**、**档位 4 (`xhttp-cdn`)** 或 **`AUTO / LTE-AUTO` JSON** | 自动启用 LTE MTU `<= 1360`，结合 CDN 或白名单级联出口 |
| **防止服务器真实 IP 暴露与被封** | **档位 4 (`xhttp-cdn`)** 或 **档位 5 (`BridgeOnly`)** | 客户端永远不会直连真实出口服务器 IP |

### 场景 2：在 VALTIS 中分步配置 `VALTIS-Aegis`

1. **导入密钥或一键生成服务端密钥：**
   - 点击 **从剪贴板导入** / **+ 密钥** 粘贴 `valtis-aegis://...` 或订阅链接。
   - 自建服务器用户可在 **设置 -> VALTIS-Aegis -> 密钥生成器** 一键生成唯一的 `UUID + REALITY X25519 + AnyTLS + 随机 padding_scheme`。
2. **开启实时波次自动驾驶仪（`auto` 模式）：**
   - 在 **设置 -> VALTIS-Aegis** 开启 **实时波次自动驾驶仪** 并选择 **`auto`** 模式（如需固定单一档位打游戏，可选 **`pinned`** 模式，固定模式下仅上报波次不会重启隧道）。
   - 自动驾驶仪按 90-240 秒随机抖动周期，严格经由本地隧道代理探测 26-44 KB 流量（绝不直连运营商网卡泄漏 IP）。检测到 16 KB 断流或 TLS 重置后自动切换下一档位，且全程保持 WFP Kill Switch 开启。
   - 点击 **立即检测波次** 可随时手动触发一次实时探测。
3. **可选：开启「一键最高匿名」：**
   - 在同一页面点击一键最高匿名，即可同步启用 `TUN + WFP Kill Switch + 全局分流 + DoH + 广告/追踪器拦截 + 屏蔽 IPv6/WebRTC/STUN/mDNS + 隐藏 IP + 关闭应用分流`。
4. **使用自定义特性构造器（安全防呆）：**
   - 可按需添加 6 类白名单扩展：`padding`、`xmux`、`fragment`、`header`、`sni`、`download_split`（XHTTP 上下行分离下载路径）。
   - 内置安全护栏会自动拦截危险参数（禁止 `allowInsecure`、禁止固定心跳 `hKeepAlivePeriod > 0`、禁止 CRLF 注入，且填充开销硬性限制在 15% 以内）。

### 场景 3：强化普通密钥（`vless://`、`trojan://`、`anytls://`、`hy2://`）与 `AUTO / LTE-AUTO` 订阅

即使你的订阅提供的是普通节点链接或 Happ/INCY JSON，VALTIS 同样提供深度增强：

1. **原生支持 `AUTO` 与 `LTE-AUTO` 多出口均衡器订阅（Happ / INCY JSON）：**
   - 直接粘贴订阅链接（`https://...` 或 `happ://add/...`）。
   - 从 `v1.4.3` 起，VALTIS 原生解析包含 **`balancers`、`burstObservatory`、`leastLoad`** 的完整 Xray JSON 节点数组（如 **`Авто #1..#5`**、**`LTE-AUTO`** 的 VLESS XHTTP + Trojan XHTTP 双通道等），并交由加固后的本地 `Xray-core` 伴生核心运行（自动强制 `allowInsecure=false`、本地 `127.0.0.1` 密码认证 SOCKS5、修复 `xmux` 冲突参数并安全清理无 `.dat` 文件的规则引用）。
2. **按订阅独立调优抗 16 KB / DPI 防护：**
   - 打开 **设置 -> 安全**，在顶部作用域栏选择目标订阅（第 1 个与第 2 个订阅设置完全隔离），开启：
     - **握手防护** (`uTLS Chrome/Firefox/Safari + ClientHello 分片 + 关闭 TFO`)
     - **抗 16 KB 断流** (`sing-box` Record Split + `Xray-core` `XHTTP Padding Obfs` 与 `1-3` 分包)
     - **分片强度：** 常规 DPI 使用 `stealth`（40-90 字节，10-35 毫秒），强封锁波次使用 `aggressive`（10-30 字节，5-20 毫秒）。
3. **自动识别 `Trojan + XHTTP` 与 `VLESS + ML-KEM-768`：**
   - 带有 `type=xhttp` 的 `trojan://` 以及带有 `type=xhttp` / `encryption=mlkem768...` 的 `vless://` 会自动交由 `Xray-core` 处理，无需手动切换核心。

### 场景 4：在 Happ、v2rayN、Hiddify 和 Shadowrocket 中使用同一套增强协议

1. **一键导出通用链接：** 在 **设置 -> VALTIS-Aegis** 导出标准 `vless://`（自动附带 `?extra={"xPaddingObfsMode":true,"xmux":{...}}`）与 `anytls://`，直接导入其他客户端即可连接同一台服务器。
2. **一条智能订阅链接自动适配所有客户端：** 部署仓库自带的 [server/sub-router/main.go](../../server/sub-router/main.go)：
   - `Valtis/*` 返回 `valtis-aegis://`（5/5 档位 + 自动驾驶）；
   - `Happ/*`、`V2RayTun/*`、`Shadowrocket/*` 返回 4 条标准 `vless://`（`XHTTP 抗 16KB`、`Vision`、`CDN`、`中转桥`）；
   - `v2rayN/*` 返回全部 5 条（`vless://` + `anytls://`）；
   - `Hiddify*`、`NekoBox*`、`Mihomo` 返回 4 条（`Vision`、`AnyTLS`、`CDN`、`中转桥`）；
   - 普通浏览器与扫描器访问时仅返回无害 HTML 伪装页面。

### 场景 5：单端口 `:443` 服务端部署与级联中转

1. 全部 4 个服务端出口档位共享 **单一公网 TCP `:443` 端口**（L4 SNI 分流，前置代理不解密 TLS）：
   - 使用 [server/eu-exit/docker-compose.aegis.yml](../../server/eu-exit/docker-compose.aegis.yml) 搭配 [nginx-sni-443.conf](../../server/eu-exit/nginx-sni-443.conf)（或 [haproxy-sni-443.cfg](../../server/eu-exit/haproxy-sni-443.cfg)）、[xray-aegis.json](../../server/eu-exit/xray-aegis.json) 和 [sing-box.json](../../server/eu-exit/sing-box.json)。
2. 移动网络白名单场景请参考 [server/CASCADE.md](../../server/CASCADE.md) 部署干净的反向 `ssh -R` 级联入口，并在客户端启用 `BridgeOnly`。
3. 部署完成后可在 VPS 上运行 [server/scripts/verify_aegis_vps.sh](../../server/scripts/verify_aegis_vps.sh) 验证真实 SNI 与抗探测一致性。

---

## VALTIS 支持的全部协议与格式矩阵

| 协议 / 格式 | 链接前缀 / 格式 | 执行核心 | 推荐用途 |
|---|---|---|---|
| **VALTIS-Aegis** | `valtis-aegis://`, `aegis://` | `Xray-core` + `sing-box` | 抗 GFW / TSPU 16 KB / AI 检测与移动 LTE 的首选默认协议 |
| **AUTO / LTE-AUTO Xray JSON** | JSON 数组 / 对象（含 `balancers`、`burstObservatory`） | `Xray-core`（加固伴生核心） | Happ / INCY 订阅中的多出口自动均衡器节点 |
| **VLESS** (REALITY / Vision / XHTTP / gRPC / WS / H2 / TLS) | `vless://` | `sing-box` / `Xray-core` | 最通用的现代高性能代理协议 |
| **AnyTLS** | `anytls://` | `sing-box 1.14` | 抗 GFW / 抗 TLS-in-TLS 动态填充协议 |
| **VMess** | `vmess://` | `sing-box` | 兼容传统面板与节点 |
| **Trojan** (TLS / WS / gRPC / HTTPUpgrade / XHTTP) | `trojan://` | `sing-box` / `Xray-core` | HTTPS/TLS 伪装与 CDN/LTE XHTTP 通道 |
| **Shadowsocks** | `ss://` | `sing-box` | 轻量高速连接 |
| **Hysteria2** | `hy2://`, `hysteria2://` | `sing-box` | 高丢包网络下的 UDP/QUIC 极速传输（支持端口跳跃） |
| **TUIC** | `tuic://` | `sing-box` | 低延迟 QUIC 方案 |
| **WireGuard** | `wg://`, `wireguard://` | `sing-box` | 企业/家庭私网高速三层隧道 |
| **AmneziaWG / AmneziaVPN** | `vpn://` | `sing-box` | 混淆版 WireGuard |
| **SOCKS5 / HTTP 代理** | `socks://`, `socks5://`, `http://` | `sing-box` | 标准代理与多跳前置入口 |
| **Clash Meta / Mihomo YAML** | YAML 订阅 | VALTIS 解析器 -> `sing-box` | 直接导入 Clash 格式订阅 |
| **原生 Raw JSON** | sing-box / Xray JSON | `sing-box` / `Xray` | 客户端内直接导入与编辑 JSON |
| **VALTIS 加密链接** | `valtis://crypt/...` | AES-GCM | 分享订阅时不暴露明文 URL |
| **第三方客户端深度链接** | `happ://add/...`, `v2raytun://import/...`, `hiddify://import/...`, `streisand://import/...`, `v2box://import/...` | 自动解包 | 直接粘贴即可导入 |
