import React, { useEffect } from 'react'
import { AlertTriangle, CheckCircle2, Gauge, Loader2, RefreshCw, ShieldAlert, Square, TrendingUp, X, XCircle } from 'lucide-react'
import type { Profile } from '../../wailsjs/valtis-next/backend/core/models'
import type { GraphPoint, LayerResult, ProbeResult } from '../../wailsjs/valtis-next/backend/probe/models'
import { Health, LayerName } from '../../wailsjs/valtis-next/backend/probe/models'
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
        ? 'ICMP на Windows требует прав администратора (пропущен).'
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
      const kb = layer.bytesRead ? Math.round(layer.bytesRead / 1024) : 100
      const mbps = layer.throughputMbps ? layer.throughputMbps.toFixed(1) : '0.0'
      return {
        status: 'ok',
        text: `${kb}KB in ${layer.latencyMs}ms (${mbps} Mbps)`,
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

  const maxMs = Math.max(120, ...list.map((p) => p.latencyMs || 0)) * 1.15
  const stepX = list.length > 1 ? (width - padX * 2) / (list.length - 1) : 0
  const coords = list.map((p, idx) => {
    const x = list.length === 1 ? width / 2 : padX + idx * stepX
    const y = padY + (height - padY * 2) * (1 - Math.min(1, Math.max(0, (p.latencyMs || 0) / maxMs)))
    return { x, y, point: p }
  })
  const polyline = coords.map((c) => `${c.x.toFixed(1)},${c.y.toFixed(1)}`).join(' ')
  const area = `${padX},${height - padY} ${polyline} ${coords[coords.length - 1].x.toFixed(1)},${height - padY}`
  const y100 = padY + (height - padY * 2) * (1 - Math.min(1, 100 / maxMs))

  return (
    <div className="rounded-xl bg-black/50 border border-valtis-cyan/15 p-2.5 space-y-1">
      <div className="flex items-center justify-between text-[10px] font-mono text-slate-400">
        <span>График задержки (5 мин · {list.length} замеров)</span>
        <span className="text-valtis-cyan">макс {Math.round(maxMs)} ms</span>
      </div>
      <svg viewBox={`0 0 ${width} ${height}`} className="w-full h-[84px] overflow-visible">
        <defs>
          <linearGradient id="probeGraphFill" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="#00FFFF" stopOpacity="0.32" />
            <stop offset="100%" stopColor="#00FFAA" stopOpacity="0.02" />
          </linearGradient>
        </defs>
        <line x1={padX} y1={y100} x2={width - padX} y2={y100} stroke="#00FFAA" strokeOpacity="0.25" strokeDasharray="4 4" />
        {coords.length > 1 && <polygon points={area} fill="url(#probeGraphFill)" />}
        {coords.length > 1 && (
          <polyline fill="none" stroke="#00FFFF" strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" points={polyline} />
        )}
        {coords.map((c, idx) => (
          <circle key={idx} cx={c.x} cy={c.y} r={3} fill={c.point.ok ? '#00FFAA' : '#FB7185'} stroke="#050505" strokeWidth="1">
            <title>{`${c.point.latencyMs}ms (${c.point.layer}) · ${c.point.ok ? 'OK' : 'FAIL'}`}</title>
          </circle>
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
              {stripFlagEmojis(profile.name)} · <span className="font-mono text-slate-400">{profile.address}</span>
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
              <span>ICMP пропущен (требует прав администратора). TCP, TLS и Protocol работают напрямую.</span>
            </div>
          )}

          {protoFallbackWarn && (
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
              Success (last 10): <strong className="text-valtis-cyan">{result?.protocolTested ? `${Math.round(result.successRatePct)}%` : '--'}</strong>
            </div>
          </div>

          {/* 5-minute latency graph */}
          <LatencyHistoryGraph points={result?.history} />
        </div>
      </div>
    </div>
  )
}
