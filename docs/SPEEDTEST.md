# VALTIS_NEXT Full Speed Test

## 1. Архитектура (`backend/speedtest/`)

- **Download**: `10 MB` (`DefaultDownloadBytes`), расчет `Mbps`.
- **Upload**: `5 MB` (`DefaultUploadBytes`), расчет `Mbps`.
- **Ping**: `10` последовательных проб -> медиана (`PingMedianMs`) и stdev jitter (`PingJitterMs`).
- **Работа через туннель**: при активном подключении (`StateConnected`) HTTP-клиент направляется через локальный `mixed-in` (`127.0.0.1:<mixedPort>`), замеряя реальную пропускную способность через `GHOST` / `ANCHOR` / `APEX`.
- **История**: хранятся последние 5 замеров с автоматическим расчетом дельты (`DeltaDownloadMbps`, `DeltaUploadMbps`, `DeltaPingMs`) относительно предыдущего замера.
- **Provider Override**: провайдер может задать свои `DownloadURL`, `UploadURL`, `PingURL` через `ApplyProviderEndpoints(...)` (инварианты #11/#14).

## 2. UI

В **Advanced -> Статистика** расположена кнопка **Full Speed Test**, открывающая неблокирующее модальное окно (`SpeedTestModal.tsx`) с тремя крупными показателями (`Download`, `Upload`, `Ping + Jitter`), кнопкой **Cancel** и таблицей истории последних 5 тестов со сравнением.
