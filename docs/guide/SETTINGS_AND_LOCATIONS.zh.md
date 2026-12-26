# VALTIS 设置与节点管理手册（从 A 到 Z）

[English](SETTINGS_AND_LOCATIONS.md) | [Русский](SETTINGS_AND_LOCATIONS.ru.md) | **中文** | [返回使用指南](README.zh.md) | [AI 配置矩阵](../ai/PROTOCOLS_AND_CONFIG_MATRIX.md)

## 1. 主界面与节点列表管理

### 流量进度条与自定义计数器（Happ / Incy 风格 + LTE）
- **订阅配额条（最多 3 条）：** 支持显示主流量条、独立 **LTE** 流量条及自定义配额条（由订阅头 `traffic-bar-title`、`traffic-bar-1..3`、`x-lte-userinfo` 自动解析），并提供 4 种展示风格一键切换（**Happ**、**卡片**、**紧凑**、**极简**）。
- **节点上方实时流量栏：** 实时展示仅通过代理隧道的下载 (`↓`) / 上传 (`↑`) 速率、迷你波形图、按节点统计的总用量，并可添加 **最多 3 个自定义命名计数器**（如 `移动 LTE`、`办公`、`本月配额`），支持暂停、重命名、清零与 DPAPI 加密持久化。

### 多订阅管理、无限制说明与快捷链接
- **多订阅隔离：** 每个订阅均可置顶、折叠/展开、单独刷新或移入 7 天可恢复回收站；新增第 2 条订阅绝不会重置或覆盖第 1 条订阅的设置。
- **无限制订阅说明：** 后端与前端均不截断多行订阅公告，超长说明默认优雅展示 3 行并附带 **展开全部 / 收起** 按钮。
- **自动提取快捷链接：** 自动识别订阅头与说明中的面板、客服、Telegram 和续费链接。

### 节点 IP 隐藏与所有者锁策略
- **默认隐藏 IP：** 列表默认遮罩服务器 IP（`•••.•••.•••.•••`），防止截屏或录屏泄露节点。
- **所有者锁定 (`hide-server-ip: 1`)：** 当订阅管理员禁用 IP 查看时，VALTIS 会在 Go 后端强制隐藏该订阅的 IP、URI 与原始 JSON（含 `RawXrayJSON`），显示锁定图标与 `(i)` 原因说明，同时不影响其他未锁定订阅的自由查看。

### 真实 9 模式 Ping 2.0、一键可用性与抖动复测
- **9 种测速模式：** 默认 **智能通用 (`smart_universal`, Top #1)**，按列表 **从上到下 (`top_down`)** 经真实加密隧道测试（严格校检 HTTP 状态码与防劫持）：
  1. **智能通用 (`smart_universal`, 默认 Top #1)：** 优先自定义/订阅所有者端点，安全回退 Cloudflare 204 -> Google gstatic 204。
  2. **Cloudflare 204**（严格模式）
  3. **Cloudflare Trace + POP**（严格 HTTPS，返回出口机房代码如 `CF:FRA` 与出口 IP）
  4. **Google gstatic 204**（严格模式）
  5. **双通道验证 (CF + Google)**（并行双测，零误报）
  6. **自定义 Cloudflare Worker**（配套免费模板 `server/cloudflare-worker-ping/worker.js`）
  7. **仅检测可用性**（顶部独立 **可用性** 按钮，快速显示 `可用 (OK)` / `不可用`）
  8. **协议 / TLS 握手测试**
  9. **仅 TCP 端口**（明确标注可能受 DPI 假连接干扰）
- **顺序与抖动复测：** 支持 `从上到下`、`从下到上`、`最快优先`、`交错轮询`；内置延迟突增检测器（默认阈值 `+80ms / x2.0`），自动复测并附带 `(i)` 说明。
- **右键节点定制：** 重命名、SVG 国旗/自定义图标、分隔线与徽章样式、标签（`#VIP`、`#游戏`、`#4K`、`#AI`）、分组、拖拽排序、Raw JSON 编辑器以及 7 天删除回收站。

---

## 2. 全部设置选项卡说明（A-Z）

| 选项卡 | 功能说明 |
|---|---|
| **安全** | 顶部可按订阅切换独立作用域；支持握手防护 (`uTLS + ClientHello + 关闭 TFO`)、抗 16 KB 断流 (`Record Split` + `XHTTP Padding` + `1-3` 分包)、开关切换防护、WFP Kill Switch (`ValtisNext` 服务)、DNS Fail-Closed、IPv6 拦截以及 DNS/IPv6/WebRTC 泄漏测试。如订阅管理员下发 `lock-tspu-settings: 1`，界面会清晰提示并允许一键切换到其他未锁定订阅。 |
| **VALTIS-Aegis** | 5 档位切换、一键最高匿名、X25519 REALITY + AnyTLS 密钥生成器、级联中转向导 (`BridgeOnly`)、实时波次自动驾驶仪状态与手动探测、自定义特性构造器。 |
| **隧道** | 6 种隧道模式（`TUN valtis-tun0`、`Mixed`、`System Proxy`、`SOCKS5`、`HTTP`、`TProxy`）、端口配置、TUN 服务安装、9 步冲突诊断与局域网共享（内置抗 LAN-SSRF 防护）。 |
| **密钥与节点** | 订阅到期时间、配额条、存活/失效统计、设备 HWID 与 7 天回收站恢复。 |
| **路由** | 预设策略（`Smart`、`RU Direct`、`Global`、`Direct`、`Custom`）、一键服务开关（直连、YouTube、Discord、ChatGPT/AI、Telegram、去广告、**反间谍/追踪器拦截**）、`.srs` 规则集同步、Multi-Hop 双跳与实时规则命中测试。 |
| **应用分流** | 按 Windows 进程配置分流模式（`off` / `bypass` 绕过 / `on` 仅代理指定应用）。 |
| **DNS** | `DoH`（Cloudflare / Google / Quad9 / 自定义）、`FakeDNS`、国内外分流 DNS、广告/间谍拦截与 `ipv4_only` 防 AAAA 泄漏。 |
| **连接** | 实时查看每个进程与域名的活跃 TCP/UDP 连接、单条强制断开及一键加入路由规则。 |
| **自动化** | 自动选优、故障自动切换、开机自启与自动连接、**VPN 连接中后台静默更新订阅**（+/-2 小时随机抖动）以及 Wi-Fi/LTE/5G 自动协议切换。 |
| **测速与探测** | 9 种 Ping 2.0 模式、订阅所有者自定义端点与锁定状态、测试顺序、延迟抖动复测阈值、Full Probe 四层诊断与手动速度测试。 |
| **数据包** | MTU（LTE 自动 `<= 1360`）、TCP MSS、分片长度/间隔、填充预算 (`<= 15%`)、uTLS 浏览器指纹与 SNI 池。 |
| **外观与定制** | 强调色预设与自定义 HEX、节点列表密度（紧凑/标准/宽松）、全局字号缩放（90%/100%/110%）、3D/2D 地图与流量栏等组件显隐开关，以及 **新手引导** 入口。 |
| **通知与音效** | 5 套内置通知音效预设（`minimal` / `soft` / `tech` / `classic` / `silent`）、上传自定义 `.wav`/`.mp3`/`.ogg`（上限 2 MB，魔数校验）、音量调节、勿扰模式 (DND)、弹窗位置/时长与自定义文案模板。 |
| **统计 / 日志 / 快捷键 / 提供商** | 延迟图表、脱敏日志导出、快捷键（`Ctrl+K`、`Ctrl+,`、`Ctrl+Shift+C`、`Ctrl+R`、`Ctrl+Q`）与 Ed25519 签名 Provider Mode。 |
| **系统** | 界面动画开关、默认隐藏 IP、强制 HWID 保护（带 `(i)` 说明）、客户端名称与 User-Agent 伪装（VALTIS / Happ / Hiddify Next / v2rayN / Clash Meta / sing-box / 自定义）、窗口宽高自定义、最小化到托盘、Proxy Guard、省电模式、`.valtis-backup` / WebDAV 备份及签名更新检查。 |
