import React, { useCallback, useEffect, useState } from 'react'
import { Activity, Archive, CheckCircle2, Copy, FileDown, Gauge, Loader2, Stethoscope, XCircle } from 'lucide-react'
import {
  ExportDiagnosticsZip,
  GetHealthDashboard,
  RunConnectionDiagnostics,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { DashboardSnapshot, DiagReport } from '../../wailsjs/valtis-next/backend/diagnostics/models'
import { copyWithToast } from '../utils/clipboard'
import { SpeedTestModal } from './SpeedTestModal'

export const DiagnosticsTab: React.FC = () => {
  const [dash, setDash] = useState<DashboardSnapshot | null>(null)
  const [report, setReport] = useState<DiagReport | null>(null)
  const [diagBusy, setDiagBusy] = useState(false)
  const [zipBusy, setZipBusy] = useState(false)
  const [speedOpen, setSpeedOpen] = useState(false)
  const [zipPath, setZipPath] = useState('')
  const [err, setErr] = useState('')

  const loadDash = useCallback(async () => {
    try {
      setDash(await GetHealthDashboard())
    } catch {}
  }, [])

  useEffect(() => {
    void loadDash()
  }, [loadDash])

  const handleRunDiag = async () => {
    setDiagBusy(true)
    setErr('')
    try {
      const rep = await RunConnectionDiagnostics()
      setReport(rep)
      await loadDash()
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setDiagBusy(false)
    }
  }

  const handleExportZip = async () => {
    if (zipBusy) return
    setZipBusy(true)
    setErr('')
    try {
      const p = await ExportDiagnosticsZip()
      setZipPath(p)
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setZipBusy(false)
    }
  }

  const pts = dash?.history24h || []
  const maxMs = Math.max(100, ...pts.map((p) => p.latencyMs || 0)) * 1.15
  const w = 520
  const h = 100
  const poly = pts
    .map((p, i) => {
      const x = pts.length === 1 ? w / 2 : 8 + (i * (w - 16)) / (pts.length - 1)
      const y = 10 + (h - 20) * (1 - Math.min(1, Math.max(0, (p.latencyMs || 0) / maxMs)))
      return `${x.toFixed(1)},${y.toFixed(1)}`
    })
    .join(' ')

  return (
    <div className="space-y-4 text-xs">
      {/* 24h Health Dashboard */}
      <section className="vt-panel rounded-xl p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm font-semibold text-valtis-cyan">
            <Activity className="w-4 h-4" />
            <span>Health Dashboard (24ч статистика)</span>
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => setSpeedOpen(true)}
              className="flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-valtis-mint/15 hover:bg-valtis-mint/25 border border-valtis-mint/40 text-valtis-mint font-semibold"
            >
              <Gauge className="w-3.5 h-3.5" />
              <span>Speed Test</span>
            </button>
            <button
              type="button"
              disabled={diagBusy}
              onClick={() => void handleRunDiag()}
              className="vt-btn vt-btn-accent-soft px-3 py-1.5"
            >
              {diagBusy ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Stethoscope className="w-3.5 h-3.5" />}
              <span>{diagBusy ? 'Диагностика...' : 'Диагностика'}</span>
            </button>
            <button
              type="button"
              disabled={zipBusy}
              onClick={() => void handleExportZip()}
              className="flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-white/5 hover:bg-valtis-mint/15 border border-white/10 text-valtis-mint font-medium disabled:opacity-45"
            >
              {zipBusy ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <FileDown className="w-3.5 h-3.5" />}
              <span>{zipBusy ? 'Экспорт...' : 'Экспорт логов (.zip)'}</span>
            </button>
          </div>
        </div>

        <div className="grid grid-cols-2 md:grid-cols-4 gap-2.5 font-mono">
          <div className="rounded-xl bg-black/50 border border-white/10 p-3">
            <div className="text-[10px] text-slate-400">Uptime (24ч)</div>
            <div className="text-lg font-bold text-valtis-mint mt-0.5">{dash ? `${dash.uptimePct.toFixed(1)}%` : '--'}</div>
          </div>
          <div className="rounded-xl bg-black/50 border border-white/10 p-3">
            <div className="text-[10px] text-slate-400">Средняя задержка</div>
            <div className="text-lg font-bold text-valtis-cyan mt-0.5">{dash && dash.avgLatencyMs > 0 ? `${dash.avgLatencyMs} ms` : '--'}</div>
          </div>
          <div className="rounded-xl bg-black/50 border border-white/10 p-3">
            <div className="text-[10px] text-slate-400">Средняя скорость</div>
            <div className="text-lg font-bold text-white mt-0.5">{dash && dash.avgSpeedMbps > 0 ? `${dash.avgSpeedMbps.toFixed(1)} Mbps` : '--'}</div>
          </div>
          <div className="rounded-xl bg-black/50 border border-white/10 p-3">
            <div className="text-[10px] text-slate-400">Авто-переключений</div>
            <div className="text-lg font-bold text-amber-300 mt-0.5">{dash ? dash.switchCount : 0}</div>
          </div>
        </div>

        <div className="rounded-xl bg-black/50 border border-valtis-cyan/15 p-3">
          <div className="flex items-center justify-between text-[10px] font-mono text-slate-400 mb-1">
            <span>Latency 24ч ({pts.length} замеров)</span>
            <span className="text-valtis-cyan">макс {Math.round(maxMs)} ms</span>
          </div>
          {pts.length < 2 ? (
            <div className="h-[88px] flex items-center justify-center font-mono text-[11px] text-[#8A8A8A]">
              Статистика появится после первого подключения и выполнения проб
            </div>
          ) : (
            <svg viewBox={`0 0 ${w} ${h}`} className="w-full h-[88px]">
              <polyline fill="none" stroke="#00FFFF" strokeWidth="2" strokeLinejoin="round" points={poly} />
            </svg>
          )}
        </div>

        {zipPath && (
          <div className="p-2.5 rounded-xl bg-valtis-mint/10 border border-valtis-mint/35 font-mono text-[11px] text-valtis-mint flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 min-w-0">
              <Archive className="w-4 h-4 shrink-0" />
              <span className="select-text break-all">Архив без секретов сохранен: {zipPath}</span>
            </div>
            <button
              type="button"
              onClick={() => void copyWithToast(zipPath, 'путь к ZIP-архиву')}
              className="shrink-0 inline-flex items-center gap-1 px-2 py-1 rounded bg-black/35 border border-valtis-mint/30 hover:bg-valtis-mint/20 text-[10px]"
            >
              <Copy className="w-3 h-3" />
              <span>Копировать</span>
            </button>
          </div>
        )}
        {err && <div className="p-2 rounded-xl bg-rose-500/10 border border-rose-500/35 font-mono text-[11px] text-rose-300">{err}</div>}
      </section>

      {diagBusy && (
        <section
          aria-busy="true"
          className="vt-panel rounded-xl p-4 space-y-2 text-xs font-mono text-[#00FFFF]"
        >
          <div className="flex items-center gap-2">
            <Loader2 className="w-3.5 h-3.5 animate-spin" strokeWidth={1.6} />
            <span>Выполняется диагностика: DNS... TCP... TLS... Proxy...</span>
          </div>
          <div className="w-full h-1 rounded bg-[#262626] overflow-hidden">
            <div className="h-full w-2/3 vt-skeleton" />
          </div>
        </section>
      )}

      {/* Connection Diagnostics Report */}
      {report && (
        <section className="vt-panel rounded-xl p-4 space-y-3">
          <div className="text-sm font-semibold text-valtis-mint">Отчет диагностики соединения</div>
          <div className="p-2.5 rounded-xl bg-black/60 border border-valtis-cyan/25 font-mono text-[11px] text-white">
            {report.summary}
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 gap-2 font-mono text-[11px]">
            {(report.steps || []).map((st, idx) => (
              <div
                key={idx}
                className={`p-2.5 rounded-xl border flex items-center justify-between gap-2 ${
                  st.ok ? 'bg-valtis-mint/5 border-valtis-mint/25' : 'bg-rose-500/10 border-rose-500/35'
                }`}
              >
                <div className="flex items-center gap-1.5 min-w-0">
                  {st.ok ? (
                    <CheckCircle2 className="w-3.5 h-3.5 text-valtis-mint shrink-0" />
                  ) : (
                    <XCircle className="w-3.5 h-3.5 text-rose-400 shrink-0" />
                  )}
                  <span className="text-white font-semibold">{st.name}</span>
                </div>
                <span className="text-slate-300 truncate">{st.detail}</span>
              </div>
            ))}
          </div>
        </section>
      )}

      <SpeedTestModal open={speedOpen} onClose={() => { setSpeedOpen(false); void loadDash() }} />
    </div>
  )
}
