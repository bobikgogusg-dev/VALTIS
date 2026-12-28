import React, { useCallback, useEffect, useState } from 'react'
import { ArrowDown, ArrowUp, Gauge, Loader2, Play, Square, X, Zap } from 'lucide-react'
import {
  CancelFullSpeedTest,
  GetSpeedTestHistory,
  RunFullSpeedTest,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { Result as SpeedResult } from '../../wailsjs/valtis-next/backend/speedtest/models'

interface SpeedTestModalProps {
  open: boolean
  onClose: () => void
}

function fmtDelta(val: number, unit: string, invert = false): string {
  if (val === 0) return '0'
  const sign = val > 0 ? '+' : ''
  const good = invert ? val < 0 : val > 0
  return `${sign}${val.toFixed(unit === 'ms' ? 0 : 1)} ${unit} (${good ? 'лучше' : 'хуже'})`
}

export const SpeedTestModal: React.FC<SpeedTestModalProps> = ({ open, onClose }) => {
  const [history, setHistory] = useState<SpeedResult[]>([])
  const [running, setRunning] = useState(false)
  const [err, setErr] = useState('')

  const loadHistory = useCallback(async () => {
    try {
      setHistory((await GetSpeedTestHistory()) || [])
    } catch {}
  }, [])

  const handleClose = useCallback(() => {
    if (running) {
      void CancelFullSpeedTest().catch(() => {})
      setRunning(false)
    }
    onClose()
  }, [running, onClose])

  useEffect(() => {
    if (!open) return
    void loadHistory()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') handleClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, loadHistory, handleClose])

  if (!open) return null

  const latest = history[0] || null

  const handleRun = async () => {
    setRunning(true)
    setErr('')
    try {
      await RunFullSpeedTest()
      await loadHistory()
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setRunning(false)
    }
  }

  const handleCancel = async () => {
    try {
      await CancelFullSpeedTest()
    } catch {}
    setRunning(false)
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4" onClick={handleClose}>
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Тест скорости соединения"
        className="vt-panel vt-modal-enter w-full max-w-xl max-h-[calc(100vh-2rem)] flex flex-col rounded-xl overflow-hidden"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="shrink-0 px-4 py-3 border-b border-valtis-cyan/15 flex items-center justify-between bg-black/40">
          <div className="flex items-center gap-2">
            <Gauge className="w-4 h-4 text-valtis-cyan" />
            <h3 className="text-sm font-semibold text-white">Full Speed Test (10 MB Down / 5 MB Up / 10 Ping)</h3>
          </div>
          <div className="flex items-center gap-1.5">
            {running ? (
              <button
                type="button"
                onClick={() => void handleCancel()}
                className="flex items-center gap-1 px-3 py-1.5 rounded-lg bg-rose-500/20 border border-rose-500/45 text-rose-200 text-xs font-semibold"
              >
                <Square className="w-3 h-3 fill-current" />
                <span>Cancel</span>
              </button>
            ) : (
              <button
                type="button"
                onClick={() => void handleRun()}
                className="vt-btn vt-btn-primary px-3 py-1.5 text-xs"
              >
                <Play className="w-3.5 h-3.5" />
                <span>Запустить</span>
              </button>
            )}
            <button type="button" onClick={handleClose} aria-label="Закрыть" className="p-1.5 rounded-lg text-slate-400 hover:text-white hover:bg-white/10">
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        <div className="p-4 space-y-4 text-xs overflow-y-auto flex-1">
          {/* 3 Primary Metric Cards */}
          <div className="grid grid-cols-3 gap-2.5 font-mono">
            <div className="rounded-xl bg-black/55 border border-valtis-cyan/25 p-3">
              <div className="flex items-center gap-1 text-[10px] text-slate-400">
                <ArrowDown className="w-3 h-3 text-valtis-cyan" /> Download
              </div>
              <div className="text-xl font-bold text-valtis-cyan mt-1">
                {running ? <Loader2 className="w-5 h-5 animate-spin" /> : latest ? `${latest.downloadMbps.toFixed(1)}` : '--'}
                {!running && latest && <span className="text-[11px] text-slate-400 ml-1">Mbps</span>}
              </div>
              {latest?.hasPrevious && (
                <div className="text-[9px] text-slate-400 mt-1">{fmtDelta(latest.deltaDownloadMbps, 'Mbps')}</div>
              )}
            </div>

            <div className="rounded-xl bg-black/55 border border-valtis-mint/25 p-3">
              <div className="flex items-center gap-1 text-[10px] text-slate-400">
                <ArrowUp className="w-3 h-3 text-valtis-mint" /> Upload
              </div>
              <div className="text-xl font-bold text-valtis-mint mt-1">
                {running ? <Loader2 className="w-5 h-5 animate-spin" /> : latest ? `${latest.uploadMbps.toFixed(1)}` : '--'}
                {!running && latest && <span className="text-[11px] text-slate-400 ml-1">Mbps</span>}
              </div>
              {latest?.hasPrevious && (
                <div className="text-[9px] text-slate-400 mt-1">{fmtDelta(latest.deltaUploadMbps, 'Mbps')}</div>
              )}
            </div>

            <div className="rounded-xl bg-black/55 border border-white/15 p-3">
              <div className="flex items-center gap-1 text-[10px] text-slate-400">
                <Zap className="w-3 h-3 text-amber-300" /> Ping (10x)
              </div>
              <div className="text-xl font-bold text-white mt-1">
                {running ? <Loader2 className="w-5 h-5 animate-spin" /> : latest ? `${latest.pingMedianMs}` : '--'}
                {!running && latest && <span className="text-[11px] text-slate-400 ml-1">ms</span>}
              </div>
              <div className="text-[9px] text-slate-400 mt-1">
                {latest ? `jitter ${latest.pingJitterMs}ms${latest.hasPrevious ? ` · ${fmtDelta(latest.deltaPingMs, 'ms', true)}` : ''}` : 'median + jitter'}
              </div>
            </div>
          </div>

          {err && <div className="p-2 rounded-xl bg-rose-500/10 border border-rose-500/35 font-mono text-[11px] text-rose-300">{err}</div>}

          {/* History of last 5 tests */}
          <div className="space-y-1.5">
            <div className="text-[11px] font-semibold text-slate-300">История последних 5 тестов</div>
            <div className="rounded-xl bg-black/50 border border-white/10 divide-y divide-white/5 font-mono text-[11px]">
              {history.length === 0 ? (
                <div className="py-5 text-center text-slate-500">Нажмите «Запустить» для замера Download / Upload / Ping.</div>
              ) : (
                history.map((item, idx) => (
                  <div key={idx} className="px-3 py-2 flex items-center justify-between gap-2">
                    <div className="min-w-0">
                      <span className="text-white">{item.serverName || 'Direct'}</span>{' '}
                      <span className="text-[10px] text-valtis-cyan">({item.protocol || 'auto'}{item.viaTunnel ? ' · VPN' : ''})</span>
                    </div>
                    <div className="flex items-center gap-3 shrink-0 tabular-nums">
                      <span className="text-valtis-cyan">↓ {item.downloadMbps.toFixed(1)}</span>
                      <span className="text-valtis-mint">↑ {item.uploadMbps.toFixed(1)}</span>
                      <span className="text-amber-300">{item.pingMedianMs}ms</span>
                    </div>
                  </div>
                ))
              )}
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
