import React from 'react'
import { AlertTriangle, CheckCircle2, Loader2, RefreshCw, TrendingUp } from 'lucide-react'
import type { ProbeResult } from '../../wailsjs/valtis-next/backend/probe/models'
import { CacheSource, HostKind, LayerName, QuickStatus } from '../../wailsjs/valtis-next/backend/probe/models'
import type { FullProbeProgress } from '../stores/useServersStore'
import { InfoButton } from './ui/InfoButton'
import { Tooltip } from './ui/Tooltip'

const STALE_AFTER_MS = 30 * 60_000

export type PingDisplayStyle =
  | 'exact_source'
  | 'signal_ms'
  | 'quality_ms'
  | 'detailed'
  | 'minimal'
  | 'availability'

export const PING_DISPLAY_STYLE_OPTIONS: Array<{
  id: PingDisplayStyle
  label: string
  shortLabel: string
  preview: string
  desc: string
}> = [
  {
    id: 'exact_source',
    label: 'Пинг + источник (по умолчанию)',
    shortLabel: 'Пинг + источник',
    preview: '48ms (Clash · CF)',
    desc: 'Точная задержка в миллисекундах и источник ответа (Clash, Smart, Worker, Google).',
  },
  {
    id: 'signal_ms',
    label: 'Полоски уровня + мс',
    shortLabel: 'Полоски + мс',
    preview: '▂▄▆█ 48ms',
    desc: '4-уровневый индикатор отзывчивости маршрута и точное число миллисекунд.',
  },
  {
    id: 'quality_ms',
    label: 'Оценка отклика + мс',
    shortLabel: 'Оценка + мс',
    preview: 'Отлично · 48ms',
    desc: 'Понятный бейдж качества задержки (Отлично / Норм / Средне / Медленно) и задержка.',
  },
  {
    id: 'detailed',
    label: 'Технический (HTTP / Jitter / POP)',
    shortLabel: 'Подробно (HTTP)',
    preview: '48ms · 204 · FRA',
    desc: 'Задержка, реальный HTTP-код (204/200), warm/cold сокет, jitter (при 2+ пробах) и POP.',
  },
  {
    id: 'minimal',
    label: 'Минималистичный (только мс)',
    shortLabel: 'Минимал (мс)',
    preview: '48ms ●',
    desc: 'Максимально чистый список: только цифра в миллисекундах и цветной индикатор.',
  },
  {
    id: 'availability',
    label: 'Только статус доступности',
    shortLabel: 'Только статус',
    preview: '● Работает',
    desc: 'Без цифр в строке: сразу показывает «Работает», «Медленно», «Таймаут», «Ошибка DNS» и др.',
  },
]

interface PingTestProps {
  result?: ProbeResult
  protocol: string
  displayStyle?: string
  errorStyle?: 'question' | 'na'
  hideIp?: boolean
  disableRefresh?: boolean
  quickRunning?: boolean
  refreshing?: boolean
  nowMs?: number
  fullProgress?: FullProbeProgress
  onClick: () => void
  onRefresh?: () => void
}

function shortProtocolCode(protocol: string): string {
  switch ((protocol || '').toLowerCase()) {
    case 'valtis-aegis':
    case 'aegis':
      return 'Aegis'
    case 'anytls':
      return 'AnyTLS'
    case 'vless':
      return 'VLESS'
    case 'vmess':
      return 'VMess'
    case 'trojan':
      return 'Trojan'
    case 'shadowsocks':
    case 'ss':
      return 'SS'
    case 'hysteria2':
    case 'hy2':
      return 'HY2'
    case 'tuic':
      return 'TUIC'
    default:
      return (protocol || 'PROXY').toUpperCase()
  }
}

function resolveMethodLabel(result: ProbeResult | undefined, protocol: string): string {
  if (result?.methodLabel && result.methodLabel.trim().length > 0) {
    return result.methodLabel.trim()
  }
  const code = shortProtocolCode(result?.protocol || protocol)
  switch (result?.latencyLayer) {
    case LayerName.LayerProtocol:
      return `URLTest via ${code}`
    case LayerName.LayerTLS:
      return 'TLS'
    case LayerName.LayerTCP:
      return 'TCP'
    case LayerName.LayerICMP:
      return 'ICMP'
    case LayerName.LayerData:
      return 'Data'
    default:
      return 'TCP'
  }
}

function formatLatencyText(result: ProbeResult): string {
  if (result.subMs && result.latencyMs === 0) {
    return '<1ms'
  }
  if (result.latencyMs > 0) {
    return `${result.latencyMs}ms`
  }
  if (result.latencyMs === 0 && (result.quickStatus === QuickStatus.QuickStatusOK || result.quickStatus === QuickStatus.QuickStatusDegraded)) {
    return '<1ms'
  }
  return 'timeout'
}

function formatCompactEndpoint(result?: ProbeResult): string {
  if (!result) return ''
  if (result.cloudflareColo) return `CF:${result.cloudflareColo}`
  const raw = (result.endpointLabel || '').trim()
  if (!raw || raw.toLowerCase() === 'native') return ''
  const isReserve = raw.includes('(резерв)')
  const base = raw.replace('(резерв)', '').trim().toLowerCase()
  let clean = raw
  switch (base) {
    case 'mihomo-cf':
      clean = 'Clash · CF'
      break
    case 'mihomo-google':
    case 'mihomo-google-https':
      clean = 'Clash · Google'
      break
    case 'happ-cf':
      clean = 'Happ · CF'
      break
    case 'happ-google':
    case 'happ-google-https':
      clean = 'Happ · Google'
      break
    case 'cloudflare':
    case 'cf-trace':
    case 'trace':
      clean = 'CF'
      break
    case 'gstatic':
    case 'gstatic-https':
    case 'google':
      clean = 'Google'
      break
    case 'custom':
    case 'custom-cf':
    case 'worker':
      clean = 'Worker'
      break
    case 'owner':
    case 'provider':
      clean = 'Владелец'
      break
    case 'cf+google':
      clean = 'CF+Google'
      break
    case 'tcp-port':
      clean = 'TCP порт'
      break
    case 'handshake':
      clean = 'Handshake'
      break
    default:
      clean = raw
  }
  return isReserve ? `${clean} · резерв` : clean
}

function describeFailure(result: ProbeResult | undefined): {
  shortLabel: string
  heading: string
  body: string
  severity: 'hard' | 'warn' | 'policy'
} {
  const reason = (result?.healthReason || '').toLowerCase()
  const httpSt = result?.httpStatus || 0

  if (reason.includes('custom_url_missing')) {
    return {
      shortLabel: 'нет URL',
      heading: 'Свой URL / Worker не задан',
      body: 'Выбран режим «Свой URL / Worker», но публичный https:// адрес еще не указан.\n\nУкажите URL в панели над списком серверов или в Настройки -> Пинг и пробы и нажмите «Проверить URL».',
      severity: 'policy',
    }
  }
  if (reason.includes('blocked_by_ip_policy') || reason.includes('blocked_by_policy')) {
    return {
      shortLabel: 'запрещено',
      heading: 'Ограничено политикой владельца ключа',
      body: 'Владелец подписки ограничил этот метод или URL проверки (hide-server-ip / lock-ping).\n\nИспользуйте разрешенные честные режимы через туннель: Clash #2 (по умолчанию) или VALTIS Smart 2.0.',
      severity: 'policy',
    }
  }
  if (reason.includes('urltest_unsupported')) {
    return {
      shortLabel: 'не подд. URL',
      heading: 'Протокол не поддерживает HTTP-проверку этого URL',
      body: 'Этот профиль не имеет HTTP-прокси выхода для данного режима (например нативный Aegis или неполный локальный профиль).',
      severity: 'policy',
    }
  }
  if (reason.includes('ssrf_dns_rebinding_blocked') || reason.includes('ssrf_target_blocked') || reason.includes('ssrf_dns_no_public_ip')) {
    return {
      shortLabel: 'блок SSRF',
      heading: 'Адрес заблокирован защитой от SSRF',
      body: 'Домен тестового URL разрешился в приватный/локальный IP-адрес или не вернул публичных IP. Укажите публичный HTTPS-домен (например *.workers.dev).',
      severity: 'policy',
    }
  }
  if (reason.includes('empty_response')) {
    return {
      shortLabel: '0 байт',
      heading: 'Сервер вернул пустое тело ответа (0 Б)',
      body: 'Для замера скорости нужен адрес, отдающий тестовый поток байтов, а не пустой /204.',
      severity: 'warn',
    }
  }
  if (reason.includes('xray_missing')) {
    return {
      shortLabel: 'нет Xray',
      heading: 'Не найден компонент Xray-core',
      body: 'Для проверки этого профиля (XHTTP / JSON-балансировщик) требуется встроенный xray.exe. Проверьте установку VALTIS или антивирус.',
      severity: 'hard',
    }
  }
  if (reason.includes('fakeip_dns_detected')) {
    return {
      shortLabel: 'FakeIP DNS',
      heading: 'Системный DNS вернул FakeIP (198.18.x.x)',
      body: 'На компьютере активен перехват DNS сторонним VPN (FakeDNS), и резервный DNS через туннель не смог разрешить указанный домен.',
      severity: 'warn',
    }
  }
  if (reason.includes('dns_fail')) {
    return {
      shortLabel: 'ошибка DNS',
      heading: 'Ошибка разрешения DNS',
      body: 'Не удалось разрешить доменное имя сервера или тестового адреса.\n\nЭто часто связано с блокировкой DNS провайдером или активным чужим VPN, а не с поломкой самой локации.',
      severity: 'warn',
    }
  }
  if (reason.includes('html_captive_portal')) {
    return {
      shortLabel: 'HTML-портал',
      heading: 'Отклонена HTML-страница на кастомном URL',
      body: 'Указанный URL вернул HTML-страницу (например, заглушку провайдера или обычный сайт) вместо HTTP 204 или JSON/text 200.',
      severity: 'warn',
    }
  }
  if (reason.includes('body_too_large')) {
    return {
      shortLabel: 'ответ >4КБ',
      heading: 'Ответ тестового URL превышает 4 КБ',
      body: 'Кастомный URL вернул слишком большое тело ответа. Используйте легкий эндпоинт /204 или Cloudflare Worker.',
      severity: 'warn',
    }
  }
  if (reason.includes('dual_cf_only')) {
    return {
      shortLabel: 'только CF',
      heading: 'Частичная доступность: работает Cloudflare, но не Google',
      body: 'В двойном тесте (Dual 204) Cloudflare ответил успешно, но Google gstatic 204 не ответил через эту локацию.',
      severity: 'warn',
    }
  }
  if (reason.includes('dual_google_only')) {
    return {
      shortLabel: 'только Google',
      heading: 'Частичная доступность: работает Google, но не Cloudflare',
      body: 'В двойном тесте (Dual 204) Google gstatic 204 ответил успешно, но Cloudflare 204 не ответил через эту локацию.',
      severity: 'warn',
    }
  }
  if (httpSt >= 300 && httpSt < 400) {
    return {
      shortLabel: `редирект ${httpSt}`,
      heading: `Отклонен HTTP ${httpSt} редирект`,
      body: `Тестовый URL вернул перенаправление HTTP ${httpSt}. VALTIS отклоняет редиректы для защиты от подмены ответов провайдером.`,
      severity: 'warn',
    }
  }
  if (httpSt >= 400 || reason.startsWith('http_')) {
    const codeNum = httpSt || Number.parseInt(reason.replace('http_', ''), 10) || 0
    return {
      shortLabel: codeNum ? `HTTP ${codeNum}` : 'ошибка HTTP',
      heading: `Тестовый URL вернул HTTP ${codeNum || 'ошибку'}`,
      body: `VPN-туннель дошел до сайта проверки, но сам сайт вернул HTTP ${codeNum || 'ошибку'}. Проверьте путь (например /204) или доступность Worker.`,
      severity: 'warn',
    }
  }
  if (reason.includes('refused')) {
    return {
      shortLabel: 'отказ',
      heading: 'Сервер отклонил подключение (refused)',
      body: 'Удаленный узел отклонил TCP/прокси соединение. Возможно, сервер перезагружается или порт закрыт.',
      severity: 'hard',
    }
  }
  if (reason.includes('tls_handshake_fail')) {
    return {
      shortLabel: 'TLS',
      heading: 'Ошибка TLS / REALITY рукопожатия',
      body: 'Не удалось завершить шифрованное рукопожатие с сервером или тестовым HTTPS-сайтом.',
      severity: 'hard',
    }
  }
  if (reason.includes('config_invalid') || reason.includes('unsupported_transport')) {
    return {
      shortLabel: 'конфиг',
      heading: 'Ошибка конфигурации профиля',
      body: `Профиль содержит некорректные или неподдерживаемые параметры (${result?.healthReason || 'config_invalid'}).`,
      severity: 'hard',
    }
  }
  if (reason.includes('reset_by_dpi')) {
    return {
      shortLabel: 'сброс ТСПУ',
      heading: 'Соединение сброшено (TCP RST / ТСПУ)',
      body: 'Пакеты были принудительно сброшены по пути до узла. Попробуйте локацию с XHTTP/REALITY или включите Защиту ТСПУ.',
      severity: 'warn',
    }
  }
  if (reason.includes('eof_closed')) {
    return {
      shortLabel: 'обрыв',
      heading: 'Соединение оборвано до ответа (EOF)',
      body: 'Удаленная сторона закрыла соединение до завершения проверки. Повторите замер или попробуйте подключиться напрямую.',
      severity: 'warn',
    }
  }
  const isAvail = Boolean(result?.availabilityOnly)
  if (reason && reason !== 'timeout' && reason !== 'proxy unreachable' && reason !== 'proxy_unreachable') {
    return {
      shortLabel: reason.slice(0, 14),
      heading: `Ошибка проверки (${reason})`,
      body:
        `Проверка завершилась с техническим кодом: ${reason}.\n\n` +
        'Локация может работать при прямом подключении; проверьте режим пинга или откройте диагностику слоев.',
      severity: 'warn',
    }
  }
  return {
    shortLabel: isAvail ? 'не ответил' : 'таймаут',
    heading: isAvail ? 'Нет ответа за 3.5с (таймаут проверки)' : 'Таймаут замера (не значит, что не работает)',
    body:
      'Не удалось получить ответ за отведенное время.\n\n' +
      'Важно: таймаут замера НЕ гарантирует, что локация не работает. Такое бывает при активном другом VPN, смене Wi-Fi/LTE или фильтрации тестового адреса.' +
      (result?.lastGoodLatencyMs ? `\n\nПоследний успешный пинг этой локации: ${result.lastGoodLatencyMs}ms.` : '') +
      (result?.externalTunActive ? '\n\nОбнаружен активный маршрут внешнего VPN/TUN.' : ''),
    severity: 'warn',
  }
}

function formatTimestamp(tsUnixMs?: number): string {
  if (!tsUnixMs || tsUnixMs <= 0) return ''
  try {
    return new Date(tsUnixMs).toLocaleTimeString('ru-RU', {
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    })
  } catch {
    return ''
  }
}

function buildProbeTooltip(
  result: ProbeResult | undefined,
  methodLabel: string,
  isStale: boolean,
  isLoopback: boolean,
  isSuspicious: boolean,
  protoFallbackWarn: boolean,
  code: string,
  failInfo: ReturnType<typeof describeFailure>,
  hideIp: boolean,
): string {
  if (!result) {
    return 'Нажмите для полной диагностики слоев (TCP, TLS, Protocol)'
  }
  const lines: string[] = []
  const target = hideIp ? 'IP скрыт' : result.target || 'сервер'
  const isOK =
    result.latencyMs >= 0 &&
    (result.quickStatus === QuickStatus.QuickStatusOK ||
      result.quickStatus === QuickStatus.QuickStatusDegraded ||
      result.protocolWorking)

  if (isOK) {
    const epPart = result.endpointLabel ? ` · ${formatCompactEndpoint(result)}` : ''
    const exitPart = !hideIp && result.exitIp ? ` · Exit IP: ${result.exitIp}` : ''
    const obPart = result.outboundUsed ? ` · ${result.outboundUsed}` : ''
    lines.push(`Метод: ${methodLabel}${epPart}${exitPart}${obPart} -> ${target}`)
    if (result.availabilityOnly) {
      lines.push(
        `Доступность подтверждена (ответ за ${formatLatencyText(result)})${result.lastGoodLatencyMs ? ` · прошлый пинг ${result.lastGoodLatencyMs}ms` : ''}`,
      )
    } else if (result.rawProbes && result.rawProbes.length >= 2) {
      lines.push(
        `Пробы (${result.rawProbes.length}): [${result.rawProbes.map((p) => `${p}ms`).join(', ')}] · медиана ${formatLatencyText(result)} · jitter +/-${result.jitterMs || 0}ms`,
      )
    } else {
      lines.push(`Задержка отклика: ${formatLatencyText(result)}`)
    }
    const detailBits: string[] = []
    if (result.connectMs && result.connectMs > 0 && result.connectionReused) {
      detailBits.push(`подключение: ${result.connectMs}ms`)
      detailBits.push('сокет: keep-alive (прогрет)')
    } else if (result.responseKind && result.responseKind.endsWith('_cold')) {
      detailBits.push('сокет: новый (cold)')
    }
    if (result.httpStatus && result.httpStatus > 0) {
      detailBits.push(`HTTP ${result.httpStatus}`)
    }
    if (detailBits.length > 0) {
      lines.push(detailBits.join(' · '))
    }
    if (result.quickMode === 'tcp_only') {
      lines.push('Внимание: проверен только открытый TCP-порт, авторизация VPN не проверялась.')
    }
  } else if (result.tcpFallbackOk) {
    lines.push(`TCP-порт отвечает, но VPN-пинг не прошел (${methodLabel})`)
    if (result.healthReason) lines.push(`Причина: ${result.healthReason}`)
  } else if (result.quickStatus === QuickStatus.QuickStatusUnknown) {
    lines.push('Проверка отменена. Нажмите для повторного запуска.')
  } else {
    lines.push(`${failInfo.heading} (${methodLabel})`)
    if (result.httpStatus) lines.push(`HTTP статус: ${result.httpStatus}`)
    if (result.healthReason) lines.push(`Код: ${result.healthReason}`)
    if (result.lastGoodLatencyMs && result.lastGoodLatencyMs > 0) {
      lines.push(`Последний удачный пинг: ${result.lastGoodLatencyMs}ms`)
    }
  }

  const cacheText = result.fromCache ? 'кэш' : 'свежий'
  const tsText = formatTimestamp(result.timestampUnixMs)
  lines.push(`Источник: ${cacheText}${tsText ? ` · ${tsText}` : ''}`)
  if (result.externalTunActive) {
    lines.push('Внимание: обнаружен активный маршрут внешнего VPN/TUN.')
  } else if (result.ownVpnActive) {
    lines.push('Измерено при подключенном VALTIS VPN.')
  }
  if (result.spikeDetected) {
    lines.push(`Скачок пинга: ${result.spikeReason || `+${result.spikeDeltaMs || 0}ms`}`)
  }
  if (isStale) {
    lines.push('Замер старше 30 минут. Нажмите кнопку обновления рядом.')
  }
  if (protoFallbackWarn) {
    lines.push(`Внимание: ${code} не отвечает, доступен только TCP.`)
  }
  if (isLoopback) lines.push('Локальный адрес 127.0.0.1 (loopback).')
  if (isSuspicious) lines.push('Внимание: подозрительно быстрый TCP SYN-ACK (<2ms) на внешний IP.')
  return lines.join('\n')
}

const LatencyBars: React.FC<{ latencyMs: number }> = ({ latencyMs }) => {
  const level = latencyMs < 85 ? 4 : latencyMs < 170 ? 3 : latencyMs < 320 ? 2 : 1
  const activeColor =
    level >= 4 ? '#22C55E' : level === 3 ? '#34D399' : level === 2 ? '#F59E0B' : '#EF4444'
  const heights = [4, 7, 10, 13]
  return (
    <svg
      width="16"
      height="14"
      viewBox="0 0 16 14"
      className="shrink-0"
      aria-label={`Уровень задержки ${level} из 4`}
    >
      {heights.map((h, i) => (
        <rect
          key={i}
          x={i * 4}
          y={14 - h}
          width="2.6"
          height={h}
          rx="0.8"
          fill={i < level ? activeColor : '#2B313B'}
        />
      ))}
    </svg>
  )
}

function qualityTier(latencyMs: number): { label: string; cls: string } {
  if (latencyMs < 85) {
    return { label: 'Отлично', cls: 'bg-[#22C55E]/15 border-[#22C55E]/35 text-[#4ADE80]' }
  }
  if (latencyMs < 190) {
    return { label: 'Норм', cls: 'bg-[#00FFFF]/10 border-[#00FFFF]/30 text-[#67E8F9]' }
  }
  if (latencyMs < 380) {
    return { label: 'Средне', cls: 'bg-[#F59E0B]/15 border-[#F59E0B]/35 text-[#FBBF24]' }
  }
  return { label: 'Медленно', cls: 'bg-[#EF4444]/15 border-[#EF4444]/35 text-[#FCA5A5]' }
}

export const PingTest: React.FC<PingTestProps> = ({
  result,
  protocol,
  displayStyle = 'exact_source',
  errorStyle = 'question',
  hideIp = false,
  disableRefresh = false,
  quickRunning,
  refreshing,
  nowMs,
  fullProgress,
  onClick,
  onRefresh,
}) => {
  const liveResult = result && result.cacheSource !== CacheSource.CacheSourceBench ? result : undefined
  const code = shortProtocolCode(liveResult?.protocol || protocol)
  const isFullActive = Boolean(fullProgress?.active)
  const isSkeletonLoading = Boolean(refreshing || (quickRunning && !liveResult))
  const style: PingDisplayStyle = (
    ['exact_source', 'signal_ms', 'quality_ms', 'detailed', 'minimal', 'availability'].includes(displayStyle)
      ? displayStyle
      : 'exact_source'
  ) as PingDisplayStyle

  if (isSkeletonLoading && !isFullActive) {
    return (
      <Tooltip content="Выполняется свежая проверка задержки..." side="left">
        <button
          type="button"
          aria-label="Выполняется проверка задержки"
          aria-busy="true"
          onClick={(e) => {
            e.stopPropagation()
            onClick()
          }}
          className="inline-flex items-center gap-1.5 px-2 py-1 rounded-md bg-[#141414] border border-[#262626] text-[#8A8A8A] text-[11px] font-mono shrink-0 min-w-[96px] justify-center"
        >
          <Loader2 className="w-3 h-3 animate-spin text-[#00FFFF]" strokeWidth={1.5} />
          <span className="w-12 h-2.5 rounded vt-skeleton" />
        </button>
      </Tooltip>
    )
  }

  if (isFullActive) {
    return (
      <Tooltip
        content={`Диагностика слоев: ${(fullProgress?.step || 0) + 1}/${fullProgress?.totalSteps || 4} (${fullProgress?.currentLayer || 'TCP'})`}
        side="left"
      >
        <button
          type="button"
          aria-label="Идет диагностика локации"
          aria-busy="true"
          onClick={(e) => {
            e.stopPropagation()
            onClick()
          }}
          className="inline-flex items-center gap-1.5 px-2 py-1 rounded-md bg-[#141414] border border-[#00FFFF]/40 text-[#00FFFF] text-[11px] font-mono shrink-0"
        >
          <Loader2 className="w-3 h-3 animate-spin" strokeWidth={1.5} />
          <span>проверка...</span>
        </button>
      </Tooltip>
    )
  }

  const refNow = nowMs || Date.now()
  const isStale = Boolean(
    liveResult && liveResult.timestampUnixMs > 0 && refNow - liveResult.timestampUnixMs > STALE_AFTER_MS,
  )
  const isLoopback = liveResult?.hostKind === HostKind.HostKindLoopback
  const isSuspicious = Boolean(liveResult?.suspicious)
  const protoFallbackWarn = Boolean(liveResult?.protocolTested && liveResult.locationAlive && !liveResult.protocolWorking)
  const methodLabel = resolveMethodLabel(liveResult, protocol)

  const isOK = Boolean(
    liveResult &&
      liveResult.latencyMs >= 0 &&
      (liveResult.protocolTested
        ? liveResult.protocolWorking
        : liveResult.quickStatus === QuickStatus.QuickStatusOK || liveResult.quickStatus === QuickStatus.QuickStatusDegraded),
  )
  const isFailed = Boolean(
    liveResult &&
      !isOK &&
      (liveResult.quickStatus === QuickStatus.QuickStatusTimeout ||
        liveResult.quickStatus === QuickStatus.QuickStatusError ||
        (liveResult.protocolTested && !liveResult.protocolWorking)),
  )
  const isUnknown = liveResult?.quickStatus === QuickStatus.QuickStatusUnknown
  const isTCPOnlyOK = Boolean(isOK && liveResult?.quickMode === 'tcp_only')
  const isTCPDegraded = Boolean(liveResult?.tcpFallbackOk && !isOK)
  const isAvailOnly = Boolean(liveResult?.availabilityOnly)
  const isSlow = Boolean(isOK && !isAvailOnly && (liveResult?.slow || (liveResult && liveResult.latencyMs >= 1000)))
  const compactSource = formatCompactEndpoint(liveResult)
  const failInfo = describeFailure(liveResult)
  const isHardDead = Boolean(isFailed && !isTCPDegraded && failInfo.severity === 'hard')
  const isPolicyBlock = Boolean(isFailed && !isTCPDegraded && failInfo.severity === 'policy')

  const hasActiveSpike = Boolean(isOK && !isAvailOnly && liveResult?.spikeDetected && !liveResult?.spikeRecovered)
  const hasSmoothedSpike = Boolean(isOK && !isAvailOnly && liveResult?.spikeDetected && liveResult?.spikeRecovered)
  const spikeInfoBody = liveResult?.spikeDetected
    ? `${liveResult.spikeReason || 'Зафиксирован резкий скачок задержки.'}\n\n` +
      (liveResult.spikePrevMs ? `Прошлый базовый пинг: ${liveResult.spikePrevMs}ms\n` : '') +
      (liveResult.spikePeakMs ? `Пик скачка: ${liveResult.spikePeakMs}ms\n` : '') +
      `Итоговый пинг: ${formatLatencyText(liveResult)}\n` +
      `Автоперепроверка: ${liveResult.spikeRechecked ? (liveResult.spikeRecovered ? 'выполнена (разовый скачок сглажен)' : 'выполнена (скачок подтвержден)') : 'отключена (режим «Только помечать»)'}\n\n` +
      'Настроить реакцию на скачки и пороги (+мс / множитель) можно в Настройки -> Пинг и пробы.'
    : ''

  const latencyColor = isOK
    ? isTCPOnlyOK
      ? 'text-[#94A3B8]'
      : isAvailOnly
        ? 'text-[#22C55E]'
        : liveResult!.latencyMs > 300
          ? 'text-[#EF4444]'
          : liveResult!.latencyMs < 100
            ? 'text-[#22C55E]'
            : 'text-[#F59E0B]'
    : isTCPDegraded
      ? 'text-[#F59E0B]'
      : isPolicyBlock
        ? 'text-[#94A3B8]'
        : isHardDead
          ? 'text-[#EF4444]'
          : isFailed
            ? 'text-[#F59E0B]'
            : 'text-[#5A5A5A]'

  const healthDotColor = !liveResult
    ? 'bg-[#262626]'
    : isTCPOnlyOK
      ? 'bg-[#64748B]'
      : isTCPDegraded
        ? 'bg-[#F59E0B]'
        : isPolicyBlock
          ? 'bg-[#64748B]'
          : isHardDead
            ? 'bg-[#EF4444]'
            : isFailed
              ? 'bg-[#F59E0B]'
              : isAvailOnly || liveResult.latencyMs < 100
                ? 'bg-[#22C55E]'
                : liveResult.latencyMs <= 300
                  ? 'bg-[#F59E0B]'
                  : 'bg-[#EF4444]'

  const tooltip = buildProbeTooltip(
    liveResult,
    methodLabel,
    isStale,
    isLoopback,
    isSuspicious,
    protoFallbackWarn,
    code,
    failInfo,
    hideIp,
  )
  const useQuestionBadge = errorStyle !== 'na'
  const effectiveTooltip =
    (isFailed || isTCPDegraded) && onRefresh && !disableRefresh
      ? `${tooltip}\n\nНажмите на «${useQuestionBadge && !isHardDead ? '?' : 'Н/Д'}», чтобы перепроверить пинг этой локации сейчас, или на (i) для подробной причины.`
      : tooltip

  const renderMainOK = () => {
    const r = liveResult!
    if (isAvailOnly || style === 'availability') {
      if (isTCPOnlyOK) {
        return (
          <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-slate-500/15 border border-slate-400/30 text-[10px] text-slate-300">
            Порт ОК
          </span>
        )
      }
      if (isSlow && !isAvailOnly) {
        return (
          <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-[#F59E0B]/15 border border-[#F59E0B]/35 text-[10px] text-[#FBBF24]">
            Медленно
          </span>
        )
      }
      return (
        <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-[#22C55E]/15 border border-[#22C55E]/35 text-[10px] text-[#4ADE80]">
          Работает
        </span>
      )
    }

    switch (style) {
      case 'signal_ms':
        return (
          <span className="inline-flex items-center gap-1.5">
            <LatencyBars latencyMs={r.latencyMs} />
            <span>{formatLatencyText(r)}</span>
          </span>
        )
      case 'quality_ms': {
        const tier = qualityTier(r.latencyMs)
        return (
          <span className="inline-flex items-center gap-1.5">
            <span className={`px-1.5 py-0.5 rounded border text-[9px] font-sans font-semibold ${tier.cls}`}>
              {isTCPOnlyOK ? 'Порт' : tier.label}
            </span>
            <span>{formatLatencyText(r)}</span>
          </span>
        )
      }
      case 'detailed': {
        const hasRealJitter = Boolean(r.rawProbes && r.rawProbes.length >= 2 && (r.jitterMs || 0) > 0)
        const connTag = r.connectionReused ? 'warm' : r.responseKind?.endsWith('_cold') ? 'cold' : ''
        return (
          <span className="inline-flex items-center gap-1">
            <span>{formatLatencyText(r)}</span>
            {hasRealJitter && <span className="text-[10px] font-normal text-[#94A3B8]">±{r.jitterMs}</span>}
            {(r.httpStatus || 0) > 0 && (
              <span className="text-[9px] px-1 py-0.5 rounded bg-white/[0.05] border border-white/10 text-[#94A3B8]">
                {r.httpStatus}
              </span>
            )}
            {connTag && (
              <span className="text-[9px] text-[#64748B] font-normal">{connTag}</span>
            )}
            {r.cloudflareColo && (
              <span className="text-[9px] text-[#38BDF8] font-normal">{r.cloudflareColo}</span>
            )}
          </span>
        )
      }
      case 'minimal':
        return <span>{formatLatencyText(r)}</span>
      default: // exact_source
        return (
          <>
            {formatLatencyText(r)}{' '}
            {isSlow && <span className="text-[10px] text-[#F59E0B]">(slow) </span>}
            <span className="text-[10px] font-normal text-[#8A8A8A]">
              ({compactSource || methodLabel})
            </span>
          </>
        )
    }
  }

  return (
    <div className="inline-flex items-center gap-1.5 shrink-0">
      <Tooltip content={effectiveTooltip} side="left">
        <button
          type="button"
          aria-label={`Задержка и диагностика (${methodLabel})`}
          onClick={(e) => {
            e.stopPropagation()
            // Per user preference (2A): clicking '?' on an unmeasured/errored location triggers fast single re-ping;
            // info button (i) next to it or RMB -> Full Probe opens layer diagnostics.
            if ((isFailed || isTCPDegraded) && onRefresh && !disableRefresh) {
              onRefresh()
              return
            }
            onClick()
          }}
          className="inline-flex items-center gap-1.5 px-2 py-1 rounded-md bg-transparent hover:bg-[#1E1E1E] border border-transparent hover:border-[#262626] transition-all duration-200 text-[11px] font-mono tabular-nums"
        >
          <span className={`font-medium transition-opacity duration-200 ${latencyColor}`}>
            {isOK ? (
              renderMainOK()
            ) : isTCPDegraded ? (
              <>
                <span className="inline-flex items-center justify-center px-1.5 py-0.2 rounded bg-[#F59E0B]/15 border border-[#F59E0B]/40 text-[#FBBF24] font-bold">
                  {useQuestionBadge ? '?' : 'TCP ОК'}
                </span>{' '}
                <span className="text-[10px] font-normal text-[#8A8A8A]">(пинг не проверен)</span>
              </>
            ) : isFailed ? (
              style === 'availability' ? (
                <span
                  className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded border text-[10px] ${
                    isHardDead
                      ? 'bg-[#EF4444]/15 border-[#EF4444]/35 text-[#FCA5A5]'
                      : isPolicyBlock
                        ? 'bg-slate-500/15 border-slate-500/35 text-slate-300'
                        : 'bg-[#F59E0B]/15 border-[#F59E0B]/35 text-[#FBBF24]'
                  }`}
                >
                  {useQuestionBadge && !isHardDead ? `? ${failInfo.shortLabel}` : failInfo.shortLabel}
                </span>
              ) : useQuestionBadge && !isHardDead ? (
                <span className="inline-flex items-center gap-1">
                  <span
                    className={`inline-flex items-center justify-center min-w-[18px] h-[18px] px-1 rounded border text-[11px] font-bold leading-none ${
                      isPolicyBlock
                        ? 'bg-slate-500/15 border-slate-400/40 text-slate-200'
                        : 'bg-[#F59E0B]/15 border-[#F59E0B]/45 text-[#FBBF24]'
                    }`}
                  >
                    ?
                  </span>
                  <span
                    className={`text-[10px] font-normal ${
                      isPolicyBlock ? 'text-[#94A3B8]' : 'text-[#F59E0B]/90'
                    }`}
                  >
                    ({failInfo.shortLabel})
                  </span>
                </span>
              ) : (
                <>
                  <span>{useQuestionBadge ? '?' : 'Н/Д'}</span>{' '}
                  <span
                    className={`text-[10px] font-normal ${
                      isHardDead ? 'text-[#EF4444]/85' : isPolicyBlock ? 'text-[#94A3B8]' : 'text-[#F59E0B]/85'
                    }`}
                  >
                    ({failInfo.shortLabel})
                  </span>
                </>
              )
            ) : isUnknown ? (
              <span className="text-[#5A5A5A]">отменено</span>
            ) : (
              <span className="text-[#5A5A5A]">--</span>
            )}
          </span>

          {hasActiveSpike && (
            <span className="inline-flex items-center gap-0.5 text-[9px] px-1.5 py-0.5 rounded bg-[#F59E0B]/15 border border-[#F59E0B]/40 text-[#FBBF24]">
              <TrendingUp className="w-2.5 h-2.5 shrink-0" strokeWidth={1.8} />
              <span>
                {liveResult?.spikeDeltaMs && liveResult.spikeDeltaMs > 0 ? `+${liveResult.spikeDeltaMs}ms` : 'скачок'}
              </span>
            </span>
          )}

          {hasSmoothedSpike && (
            <span className="inline-flex items-center gap-0.5 text-[9px] px-1.5 py-0.5 rounded bg-[#00FFFF]/10 border border-[#00FFFF]/30 text-[#67E8F9]">
              <CheckCircle2 className="w-2.5 h-2.5 shrink-0" strokeWidth={1.8} />
              <span>перепров.</span>
            </span>
          )}

          {isLoopback && (
            <span className="text-[9px] px-1 py-0.5 rounded bg-[#1E1E1E] border border-[#262626] text-[#F59E0B]">
              loopback
            </span>
          )}

          {(protoFallbackWarn || isSuspicious) && (
            <AlertTriangle className="w-3 h-3 text-[#F59E0B] shrink-0" strokeWidth={1.5} />
          )}

          {style !== 'signal_ms' && style !== 'availability' && (
            <span aria-hidden="true" className={`w-2 h-2 rounded-full shrink-0 ${healthDotColor}`} />
          )}
        </button>
      </Tooltip>

      {(isTCPDegraded || isFailed) && (
        <span onClick={(e) => e.stopPropagation()}>
          <InfoButton
            tone={isHardDead ? 'warn' : 'default'}
            heading={isTCPDegraded ? 'TCP доступен, но VPN-пинг н/д' : failInfo.heading}
            body={
              isTCPDegraded
                ? 'Сервер отвечает по TCP/TLS, но HTTP-запрос через VPN-туннель не успел вернуться. Попробуйте подключиться напрямую или перепроверить узел.'
                : failInfo.body
            }
            side="left"
          />
        </span>
      )}

      {(hasActiveSpike || hasSmoothedSpike) && (
        <span onClick={(e) => e.stopPropagation()}>
          <InfoButton
            tone={hasActiveSpike ? 'warn' : 'accent'}
            heading={hasActiveSpike ? 'Зафиксирован скачок пинга' : 'Разовый скачок пинга перепроверен'}
            body={spikeInfoBody}
            side="left"
          />
        </span>
      )}

      {isStale && !disableRefresh && (
        <Tooltip content="Обновить пинг этой локации сейчас" side="top">
          <button
            type="button"
            aria-label="Обновить пинг этой локации сейчас"
            onClick={(e) => {
              e.stopPropagation()
              if (onRefresh) {
                onRefresh()
              } else {
                onClick()
              }
            }}
            className="p-1 rounded hover:bg-[#1E1E1E] text-[#8A8A8A] hover:text-[#EDEDED] transition-colors"
          >
            <RefreshCw className="w-3 h-3" strokeWidth={1.5} />
          </button>
        </Tooltip>
      )}
    </div>
  )
}
