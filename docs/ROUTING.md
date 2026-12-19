# VALTIS_NEXT Smart Routing Engine

## 1. Иерархия правил (детерминированная)

`backend/routing/engine.go` оценивает пакет (`Packet{Process, Domain, IP, Port}`) в строгом порядке приоритета:

1. `process` (priority `50`)
2. `fixed_ip` (`100`) / `cidr` (`200`)
3. `fixed_domain` (`300`)
4. `domain_suffix` (`400`)
5. `port` (`450`)
6. `geosite` (`500`)
7. `geoip` (`600`)
8. `default` (`999`)

Результаты кэшируются в O(1) LRU-кэше на **1000 записей** (очищается при смене профиля или изменении правил).

## 2. Встроенные профили маршрутизации

| Профиль | Поведение |
|---|---|
| `global` | Весь трафик через VPN (кроме локальных RFC1918 сетей) |
| `direct` | Весь трафик напрямую |
| `ru_direct` | РФ-сайты (банки, Госуслуги, Ozon, Wildberries, `*.ru`, `*.rf`, `geosite:category-ru`, `geoip:ru`) напрямую, остальное (включая YouTube) через VPN |
| `smart` (default) | РФ напрямую + заблокированные сервисы через VPN + реклама (`category-ads-all`, `mc.yandex.ru`, `an.yandex.ru`) блокируется |
| `custom` | Пользовательские правила из `user-rules.json` |

Провайдер может зарегистрировать и заблокировать собственный профиль через `RegisterProviderProfile(profile, lock)` (инварианты #11/#14).

## 3. Источники данных и Hot Reload

- Встроенная оффлайн-база (`backend/routing/geo.go`) содержит курируемые наборы `category-gov-ru`, `category-ru`, `category-ads-all`, `blocked-ru`, `geoip:ru`.
- Поддерживается скачивание и кэширование `geosite.dat` и `geoip.dat` (Loyalsoldier) через `SyncGeoDatabases()`.
- При изменении профиля или `user-rules.json` вызывается `hotReloadIfConnected()` -> `sing-box` перестраивает правила без перезапуска приложения.
