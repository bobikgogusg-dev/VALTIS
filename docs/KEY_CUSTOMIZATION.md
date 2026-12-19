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
