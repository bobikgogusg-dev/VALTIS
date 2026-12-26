import React from 'react'
import { AlertTriangle, CheckCircle2, Loader2, RefreshCw, TrendingUp } from 'lucide-react'
import type { ProbeResult } from '../../wailsjs/valtis-next/backend/probe/models'
import { CacheSource, Health, HostKind, LayerName, QuickStatus } from '../../wailsjs/valtis-next/backend/probe/models'
import type { FullProbeProgress } from '../stores/useServersStore'
import { InfoButton } from './ui/InfoButton'
import { Tooltip } from './ui/Tooltip'

const STALE_AFTER_MS = 30 * 60_000

interface PingTestProps {
  result?: ProbeResult
  protocol: string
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
  if (result.quickStatus === QuickStatus.QuickStatusDegraded || result.latencyMs > 5000) {
    return '>5000ms'
  }
  if (result.subMs && result.latencyMs === 0) {
    return '<1ms'
  }
  if (result.latencyMs >= 0) {
    return `${result.latencyMs}ms`
  }
  return 'timeout'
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
): string {
  if (!result) {
    return 'Нажмите для полной проверки (TCP, TLS, Protocol)'
  }
  const lines: string[] = []
  const target = result.target || 'сервер'

  if (result.latencyMs >= 0 && (result.quickStatus === QuickStatus.QuickStatusOK || result.quickStatus === QuickStatus.QuickStatusDegraded || result.protocolWorking)) {
    const epPart = result.endpointLabel ? ` · endpoint: ${result.endpointLabel}` : ''
    const coloPart = result.cloudflareColo ? ` · CF POP: ${result.cloudflareColo}` : ''
    const exitPart = result.exitIp ? ` · Exit IP: ${result.exitIp}` : ''
    const obPart = result.outboundUsed ? ` · outbound: ${result.outboundUsed}` : ''
    lines.push(`Метод: ${methodLabel}${epPart}${coloPart}${exitPart}${obPart} -> ${target}`)
    if (result.availabilityOnly) {
      lines.push(`Режим «Только доступность»: узел работает (ответ за ${formatLatencyText(result)})`)
    } else if (result.rawProbes && result.rawProbes.length > 0) {
      lines.push(
        `Пробы (${result.rawProbes.length}): [${result.rawProbes.map((p) => `${p}ms`).join(', ')}] · медиана ${formatLatencyText(result)} · jitter +/-${result.jitterMs || 0}ms`,
      )
    } else {
      lines.push(`Задержка: ${formatLatencyText(result)} · jitter +/-${result.jitterMs || 0}ms`)
    }
  } else if (result.tcpFallbackOk) {
    lines.push(`Локация отвечает (живая), но не удалось замерить HTTP-пинг (${methodLabel})`)
    lines.push('Соединение с сервером установлено. Вы можете подключиться к этой локации.')
    if (result.healthReason) {
      lines.push(`Детали: ${result.healthReason}`)
    }
  } else if (result.quickStatus === QuickStatus.QuickStatusUnknown) {
    lines.push('Проверка отменена (unknown). Нажмите для повторного запуска.')
  } else {
    const reason = (result.healthReason || '').toLowerCase()
    const hardDead =
      reason.includes('refused') ||
      reason.includes('tls_handshake_fail') ||
      reason.includes('config_invalid') ||
      reason.includes('unsupported_transport') ||
      reason.includes('xray_missing')
    if (hardDead) {
      lines.push(`Локация не работает (${methodLabel} -> ${target})`)
      lines.push(`Причина: ${result.healthReason}`)
    } else {
      lines.push(`Таймаут замера пинга (${methodLabel} -> ${target})`)
      lines.push('Не удалось проверить пинг за отведённое время. Это НЕ значит, что локация не работает (часто бывает при включённом VPN или фильтрации тестового адреса).')
      if (result.healthReason) {
        lines.push(`Детали: ${result.healthReason}`)
      }
    }
  }

  const cacheText = result.fromCache ? 'cached' : 'live'
  const tsText = formatTimestamp(result.timestampUnixMs)
  lines.push(`Источник: ${cacheText}${tsText ? ` · ${tsText}` : ''}`)
  if (result.tunActive) {
    lines.push('Внимание: активен внешний TUN-адаптер (замер может отличаться от прямого канала).')
  }
  if (result.spikeDetected) {
    const spikeLine = result.spikeReason
      ? result.spikeReason
      : result.spikeRecovered
        ? `Разовый скачок пинга (${result.spikePeakMs || result.latencyMs}ms) сглажен автоперепроверкой.`
        : `Обнаружен скачок пинга (+${result.spikeDeltaMs || 0}ms, пик ${result.spikePeakMs || result.latencyMs}ms).`
    lines.push(`Скачок пинга: ${spikeLine}`)
  }

  if (result.protocolTested && result.health) {
    lines.push(`Статус: ${result.health}${result.successRatePct > 0 ? ` · успешность ${Math.round(result.successRatePct)}%` : ''}`)
  }
  if (isStale) {
    lines.push('Последний замер был более 30 мин назад. Нажмите обновить для свежего замера.')
  }
  if (protoFallbackWarn) {
    lines.push(`Внимание: ${code} не отвечает, доступен только TCP.`)
  }
  if (isLoopback) {
    lines.push('Локальный адрес 127.0.0.1 (loopback).')
  }
  if (isSuspicious) {
    lines.push('Внимание: обнаружен локальный TUN/прокси SYN-ACK (<1ms) на внешний IP.')
  }
  return lines.join('\n')
}

export const PingTest: React.FC<PingTestProps> = ({
  result,
  protocol,
  quickRunning,
  refreshing,
  nowMs,
  fullProgress,
  onClick,
  onRefresh,
}) => {
  // Never display bench-sourced results in live UI
  const liveResult = result && result.cacheSource !== CacheSource.CacheSourceBench ? result : undefined
  const code = shortProtocolCode(liveResult?.protocol || protocol)
  const isFullActive = Boolean(fullProgress?.active)
  const isSkeletonLoading = Boolean(refreshing || (quickRunning && !liveResult))

  // Skeleton loading on fresh run (never show stale cached numbers while refreshing)
  if (isSkeletonLoading && !isFullActive) {
    return (
      <Tooltip content="Выполняется свежая проверка (кэш сброшен)..." side="left">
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
        content={`Full probe: слой ${(fullProgress?.step || 0) + 1}/${fullProgress?.totalSteps || 4} (${fullProgress?.currentLayer || 'TCP'})`}
        side="left"
      >
        <button
          type="button"
          aria-label="Идет полная проверка локации"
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
  const isTimeout = Boolean(
    liveResult &&
      !isOK &&
      (liveResult.quickStatus === QuickStatus.QuickStatusTimeout ||
        liveResult.quickStatus === QuickStatus.QuickStatusError ||
        (liveResult.protocolTested && !liveResult.protocolWorking)),
  )
  const isUnknown = liveResult?.quickStatus === QuickStatus.QuickStatusUnknown

  const isTCPDegraded = Boolean(liveResult?.tcpFallbackOk && !isOK)
  const rawReason = (liveResult?.healthReason || '').toLowerCase()
  const isHardDead = Boolean(
    isTimeout &&
      !isTCPDegraded &&
      (rawReason.includes('refused') ||
        rawReason.includes('tls_handshake_fail') ||
        rawReason.includes('config_invalid') ||
        rawReason.includes('unsupported_transport') ||
        rawReason.includes('xray_missing')),
  )
  const isMeasureTimeout = Boolean(isTimeout && !isTCPDegraded && !isHardDead)
  const isAvailOnly = Boolean(liveResult?.availabilityOnly)
  const isSlow = Boolean(isOK && !isAvailOnly && (liveResult?.slow || (liveResult && liveResult.latencyMs >= 1000)))
  const cfColo = liveResult?.cloudflareColo || ''
  const compactEndpointTag = (() => {
    const raw = (liveResult?.endpointLabel || '').toLowerCase()
    if (!raw || raw === 'native') return ''
    if (raw === 'cloudflare' || raw === 'trace') return 'CF'
    if (raw === 'gstatic' || raw === 'google') return 'Google'
    if (raw === 'custom' || raw === 'worker') return 'Worker'
    return liveResult?.endpointLabel || ''
  })()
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

  const hardDeadTag = (() => {
    if (!isHardDead) return ''
    if (rawReason.includes('refused')) return 'отказ'
    if (rawReason.includes('tls_handshake_fail')) return 'TLS'
    if (rawReason.includes('config_invalid') || rawReason.includes('unsupported_transport')) return 'конфиг'
    if (rawReason.includes('xray_missing')) return 'Xray'
    return 'недоступно'
  })()

  const statusInfoHeading = isTCPDegraded
    ? 'TCP доступен, но VPN-пинг н/д'
    : isMeasureTimeout
      ? isAvailOnly
        ? 'Н/Д (недоступно за 2.0с)'
        : 'Н/Д · таймаут замера (не значит, что не работает)'
      : isHardDead
        ? 'Н/Д (локация недоступна)'
        : ''

  const statusInfoBody = isTCPDegraded
    ? 'Сервер отвечает по TCP/TLS (хост в сети), но тестовый HTTP-запрос через VPN-туннель не успел вернуться.\n\n' +
      'Это НЕ означает, что локация не работает: обычно такое бывает при включённом VPN, временной нагрузке или фильтрации тестового адреса (Cloudflare) на узле.\n\n' +
      'Попробуйте подключиться или перепроверить локацию.'
    : isMeasureTimeout
      ? 'Не удалось измерить пинг за отведённое время.\n\n' +
        'Важно: таймаут замера НЕ гарантирует, что локация не работает! При включённом VPN, смене сети (Wi-Fi/LTE) или фильтрации провайдера проверочный запрос может не дойти.\n\n' +
        'Попробуйте подключиться к локации напрямую или нажмите обновить.' +
        (liveResult?.tunActive ? '\n\nСейчас активен VPN/TUN: замер пинга может тормозиться активным туннелем.' : '')
      : isHardDead
        ? `Сервер отклонил подключение или содержит ошибку конфигурации.\n\nПричина: ${liveResult?.healthReason || 'недоступна'}`
        : ''

  // NEVER turn working green/yellow servers grey just because time passed; keep real latency health colors always clear.
  const latencyColor = isOK
    ? isAvailOnly
      ? 'text-[#22C55E]'
      : liveResult!.latencyMs > 300
        ? 'text-[#EF4444]'
        : liveResult!.latencyMs < 100
          ? 'text-[#22C55E]'
          : 'text-[#F59E0B]'
    : isTCPDegraded
      ? 'text-[#F59E0B]'
      : isMeasureTimeout
        ? 'text-[#F59E0B]'
        : isHardDead
          ? 'text-[#EF4444]'
          : 'text-[#5A5A5A]'

  const healthDotColor = !liveResult
    ? 'bg-[#262626]'
    : isTCPDegraded
      ? 'bg-[#F59E0B]'
      : isMeasureTimeout
        ? 'bg-[#F59E0B]'
        : liveResult.health === Health.HealthGreen || (isOK && liveResult.latencyMs < 100)
          ? 'bg-[#22C55E]'
          : liveResult.health === Health.HealthYellow || (isOK && liveResult.latencyMs <= 300)
            ? 'bg-[#F59E0B]'
            : isHardDead || liveResult.health === Health.HealthRed
              ? 'bg-[#EF4444]'
              : 'bg-[#5A5A5A]'

  const tooltip = buildProbeTooltip(liveResult, methodLabel, isStale, isLoopback, isSuspicious, protoFallbackWarn, code)

  const healthTooltip = !liveResult
    ? 'Проверка не выполнялась'
    : isTCPDegraded
      ? `TCP доступен · VPN-пинг н/д · ${code}`
      : isMeasureTimeout
        ? `Таймаут замера пинга (не значит, что не работает) · ${code}`
        : isHardDead
          ? `Локация не работает · ${code}`
          : `${liveResult.health === Health.HealthGreen || liveResult.latencyMs < 100 ? 'Работает · низкая задержка' : liveResult.latencyMs <= 300 ? 'Работает · средняя задержка' : 'Работает · высокая задержка'} · ${formatLatencyText(liveResult)} · ${code}`

  return (
    <div className="inline-flex items-center gap-1.5 shrink-0">
      <Tooltip content={tooltip} side="left">
        <button
          type="button"
          aria-label={`Задержка и диагностика (${methodLabel})`}
          onClick={(e) => {
            e.stopPropagation()
            onClick()
          }}
          className="inline-flex items-center gap-1.5 px-2 py-1 rounded-md bg-transparent hover:bg-[#1E1E1E] border border-transparent hover:border-[#262626] transition-all duration-200 text-[11px] font-mono tabular-nums"
        >
          <span className={`font-medium transition-opacity duration-200 ${latencyColor}`}>
            {isOK ? (
              isAvailOnly ? (
                <>
                  <span>Работает</span>{' '}
                  <span className="text-[10px] font-normal text-[#8A8A8A]">(OK)</span>
                </>
              ) : (
                <>
                  {formatLatencyText(liveResult!)}{' '}
                  {isSlow && <span className="text-[10px] text-[#F59E0B]">(slow) </span>}
                  <span className="text-[10px] font-normal text-[#8A8A8A]">
                    ({cfColo ? `CF:${cfColo}` : compactEndpointTag || methodLabel})
                  </span>
                </>
              )
            ) : isTCPDegraded ? (
              <>
                <span>TCP ОК</span>{' '}
                <span className="text-[10px] font-normal text-[#8A8A8A]">(пинг н/д)</span>
              </>
            ) : isMeasureTimeout ? (
              <>
                <span>Н/Д</span>{' '}
                <span className="text-[10px] font-normal text-[#F59E0B]/80">
                  ({isAvailOnly ? 'недоступно' : 'таймаут'})
                </span>
              </>
            ) : isHardDead ? (
              <>
                <span>Н/Д</span>{' '}
                <span className="text-[10px] font-normal text-[#EF4444]/85">
                  ({hardDeadTag === 'недоступно' ? 'недоступно' : `недоступно · ${hardDeadTag}`})
                </span>
              </>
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

          <span aria-label={healthTooltip} className={`w-2 h-2 rounded-full shrink-0 ${healthDotColor}`} />
        </button>
      </Tooltip>

      {(isTCPDegraded || isMeasureTimeout || isHardDead) && (
        <span onClick={(e) => e.stopPropagation()}>
          <InfoButton
            tone={isHardDead ? 'warn' : 'default'}
            heading={statusInfoHeading}
            body={statusInfoBody}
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

      {isStale && (
        <Tooltip content="Обновить пинг сейчас (сбросить устаревший кэш)" side="top">
          <button
            type="button"
            aria-label="Обновить пинг сейчас"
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
