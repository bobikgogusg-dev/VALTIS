# VALTIS_NEXT Diagnostics, Scrubbed Logs & Health Dashboard

## 1. Экспорт логов (`ExportDiagnosticsZip`)

Создает архив `valtis-logs-YYYY-MM-DD-HH-MM.zip` с четырьмя файлами:
- `client.log`
- `probe.log`
- `core.log`
- `config_snapshot.json`

Функция `diagnostics.ScrubSecrets` автоматически вырезает все UUID, `password`, `psk`, `private_key`, `token`, `pbk`, `sid` и учетные данные из URI до записи в ZIP.

## 2. Диагностика соединения (`RunConnectionDiagnostics`)

Проверяет по шагам: `DNS` (включая проверку утечки DNS), `TCP`, `TLS`, `Protocol` (`GHOST`/`ANCHOR`/`APEX`/`VLESS`), `Speed (100 KB)` и `ExternalIP`. Возвращает структурированный список шагов и сводку формата:
`DNS: OK (DOH), TCP: OK (48ms), TLS: OK (54ms), GHOST: OK, Speed: 42.5 Mbps, внешний IP: 1.2.3.4`.

## 3. Health Dashboard (`GetHealthDashboard`)

Вкладка **Advanced -> Статистика** отображает реальные 24-часовые данные из `diagnostics.StatsTracker`:
- `Uptime %` за последние 24 часа
- Средняя задержка (`ms`) и SVG-график за 24 часа
- Количество авто-переключений (`SwitchCount`)
- Средняя скорость (`Mbps`)
