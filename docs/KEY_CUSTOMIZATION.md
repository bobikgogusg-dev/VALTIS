# VALTIS_NEXT Key & Location Visual Customization Guide

Every location card and section divider in `VALTIS_NEXT` can be customized either **directly inside VPN keys / subscriptions** (for providers and shareable links) or visually inside the desktop UI (palette button on any server card).

---

## 1. Inline Key Parameters (`v_*` Query Params)

Append any combination of `v_*` parameters to `vless://`, `hysteria2://`, `trojan://`, `vltis-ghost://`, `vltis-anchor://`, `vltis-apex://`, or custom provider URIs (`acme-vpn://`). They are ignored by `sing-box` and rendered automatically by `VALTIS_NEXT`:

| Parameter | Values / Example | Effect |
|---|---|---|
| `v_sep` | `none`, `line`, `glow`, `dashed`, `dots`, `pill` | Visual divider rendered above this location card |
| `v_sep_title` | `Игровые · 25 Гбит/с` | Divider section heading above this location |
| `v_sep_font` | `sans`, `mono`, `bold`, `wide`, `italic`, `cyber` | Font style for the divider heading |
| `v_sep_color` | `%2300FFFF` (`#00FFFF`) | Divider line and heading accent color |
| `v_font` | `sans`, `mono`, `bold`, `wide`, `italic`, `cyber` | Font style for the location name |
| `v_color` | `%2300FFAA` (`#00FFAA`) | Card accent border, highlight bar, and badge color |
| `v_badge` | `VIP`, `4K`, `AI`, `NO ADS`, `25G` | Custom tag pill next to the location name |
| `v_group` | `Европа` | Logical section/group label |
| `v_icon` | `FI`, `flag:DE`, `icon:bolt` | Preset country flag or vector icon |

### Example Styled Key

```text
vless://<uuid>@198.51.100.10:443?security=reality&pbk=<pbk>&type=grpc&v_sep=glow&v_sep_title=Игровые%20серверы&v_font=cyber&v_color=%2300FFAA&v_badge=25G&v_icon=FI#Финляндия%20Игровой
```

---

## 2. Standalone Divider Lines Inside Subscriptions

Providers can also place standalone divider lines anywhere inside a subscription bundle; `VALTIS_NEXT` automatically attaches each divider above the following server:

```text
valtis-divider://🔥 Быстрые · Европа?style=glow&font=wide&color=%2300FFFF
vless://...

#--- 🎮 Игровые серверы ---
vless://...

=== ⭐ AI и YouTube ===
hysteria2://...
```

## 3. One-Click Export From Desktop UI

Click the **palette icon** on any server card -> pick divider style, heading, font, accent color, and badge -> click **"Копировать ключ с оформлением"** to get the ready-to-share URI with all `v_*` parameters embedded.

---

## 4. Subscription Owner Announcements (Bell with `!` & Mandatory Mode)

Key owners can publish announcements directly inside subscription HTTP response headers. VALTIS displays a dedicated Bell icon on the subscription header with a prominent `!` badge (or user-selected counter/dot) and opens a clean modal when `priority: "mandatory"` is unread.

### HTTP Headers

| Header | Values / Example | Effect |
|---|---|---|
| `valtis-updates` | JSON array (raw or `base64:`) of cards: `[{"id","title","body","badge","tone","date","url","priority","mandatory","accentColor","icon","buttonLabel"}]` | Multi-card announcements inside the Bell modal and inline banner |
| `valtis-update-title` | `Обновление серверов` | Shorthand single announcement heading |
| `valtis-update-body` | `Добавлены 25G локации` | Shorthand single announcement body |
| `valtis-update-priority` | `optional`, `prominent`, `mandatory` | Controls emphasis; `mandatory` auto-opens modal until user clicks «Ознакомился» |
| `valtis-update-mandatory` | `1` / `true` | Shorthand for `priority: mandatory` |
| `valtis-update-color` | `#F59E0B` | Custom HEX accent color for Bell badge and modal border |
| `valtis-update-icon` | `bell`, `exclamation`, `sparkles`, `shield`, `megaphone` | Custom icon rendered inside the announcement modal |
| `valtis-update-button` | `Открыть кабинет` | Custom label for CTA link button |

---

## 5. Paid / Commercial Key Entitlements & Owner Locks

Commercial VPN key owners can declare plan branding, owner identity, and fine-grained locks. VALTIS enforces every lock honestly on both backend and UI, always showing **who** set the restriction (`Владелец ключа «Имя»...`) without breaking other keys in multi-subscription setups.

| Header | Values / Example | Effect |
|---|---|---|
| `valtis-plan` | `PRO`, `VIP`, `ULTRA` (max 16 chars) | Plan badge rendered next to subscription name |
| `valtis-owner` | `AcmeVPN` (max 48 chars) | Brand name cited in honest restriction explanations |
| `lock-export` / `allow-export` | `1` / `0` | Blocks copying URI, QR code export, Raw JSON view/edit, and strips raw URIs |
| `lock-speedtest` / `allow-speedtest` | `1` / `0` | Disables built-in speedtest for this key's locations |
| `lock-customization` / `allow-customization` | `1` / `0` | Blocks renaming locations, changing icons, card styles, and reordering |
| `lock-autoswitch` / `allow-autoswitch` | `1` / `0` | Disables Auto-Switch / `Автовыбор` for this subscription |
| `lock-split` / `allow-split` | `1` / `0` | Blocks Split Tunneling bypass rules while this subscription is active |
| `lock-updates-hide` | `1` | Prevents hiding unread owner announcements without reading |
| `allowed-protocols` | `vless,valtis-aegis,anytls` | Restricts connection to the listed protocols for this key |
| `hide-server-ip` | `1` | Hides raw server IP/port everywhere (UI, logs, tooltips, probes) |
| `lock-tspu`, `lock-ping`, `lock-routing`, `lock-dns`, `lock-tunnel`, `lock-auto-refresh` | `1` (plus optional `*-reason` header) | Locks individual sections while keeping other subscriptions unlocked |
