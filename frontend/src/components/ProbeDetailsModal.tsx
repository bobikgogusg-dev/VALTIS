import React, { useEffect } from 'react'
import { AlertTriangle, CheckCircle2, Gauge, Loader2, RefreshCw, ShieldAlert, Square, TrendingUp, X, XCircle } from 'lucide-react'
import type { Profile } from '../../wailsjs/valtis-next/backend/core/models'
import type { GraphPoint, LayerResult, ProbeResult } from '../../wailsjs/valtis-next/backend/probe/models'
import { Health, LayerName, ProbeMode } from '../../wailsjs/valtis-next/backend/probe/models'
import type { FullProbeProgress } from '../stores/useServersStore'
import { stripFlagEmojis } from './ServerIcon'
import { InfoButton } from './ui/InfoButton'
import { Tooltip } from './ui/Tooltip'

interface ProbeDetailsModalProps {
  open: boolean
  profile: Profile | null
  result?: ProbeResult
  streamedLayers?: Partial<Record<LayerName, LayerResult>>
  fullProgress?: FullProbeProgress
  speedTesting: boolean
  hideIp?: boolean
  onReprobe: (profileId: string) => Promise<void>
  onCancel: (profileId: string) => Promise<void>
  onSpeedTest: (profileId: string) => Promise<void>
  onClose: () => void
}

// Strict streaming UX order: TCP -> TLS -> Protocol -> ICMP (bottom, instant skip on non-admin Windows)
const FULL_LAYER_ORDER: LayerName[] = [
  LayerName.LayerTCP,
  LayerName.LayerTLS,
  LayerName.LayerProtocol,
  LayerName.LayerICMP,
]

function formatLayerValue(layer: LayerResult | undefined, name: LayerName): {
  status: 'ok' | 'skip' | 'fail' | 'pending'
  text: string
  tooltip?: string
} {
  if (!layer) {
    return { status: 'pending', text: 'ожидание...' }
  }
  if (layer.skipped) {
    const isAdminSkip = name === LayerName.LayerICMP && layer.errorCode === 'access_denied'
    return {
      status: 'skip',
      text: layer.errorMsg || 'skipped',
      tooltip: isAdminSkip
        ? 'ICMP заблокирован политикой ОС или файрволом (пропущен; TCP/TLS/Protocol работают).'
        : layer.errorMsg,
    }
  }
  if (!layer.success) {
    const detail = layer.detail ? `${layer.detail} · ` : ''
    const code = layer.errorCode || 'fail'
    const msg = layer.errorMsg ? ` (${layer.errorMsg})` : ''
    return { status: 'fail', text: `${detail}${code}${msg}` }
  }

  switch (name) {
    case LayerName.LayerICMP:
      return {
        status: 'ok',
        text: `${layer.latencyMs}ms (jitter ${layer.jitterMs}ms, loss ${Math.round(layer.lossPct)}%)`,
      }
    case LayerName.LayerTCP:
      return {
        status: 'ok',
        text: `${layer.latencyMs}ms (jitter ${layer.jitterMs}ms)`,
      }
    case LayerName.LayerTLS:
      return {
        status: 'ok',
        text: `${layer.latencyMs}ms (jitter ${layer.jitterMs}ms${layer.detail ? `, ${layer.detail}` : ', SNI ok'})`,
      }
    case LayerName.LayerProtocol:
      return {
        status: 'ok',
        text: `${layer.detail || 'OK'} ${layer.latencyMs}ms${layer.jitterMs > 0 ? ` (jitter ${layer.jitterMs}ms)` : ''}`,
      }
    case LayerName.LayerData: {
      const bytes = layer.bytesRead || 0
      if (bytes <= 0) {
        return { status: 'fail', text: '0 B (пустой ответ)' }
      }
      const kb = bytes >= 1024 ? `${Math.round(bytes / 1024)}KB` : `${bytes}B`
      const mbps = layer.throughputMbps ? layer.throughputMbps.toFixed(1) : '0.0'
      return {
        status: 'ok',
        text: `${kb} in ${layer.latencyMs}ms (${mbps} Mbps)`,
      }
    }
    default:
      return { status: 'ok', text: `${layer.latencyMs}ms` }
  }
}

const LatencyHistoryGraph: React.FC<{ points?: GraphPoint[] }> = ({ points }) => {
  const list = points || []
  const width = 460
  const height = 96
  const padX = 8
  const padY = 12

  if (list.length === 0) {
    return (
      <div className="h-[96px] rounded-xl bg-black/50 border border-white/10 flex items-center justify-center text-[11px] font-mono text-slate-500">
        График задержки (последние 5 мин) появится после Full probe
      </div>
    )
  }

  const validLatencies = list.map((p) => p.latencyMs || 0).filter((v) => v >= 0)
  const actualMax = validLatencies.length > 0 ? Math.max(...validLatencies) : 0
  const axisMax = Math.max(120, actualMax) * 1.15
  const minTs = list[0]?.timestampUnixMs || 0
  const maxTs = list[list.length - 1]?.timestampUnixMs || minTs
  const tsSpan = maxTs > minTs ? maxTs - minTs : 0

  const coords = list.map((p, idx) => {
    const frac =
      list.length === 1
        ? 0.5
        : tsSpan > 0 && p.timestampUnixMs
          ? (p.timestampUnixMs - minTs) / tsSpan
          : idx / (list.length - 1)
    const x = padX + (width - padX * 2) * Math.min(1, Math.max(0, frac))
    const valid = p.ok && (p.latencyMs ?? -1) >= 0
    const y = valid
      ? padY + (height - padY * 2) * (1 - Math.min(1, Math.max(0, (p.latencyMs || 0) / axisMax)))
      : height - padY
    return { x, y, valid, point: p }
  })

  // Build contiguous valid line segments (never draw negative/failed points near 0ms!)
  const segments: string[] = []
  let curSeg: string[] = []
  for (const c of coords) {
    if (c.valid) {
      curSeg.push(`${c.x.toFixed(1)},${c.y.toFixed(1)}`)
    } else if (curSeg.length > 0) {
      if (curSeg.length > 1) segments.push(curSeg.join(' '))
      curSeg = []
    }
  }
  if (curSeg.length > 1) segments.push(curSeg.join(' '))
  const y100 = padY + (height - padY * 2) * (1 - Math.min(1, 100 / axisMax))

  return (
    <div className="rounded-xl bg-black/50 border border-valtis-cyan/15 p-2.5 space-y-1">
      <div className="flex items-center justify-between text-[10px] font-mono text-slate-400">
        <span>График задержки (5 мин · {list.length} замеров)</span>
        <span className="text-valtis-cyan">макс {actualMax > 0 ? `${Math.round(actualMax)} ms` : '--'}</span>
      </div>
      <svg viewBox={`0 0 ${width} ${height}`} className="w-full h-[84px] overflow-visible" role="img" aria-label="График задержки за последние 5 минут">
        <line x1={padX} y1={y100} x2={width - padX} y2={y100} stroke="#00FFAA" strokeOpacity="0.25" strokeDasharray="4 4" />
        {segments.map((seg, i) => (
          <polyline key={i} fill="none" stroke="#00FFFF" strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" points={seg} />
        ))}
        {coords.map((c, idx) => (
          <circle
            key={idx}
            cx={c.x}
            cy={c.y}
            r={3}
            fill={c.valid ? '#00FFAA' : '#FB7185'}
            stroke="#050505"
            strokeWidth="1"
            aria-label={`${c.valid ? `${c.point.latencyMs}ms` : 'fail'} (${c.point.layer})`}
          />
        ))}
      </svg>
    </div>
  )
}

export const ProbeDetailsModal: React.FC<ProbeDetailsModalProps> = ({
  open,
  profile,
  result,
  streamedLayers,
  fullProgress,
  speedTesting,
  hideIp = false,
  onReprobe,
  onCancel,
  onSpeedTest,
  onClose,
}) => {
  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  if (!open || !profile) return null

  const isRunning = Boolean(fullProgress?.active)

  // Merge saved result layers + live streaming layers (live takes precedence during active run)
  const layerByName = new Map<LayerName, LayerResult>()
  for (const l of result?.layers || []) {
    layerByName.set(l.layer, l)
  }
  if (streamedLayers) {
    for (const key of Object.keys(streamedLayers) as LayerName[]) {
      const val = streamedLayers[key]
      if (val) layerByName.set(key, val)
    }
  }

  const tcpLayer = layerByName.get(LayerName.LayerTCP)
  const protoLayer = layerByName.get(LayerName.LayerProtocol)
  const icmpLayer = layerByName.get(LayerName.LayerICMP)
  const dataLayer = layerByName.get(LayerName.LayerData)

  const protoFallbackWarn = Boolean(tcpLayer?.success && protoLayer && !protoLayer.success)
  const workingQuickTunnel = Boolean(result?.mode === ProbeMode.ModeQuick && result.protocolWorking && result.latencyMs > 0)
  const icmpAdminSkipped = Boolean(icmpLayer?.skipped && icmpLayer?.errorCode === 'access_denied')

  const healthBadge = !result?.protocolTested
    ? { label: isRunning ? 'ПРОВЕРКА...' : 'QUICK ONLY', cls: 'text-slate-300 border-white/15 bg-white/5', dot: 'bg-slate-400' }
    : result.health === Health.HealthGreen
      ? { label: 'GREEN', cls: 'text-valtis-mint border-valtis-mint/35 bg-valtis-mint/10', dot: 'bg-[#00FFAA]' }
      : result.health === Health.HealthYellow
        ? { label: 'YELLOW', cls: 'text-amber-300 border-amber-400/35 bg-amber-500/10', dot: 'bg-amber-400' }
        : { label: 'RED', cls: 'text-rose-300 border-rose-500/35 bg-rose-500/10', dot: 'bg-rose-500' }

  const activeStep = fullProgress?.step || 0
  const totalSteps = fullProgress?.totalSteps || 4

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Детали проверки локации"
        className="vt-panel vt-modal-enter w-full max-w-lg max-h-[calc(100vh-2rem)] flex flex-col rounded-xl overflow-hidden"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="shrink-0 px-4 py-3 border-b border-valtis-cyan/15 flex items-center justify-between gap-2 bg-black/40">
          <div className="min-w-0">
            <div className="flex items-center gap-2 text-xs font-mono text-valtis-cyan uppercase tracking-wider">
              <span>Full Probe Details</span>
              {isRunning && (
                <span className="px-1.5 py-0.5 rounded bg-valtis-cyan/15 border border-valtis-cyan/35 text-[10px]">
                  слой {Math.min(activeStep + 1, totalSteps)}/{totalSteps}
                </span>
              )}
            </div>
            <h3 className="text-sm font-semibold text-white truncate">
              {stripFlagEmojis(profile.name)}
              {!hideIp && profile.address && !profile.address.includes('скрыт') ? (
                <>
                  {' '}
                  · <span className="font-mono text-slate-400">{profile.address}</span>
                </>
              ) : (
                <>
                  {' '}
                  · <span className="font-mono text-slate-500">IP скрыт</span>
                </>
              )}
            </h3>
          </div>
          <div className="flex items-center gap-1.5 shrink-0">
            {isRunning ? (
              <button
                type="button"
                onClick={() => void onCancel(profile.id)}
                className="flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-rose-500/20 hover:bg-rose-500/30 border border-rose-500/45 text-rose-200 text-xs font-medium"
              >
                <Square className="w-3 h-3 fill-current" />
                <span>Cancel</span>
              </button>
            ) : (
              <button
                type="button"
                onClick={() => void onReprobe(profile.id)}
                className="flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-valtis-cyan/15 hover:bg-valtis-cyan/25 border border-valtis-cyan/35 text-valtis-cyan text-xs font-medium"
              >
                <RefreshCw className="w-3.5 h-3.5" />
                <span>Повторить</span>
              </button>
            )}
            <button
              type="button"
              onClick={onClose}
              className="p-1.5 rounded-lg text-slate-400 hover:text-white hover:bg-white/10"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        {/* Progress strip while streaming */}
        {isRunning && (
          <div className="px-4 py-1.5 bg-valtis-cyan/5 border-b border-valtis-cyan/15 space-y-1">
            <div className="flex items-center justify-between text-[10px] font-mono text-valtis-cyan">
              <span>Выполняется слой {Math.min(activeStep + 1, totalSteps)}/{totalSteps}: {fullProgress?.currentLayer || 'TCP'}...</span>
              <span>{Math.round((activeStep / Math.max(1, totalSteps)) * 100)}%</span>
            </div>
            <div className="w-full h-1 rounded-full bg-white/10 overflow-hidden">
              <div
                className="h-full bg-[#00FFFF] transition-all duration-200"
                style={{ width: `${Math.max(10, Math.round((activeStep / Math.max(1, totalSteps)) * 100))}%` }}
              />
            </div>
          </div>
        )}

        {/* Ping Spike & Auto-Recheck Diagnostic Banner */}
        {result?.spikeDetected && (
          <div
            className={`px-4 py-2 border-b flex items-center justify-between gap-2 text-[11px] ${
              result.spikeRecovered
                ? 'bg-[#00FFFF]/5 border-[#00FFFF]/20 text-[#67E8F9]'
                : 'bg-[#F59E0B]/10 border-[#F59E0B]/30 text-[#FBBF24]'
            }`}
          >
            <div className="flex items-center gap-2 min-w-0">
              {result.spikeRecovered ? (
                <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
              ) : (
                <TrendingUp className="w-3.5 h-3.5 shrink-0" />
              )}
              <span className="truncate">
                {result.spikeReason ||
                  (result.spikeRecovered
                    ? `Разовый скачок (${result.spikePeakMs}ms) сглажен перепроверкой`
                    : `Скачок пинга (+${result.spikeDeltaMs}ms, пик ${result.spikePeakMs}ms)`)}
              </span>
            </div>
            <InfoButton
              tone={result.spikeRecovered ? 'accent' : 'warn'}
              heading={result.spikeRecovered ? 'Скачок сглажен перепроверкой' : 'Обнаружен скачок пинга'}
              body="Скачок пинга возникает при временной нагрузке канала, переключении LTE-вышки или DPI-троттлинге. Вы можете выбрать режим реакции (перепроверять / только помечать / выкл) и порог чувствительности в Настройки -> Пинг и пробы."
              side="bottom"
            />
          </div>
        )}

        {/* Body */}
        <div className="p-4 space-y-3 text-xs overflow-y-auto flex-1">
          {/* Warning banners */}
          {icmpAdminSkipped && (
            <div className="rounded-xl border border-amber-400/35 bg-amber-500/10 px-3 py-2 text-[11px] text-amber-200 flex items-center gap-2">
              <AlertTriangle className="w-4 h-4 shrink-0 text-amber-300" />
              <span>ICMP пропущен (заблокирован ОС или файрволом). TCP, TLS и Protocol работают напрямую.</span>
            </div>
          )}

          {protoFallbackWarn && workingQuickTunnel && (
            <div className="rounded-xl border border-[#00FFFF]/30 bg-[#00FFFF]/8 px-3 py-2 text-[11px] text-[#CFFAFE] flex items-center gap-2">
              <CheckCircle2 className="w-4 h-4 shrink-0 text-[#00FFFF]" />
              <span>
                Прямой диагностический TLS/Handshake отклонен (норма для REALITY / XHTTP), но сам VPN-туннель работает через URLTest ({result?.latencyMs}ms).
              </span>
            </div>
          )}

          {protoFallbackWarn && !workingQuickTunnel && (
            <div className="rounded-xl border border-rose-500/35 bg-rose-500/10 px-3 py-2 text-[11px] text-rose-200 flex items-center gap-2">
              <ShieldAlert className="w-4 h-4 shrink-0 text-rose-400" />
              <span>{profile.protocol.toUpperCase()} не работает, доступен только TCP. Локация не может быть GREEN.</span>
            </div>
          )}

          {/* Streaming Layer Breakdown: TCP -> TLS -> Protocol -> ICMP */}
          <div className="rounded-xl bg-black/55 border border-valtis-cyan/15 divide-y divide-white/5 font-mono text-[11px]">
            {FULL_LAYER_ORDER.map((layerName) => {
              const lr = layerByName.get(layerName)
              const isCurrentSpinning = isRunning && !lr && fullProgress?.currentLayer === layerName
              const isSkeleton = isRunning && !lr && !isCurrentSpinning
              const fmt = formatLayerValue(lr, layerName)
              return (
                <Tooltip key={layerName} content={fmt.tooltip} side="top">
                  <div className="px-3 py-2.5 flex items-center justify-between gap-3 min-h-[38px] transition-all duration-200">
                    <span className="text-slate-400 w-20 shrink-0">{layerName}:</span>
                    <div className="flex items-center gap-1.5 min-w-0 flex-1">
                      {isCurrentSpinning ? (
                        <>
                          <Loader2 className="w-3.5 h-3.5 text-valtis-cyan animate-spin shrink-0" />
                          <span className="text-valtis-cyan">проверка...</span>
                        </>
                      ) : isSkeleton ? (
                        <div className="h-3 w-36 rounded vt-skeleton" />
                      ) : (
                        <>
                          {fmt.status === 'ok' && <CheckCircle2 className="w-3.5 h-3.5 text-valtis-mint shrink-0" />}
                          {fmt.status === 'skip' && <AlertTriangle className="w-3.5 h-3.5 text-amber-300 shrink-0" />}
                          {fmt.status === 'fail' && <XCircle className="w-3.5 h-3.5 text-rose-400 shrink-0" />}
                          <span
                            className={`truncate transition-opacity duration-200 ${
                              fmt.status === 'ok'
                                ? 'text-slate-100'
                                : fmt.status === 'skip'
                                  ? 'text-amber-200'
                                  : fmt.status === 'fail'
                                    ? 'text-rose-300'
                                    : 'text-slate-500'
                            }`}
                          >
                            {fmt.text}
                          </span>
                        </>
                      )}
                    </div>
                  </div>
                </Tooltip>
              )
            })}
          </div>

          {/* Explicit on-demand Speed Test card (NEVER runs automatically!) */}
          <div className="rounded-xl bg-black/50 border border-white/10 px-3 py-2.5 flex items-center justify-between gap-3">
            <div className="min-w-0">
              <div className="flex items-center gap-1.5 text-[11px] font-semibold text-white">
                <Gauge className="w-3.5 h-3.5 text-valtis-mint" />
                <span>Speed test (100 KB)</span>
              </div>
              <div className="text-[11px] font-mono text-slate-400 truncate mt-0.5">
                {speedTesting
                  ? 'Загрузка 100 KB...'
                  : dataLayer
                    ? formatLayerValue(dataLayer, LayerName.LayerData).text
                    : 'Запускается только вручную (не тратит трафик автоматически)'}
              </div>
            </div>
            <button
              type="button"
              disabled={speedTesting}
              onClick={() => void onSpeedTest(profile.id)}
              className="vt-btn vt-btn-accent-soft shrink-0 px-3 py-1.5 text-xs"
            >
              {speedTesting ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Gauge className="w-3.5 h-3.5" />}
              <span>{speedTesting ? 'Тест...' : 'Speed test'}</span>
            </button>
          </div>

          {/* Warm Keep-Alive / HTTP Status Summary when available */}
          {result && ((result.httpStatus || 0) > 0 || (result.connectMs || 0) > 0 || result.endpointLabel) && (
            <div className="rounded-xl bg-black/45 border border-white/10 px-3 py-2 flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[10px] text-slate-300">
              {result.methodLabel && <span>Метод: <strong className="text-white">{result.methodLabel}</strong></span>}
              {result.latencyMs > 0 && <span>Отклик: <strong className="text-valtis-cyan">{result.latencyMs}ms</strong></span>}
              {(result.connectMs || 0) > 0 && <span>Подключение: <strong className="text-slate-200">{result.connectMs}ms</strong></span>}
              {(result.httpStatus || 0) > 0 && <span>HTTP: <strong className="text-emerald-300">{result.httpStatus}</strong></span>}
              {result.connectionReused && <span className="text-emerald-300">keep-alive (прогрет)</span>}
              {result.cloudflareColo && <span>POP: <strong className="text-sky-300">{result.cloudflareColo}</strong></span>}
            </div>
          )}

          {/* Health summary */}
          <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 rounded-xl bg-white/[0.03] border border-white/10">
            <div className="flex items-center gap-2">
              <span className="text-slate-400">Health:</span>
              <span className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md border font-mono text-[11px] font-semibold ${healthBadge.cls}`}>
                <span className={`w-2 h-2 rounded-full ${healthBadge.dot}`} />
                {healthBadge.label}
              </span>
              {result?.healthReason && <span className="font-mono text-[10px] text-slate-400">({result.healthReason})</span>}
            </div>
            <div className="font-mono text-[11px] text-slate-300">
              Success (last 10): <strong className="text-valtis-cyan">{result?.mode === 'full' && result?.protocolTested ? `${Math.round(result.successRatePct)}%` : '--'}</strong>
            </div>
          </div>

          {/* 5-minute latency graph */}
          <LatencyHistoryGraph points={result?.history} />
        </div>
      </div>
    </div>
  )
}
