# VALTIS_NEXT DNS Configuration

## 1. Режимы DNS (`backend/dnsconfig/`)

| Режим | Описание | Защита от утечек |
|---|---|---|
| `default` | Системный DNS ОС (`local`) | Базовый |
| `doh` (по умолчанию) | DNS-over-HTTPS через туннель (`Cloudflare`, `Google`, `Quad9`, `Custom URL`) | Высокая (шифрованный DoH через `detour: proxy`) |
| `fakedns` | `fakeip` (`198.18.0.0/15`, `fc00::/18`) для TUN без утечки реальных DNS | Высокая; РФ-домены и процессы из Split Tunneling остаются на `dns-direct`, поэтому Split Tunneling не ломается |
| `custom` | Пользовательский DNS (DoH `https://...`, DoT `tls://...` или UDP IP) | Через `detour: proxy` |

## 2. Правила DNS и AdBlock Sinkhole

1. **Блокировка рекламы (`BlockAds: true`)**: домены рекламных сетей и трекеров (`doubleclick.net`, `googlesyndication.com`, `mc.yandex.ru`, `an.yandex.ru`, `ads.vk.com` и др.) перехватываются правилом `action: reject` (DNS sinkhole).
2. **РФ-домены (`RUDirectDNS: true`)**: `*.ru`, `*.rf`, российские банки, Госуслуги, маркетплейсы резолвятся через локальный `dns-direct` (`77.88.8.8`), не через VPN.
3. **Split Tunneling процессы**: домены процессов из `split_tunnel.json` резолвятся через `dns-direct`.
4. **Provider Override**: провайдер может зафиксировать политику DNS (`Locked: true`) через remote config (инварианты #11/#14).
