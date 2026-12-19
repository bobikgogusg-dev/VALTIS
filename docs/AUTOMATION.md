# VALTIS_NEXT Automation & Quick Settings

## 1. Auto-Select и Auto-Switch (`backend/autoswitch/`)

- **Auto-Select**: выбирает лучший сервер по комбинированному скору (`latency + jitter*2 + successRatePenalty + protocolWeight`). На Wi-Fi приоритет у `GHOST`, на LTE/5G приоритет у `ANCHOR`.
- **Auto-Switch (4 режима)**:
  - `off`: не переключать и не уведомлять.
  - `push`: только уведомление о деградации.
  - `switch`: тихое переключение через hot-reload (session resumption).
  - `switch_push` (default): авто-переключение + push-уведомление.
- **Таймаут триггера**: `1..20s` (default `5s`). Ручной выбор сервера защищает от нежелательных переключений при `mode = off`.

## 2. Auto-Connect (`backend/automation/`)

- `off`: ручное подключение.
- `on`: авто-подключение при запуске приложения VALTIS.
- `on_os_start`: регистрация в Windows Registry `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` (`"ValtisNext" = "<path>\ValtisNext.exe" --auto-connect`) без прав администратора.

## 3. Авто-обновление подписок (с джиттером)

- Интервал: `1..24ч` (по умолчанию `12ч +/- 2ч` детерминированного джиттера, без фиксированного heartbeat).
- При ошибке сети используется кэш с повтором через `15 мин` (не спамит сервер).

## 4. Quick Settings на главном экране и Уведомления

Под кнопкой Connect расположена компактная панель из 4 быстрых переключателей:
1. Протокол (`APEX / GHOST / ANCHOR / Compat`)
2. Маршрут (`Smart / RU Direct / Global / Direct`)
3. DNS (`DoH / FakeDNS / Default`)
4. Split Tunneling (`Off / Bypass / On`)

Событие Wails `valtis:notification` отображает ненавязчивые уведомления о деградации/переключении, обновлении подписки и ошибках подключения.

## 5. Авто-выбор протокола под сеть (`backend/netselect/`)

- Определяет активный физический интерфейс (`Wi-Fi`, `Ethernet`, `LTE`, `5G`), игнорируя виртуальные/TUN-адаптеры.
- В режиме `auto`:
  - `Wi-Fi` / `Ethernet` -> `valtis-ghost` (максимальная скорость); при отказе GHOST по данным probe автоматически откатывается на `valtis-anchor` (APEX ladder).
  - `LTE` / `5G` -> `valtis-anchor` (стабильность и MOBIKE-миграция).
- При ручной фиксации (`force-ghost`, `force-anchor`, `force-apex`) смена сети не меняет выбранный протокол.
- При переходе `Wi-Fi <-> LTE` (`OnNetworkChange`) автоматически инвалидируется кэш probe.
