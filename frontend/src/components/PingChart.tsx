import React, { useState } from 'react'
import { AlertTriangle } from 'lucide-react'
import type { Stats } from '../../wailsjs/valtis-next/backend/ping/models'

interface PingChartProps {
  stats: Stats | null
  loading?: boolean
}

function fmtPointTime(tsUnixMs: number): string {
  if (!tsUnixMs || tsUnixMs <= 0) return ''
  try {
    return new Date(tsUnixMs).toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' })
  } catch {
    return ''
  }
}

export const PingChart: React.FC<PingChartProps> = ({ stats, loading = false }) => {
  const [hoverIdx, setHoverIdx] = useState<number | null>(null)
  const samples = stats?.samples || []
  const okPoints = samples.filter((s) => s.ok)

  const width = 460
  const height = 100
  const padX = 8
  const padY = 12

  const maxMs = Math.max(50, ...okPoints.map((s) => s.latencyMs), stats?.p99Ms || 0)

  const coords = okPoints.map((s, idx) => {
    const x = okPoints.length <= 1 ? width / 2 : padX + (idx / (okPoints.length - 1)) * (width - padX * 2)
    const y = height - padY - (s.latencyMs / maxMs) * (height - padY * 2)
    return { x, y, sample: s }
  })

  const polyline = coords.length >= 2 ? coords.map((c) => `${c.x.toFixed(1)},${c.y.toFixed(1)}`).join(' ') : ''
  const hovered = hoverIdx !== null && coords[hoverIdx] ? coords[hoverIdx] : null

  if (loading) {
    return (
      <div className="space-y-3" aria-busy="true" aria-label="Загрузка графика задержек">
        <div className="grid grid-cols-4 gap-2">
          {[0, 1, 2, 3].map((k) => (
            <div key={k} className="rounded-lg bg-[#0A0A0A] border border-[#262626] p-2.5 space-y-1.5">
              <div className="h-2.5 w-12 mx-auto rounded vt-skeleton" />
              <div className="h-4 w-16 mx-auto rounded vt-skeleton" />
            </div>
          ))}
        </div>
        <div className="rounded-lg bg-[#0A0A0A] border border-[#262626] p-3 h-28 flex items-end gap-2">
          {[32, 54, 42, 68, 48, 62, 38, 72, 50, 44].map((hPct, i) => (
            <div key={i} className="flex-1 rounded-t vt-skeleton" style={{ height: `${hPct}%` }} />
          ))}
        </div>
      </div>
    )
  }

  return (
    <div className="space-y-3">
      {stats?.highLatencyWarning && (
        <div className="flex items-center gap-2 px-3 py-2 rounded-lg border border-[#F59E0B]/40 bg-[#F59E0B]/10 text-[#FBBF24] text-xs">
          <AlertTriangle className="w-4 h-4 shrink-0" strokeWidth={1.6} />
          <span>Высокая задержка: p95 = {stats.p95Ms.toFixed(1)} ms (&gt; 200 ms)</span>
        </div>
      )}

      <div className="grid grid-cols-4 gap-2 text-center">
        <div className="rounded-lg bg-[#0A0A0A] border border-[#262626] p-2.5">
          <div className="text-[10px] text-[#8A8A8A] uppercase">Median</div>
          <div className="text-sm font-mono font-semibold text-[#00FFFF] tabular-nums">
            {stats && stats.sampleCount > 0 ? `${stats.medianMs.toFixed(1)} ms` : '--'}
          </div>
        </div>
        <div className="rounded-lg bg-[#0A0A0A] border border-[#262626] p-2.5">
          <div className="text-[10px] text-[#8A8A8A] uppercase">P95</div>
          <div
            className={`text-sm font-mono font-semibold tabular-nums ${
              stats?.highLatencyWarning ? 'text-[#F59E0B]' : 'text-[#22C55E]'
            }`}
          >
            {stats && stats.sampleCount > 0 ? `${stats.p95Ms.toFixed(1)} ms` : '--'}
          </div>
        </div>
        <div className="rounded-lg bg-[#0A0A0A] border border-[#262626] p-2.5">
          <div className="text-[10px] text-[#8A8A8A] uppercase">P99</div>
          <div className="text-sm font-mono font-semibold text-[#EDEDED] tabular-nums">
            {stats && stats.sampleCount > 0 ? `${stats.p99Ms.toFixed(1)} ms` : '--'}
          </div>
        </div>
        <div className="rounded-lg bg-[#0A0A0A] border border-[#262626] p-2.5">
          <div className="text-[10px] text-[#8A8A8A] uppercase">100 KB Probe</div>
          <div className="text-sm font-mono font-semibold text-[#22C55E] tabular-nums">
            {stats && stats.lastThroughputMbps > 0 ? `${stats.lastThroughputMbps.toFixed(1)} Mbps` : '--'}
          </div>
        </div>
      </div>

      <div className="relative rounded-lg bg-[#0A0A0A] border border-[#262626] p-2">
        {hovered && (
          <div
            role="tooltip"
            style={{
              left: `${Math.max(12, Math.min(88, (hovered.x / width) * 100))}%`,
            }}
            className="pointer-events-none absolute top-1.5 -translate-x-1/2 z-10 px-2 py-0.5 rounded bg-[#1E1E1E] border border-[#262626] font-mono text-[11px] text-[#EDEDED] shadow-md whitespace-nowrap"
          >
            {fmtPointTime(hovered.sample.timestampUnixMs)} · {Math.round(hovered.sample.latencyMs)}ms
          </div>
        )}

        {coords.length >= 2 ? (
          <svg viewBox={`0 0 ${width} ${height}`} className="w-full h-24" onMouseLeave={() => setHoverIdx(null)}>
            <defs>
              <linearGradient id="valtisSparkGrad" x1="0" y1="0" x2="1" y2="0">
                <stop offset="0%" stopColor="#00FFFF" />
                <stop offset="100%" stopColor="#22C55E" />
              </linearGradient>
            </defs>
            <line
              x1={padX}
              y1={height / 2}
              x2={width - padX}
              y2={height / 2}
              stroke="rgba(255,255,255,0.08)"
              strokeDasharray="3 3"
            />
            <polyline
              fill="none"
              stroke="url(#valtisSparkGrad)"
              strokeWidth="2.2"
              strokeLinejoin="round"
              strokeLinecap="round"
              points={polyline}
            />
            {coords.map((pt, idx) => (
              <g key={`${pt.sample.timestampUnixMs}-${idx}`}>
                <circle
                  cx={pt.x}
                  cy={pt.y}
                  r={hoverIdx === idx ? 4.2 : 2.6}
                  fill={pt.sample.latencyMs > 200 ? '#F59E0B' : '#00FFFF'}
                  className="transition-all duration-100"
                />
                <circle
                  cx={pt.x}
                  cy={pt.y}
                  r="9"
                  fill="transparent"
                  className="cursor-pointer"
                  onMouseEnter={() => setHoverIdx(idx)}
                />
              </g>
            ))}
          </svg>
        ) : (
          <div className="h-24 flex items-center justify-center text-xs text-[#8A8A8A]">
            {okPoints.length === 1
              ? `Последний замер: ${okPoints[0].latencyMs.toFixed(1)} ms (${okPoints[0].type.toUpperCase()}). Выполните еще 1 пробу для графика.`
              : 'Замеры за последние 5 минут появятся после запуска проверки.'}
          </div>
        )}
      </div>
    </div>
  )
}
