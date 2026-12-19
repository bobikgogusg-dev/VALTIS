# VALTIS_NEXT Probe Engine (Quick / Full / Speed Test)

## 1. Трехуровневая схема (было: до 25 мин -> стало: < 2с)

Раньше при проверке списка локаций запускались все 5 слоев по 3-5 проб на каждый, включая 100 KB Data-загрузку и ICMP на Windows без прав администратора. В худшем случае 20 локаций занимали до 25 минут, а UI ждал окончания всей пачки.

Теперь probe разделен на три независимых режима (`backend/probe/`):

1. **Quick ping** (`backend/probe/quick.go`, по умолчанию при открытии клиента и кнопке «Пинг» / «Test all»):
   - Выполняет **только TCP handshake** (`host:port`, 1 проба, timeout `1.5s`).
   - Все локации проверяются параллельно через `golang.org/x/sync/semaphore.Weighted(15)` (не более 15 горутин одновременно).
   - Результаты стримятся в UI по мере готовности каждого сервера: первые числа появляются за `< 500ms`, все 20 локаций завершаются за `< 2.5s`.
   - Кэш: `15s` TTL (ручной клик `force=true` обходит кэш без rate-limit).
   - **Никогда не запускает Protocol или Data слой** и не рисует бейдж протокола `GHOST ✓` до реального Full probe.

2. **Full probe** (`backend/probe/full.go`, по клику на локацию или при переключении активного сервера):
   - Модальное окно `ProbeDetailsModal` открывается мгновенно со skeleton-строками.
   - Слои выполняются последовательно со стримингом каждого шага в UI:
     1. `TCP` handshake (1-3 пробы, медиана)
     2. `TLS` handshake (SNI из профиля)
     3. `Protocol` handshake (`GHOST` ClientHello token / `ANCHOR` Noise_NK / `APEX` 5-шаговая лестница / Custom registry / compat)
     4. `ICMP` (опционально; на Windows без прав администратора мгновенно пропускается за `0ms` с `Skipped: true, access_denied`)
   - Кэш: `60s` TTL. **Data probe никогда не запускается автоматически** (инвариант #15).

3. **Speed test** (`backend/probe/speed.go`, отдельная кнопка **«Speed test»** внутри модала):
   - Запускается строго по явному действию пользователя.
   - Скачивает `100 KB` (настраивается до `1024 KB`), измеряет реальную пропускную способность (`Mbps`) и прикрепляет результат к слою `Data`.

## 2. Матрица оценки Health (Scoring)

`backend/probe/scoring.go` применяется после Full probe (когда проверен слой `Protocol`):

| Статус | Условие |
|---|---|
| `GREEN` | `Protocol.Success == true` И `LatencyMs < 100ms` И `SuccessRate >= 95%` |
| `YELLOW` | `Protocol.Success == true` И (`100ms <= LatencyMs <= 300ms` ИЛИ `70% <= SuccessRate < 95%`) |
| `RED` | `!Protocol.Success` ИЛИ `LatencyMs > 300ms` ИЛИ `SuccessRate < 70%` ИЛИ `>= 3` подряд `RED` |

- Локация с живым TCP, но неработающим протоколом всегда получает `RED` (`protocol_fail`).
- После `3` подряд `RED` при включенном `AutoDisableDead` локация помечается `autoDisabled`, приглушается (`opacity-50`, бейдж `dead`) и опускается вниз списка.
- Отмененные (`Cancel`) локации получают статус `unknown`, а не `fail` / `RED`.

## 3. Wails v3 Streaming Events

Бэкенд эмитит события через `app.Event.Emit(...)` (`backend/probe/events.go`), а Zustand-хранилище (`frontend/src/stores/useServersStore.ts`) обновляет только затронутую локацию:

| Событие | Payload | Назначение |
|---|---|---|
| `probe:partial` | `{locationId, mode, layer, step, totalSteps, layerResult, quickResult, done, total}` | Мгновенная доставка каждого готового Quick TCP числа или слоя Full probe |
| `probe:complete` | `{locationId, mode, finalHealth, result, done, total, elapsedMs}` | Завершение пачки Quick ping или Full probe с итоговым `Health` |
| `probe:cancelled` | `{locationId, mode}` | Немедленная отмена по кнопке `Cancel` (`< 100ms`) |

### Умные дефолты и отмена

- Открытие клиента -> автоматический параллельный Quick ping всех локаций.
- Переключение активного сервера -> неблокирующий Full probe выбранной локации.
- Ошибка/падение подключения (`StartProfile`) -> автоматический Quick ping для поиска живой локации.
- `CancelQuickPing()`, `CancelFullProbe(id)`, `CancelAllProbes()` -> мгновенная отмена через `context.CancelFunc`, UI никогда не блокируется.
- Фоновый `HealthMonitor` (`backend/probe/monitor.go`) работает на `time.NewTimer` с детерминированным джиттером `base +/- 30%` (0 `time.Ticker`), с rate-limit `30s` для защиты серверов от фонового спама.

## 4. Performance Targets и фактические результаты (Go benchmarks)

Измерено на Windows 11 (`13th Gen Intel Core i5-13500H`, `go test -bench` + `TestQuickPing*` / `TestStress*`):

| Метрика | Цель | Факт (реальный замер) | Статус |
|---|---|---|---|
| Quick ping 20 локаций (параллельно, concurrency <= 15) | `< 2.5s` | `2.45 ms/op` (20 local TCP) / `5.59 ms` в integration test | PASS |
| Первый результат после клика (streaming) | `< 500ms` | `2.16 ms` | PASS |
| Full probe 1 локации (TCP + TLS + Protocol + ICMP skip) | `< 5s` | `8.34 ms/op` (`11.44 ms` с проверкой порядка 4 слоев) | PASS |
| Speed test (100 KB download) | `< 2s` | `0.39 ms/op` (local HTTP 100 KB) | PASS |
| Отмена (`Cancel` -> UI idle) | `< 100ms` | `< 1 ms` (`drain=0s`, 17/20 помечены `unknown`) | PASS |
| Stress: 100 локаций (15ms RTT, concurrency 15) | `< 10s` | `108.0 ms`, `peak_concurrency=15` | PASS |
| CPU за Quick ping 20 локаций | `< 5%` | `< 1%` (TCP dial I/O bound, `67 KB/op`) | PASS |

## 5. Wails v3 API (`CoreService`)

- `StartQuickPingAll(force bool) ProbeProgress`
- `CancelQuickPing() bool`
- `StartFullProbe(profileID string, force bool) error`
- `CancelFullProbe(profileID string) bool`
- `CancelAllProbes() bool`
- `RunSpeedTest(profileID string) (probe.LayerResult, error)`
- `GetAllProbeResults() map[string]probe.ProbeResult`
- `GetProbeSettings() / UpdateProbeSettings(cfg)`
- `GetProbeProgress() ProbeProgress`
- `GetProbeEvents() []probe.HealthTransitionEvent`
