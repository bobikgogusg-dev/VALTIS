import React, { useCallback, useEffect, useMemo, useState } from 'react'
import { Lock, Plus, RefreshCw, Save, Search, Split, Trash2 } from 'lucide-react'
import {
  GetSplitTunnel,
  ListRunningProcesses,
  UpdateSplitTunnel,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { RunningProcess, SplitTunnelState } from '../../wailsjs/valtis-next/backend/core/models'

const MODES = [
  { id: 'off', label: 'Off', desc: 'Весь трафик через VPN' },
  { id: 'on', label: 'Only Selected (On)', desc: 'Только выбранные процессы через VPN, остальные напрямую' },
  { id: 'bypass', label: 'Bypass', desc: 'Выбранные процессы напрямую, остальное через VPN' },
]

export const SplitTunnelTab: React.FC = () => {
  const [cfg, setCfg] = useState<SplitTunnelState | null>(null)
  const [procs, setProcs] = useState<RunningProcess[]>([])
  const [query, setQuery] = useState('')
  const [manual, setManual] = useState('')
  const [msg, setMsg] = useState('')

  const load = useCallback(async () => {
    try {
      const [st, running] = await Promise.all([GetSplitTunnel(), ListRunningProcesses()])
      setCfg(st)
      setProcs(running || [])
    } catch {}
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const selectedSet = useMemo(() => {
    const s = new Set<string>()
    for (const p of cfg?.processes || []) {
      s.add(p.toLowerCase())
    }
    return s
  }, [cfg])

  const filteredProcs = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return procs
    return procs.filter((p) => p.name.toLowerCase().includes(q))
  }, [procs, query])

  const toggleProc = (name: string) => {
    if (!cfg || cfg.locked) return
    const low = name.toLowerCase()
    const next = selectedSet.has(low)
      ? (cfg.processes || []).filter((p) => p.toLowerCase() !== low)
      : [...(cfg.processes || []), name]
    setCfg({ ...cfg, processes: next })
  }

  const addManual = () => {
    if (!cfg || cfg.locked || !manual.trim()) return
    const v = manual.trim()
    if (!selectedSet.has(v.toLowerCase())) {
      setCfg({ ...cfg, processes: [...(cfg.processes || []), v] })
    }
    setManual('')
  }

  const handleSave = async () => {
    if (!cfg) return
    setMsg('')
    try {
      const updated = await UpdateSplitTunnel(cfg)
      setCfg(updated)
      setMsg('Split Tunneling сохранен в split_tunnel.json (Hot Reload).')
    } catch (e: unknown) {
      setMsg(e instanceof Error ? e.message : String(e))
    }
  }

  if (!cfg) return null

  return (
    <div className="space-y-4 text-xs">
      <section className="vt-panel rounded-xl p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm font-semibold text-valtis-cyan">
            <Split className="w-4 h-4" />
            <span>Split Tunneling (Windows WFP ALE_APP_ID + sing-box)</span>
            {cfg.locked && (
              <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-amber-500/15 border border-amber-400/35 text-amber-200 text-[10px] font-mono">
                <Lock className="w-3 h-3" /> Provider locked
              </span>
            )}
          </div>
          <button
            type="button"
            disabled={cfg.locked}
            onClick={() => void handleSave()}
            className="vt-btn vt-btn-primary px-3.5 py-1.5"
          >
            <Save className="w-3.5 h-3.5" />
            <span>Сохранить</span>
          </button>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 gap-2">
          {MODES.map((m) => (
            <button
              key={m.id}
              type="button"
              disabled={cfg.locked}
              onClick={() => setCfg({ ...cfg, mode: m.id })}
              className={`text-left p-3 rounded-xl border transition-all disabled:opacity-40 ${
                cfg.mode === m.id
                  ? 'bg-valtis-cyan/15 border-valtis-cyan/50 text-white'
                  : 'bg-black/45 border-white/10 hover:border-valtis-cyan/30 text-slate-300'
              }`}
            >
              <div className="font-semibold text-white">{m.label}</div>
              <div className="text-[10px] text-slate-400 mt-0.5">{m.desc}</div>
            </button>
          ))}
        </div>

        {msg && <div className="p-2 rounded-xl bg-black/50 border border-white/10 font-mono text-[11px] text-valtis-mint">{msg}</div>}
      </section>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        {/* Selected apps */}
        <section className="vt-panel rounded-xl p-4 space-y-3">
          <div className="text-sm font-semibold text-valtis-mint">Выбранные процессы ({(cfg.processes || []).length})</div>
          <div className="flex gap-1.5">
            <input
              value={manual}
              disabled={cfg.locked}
              onChange={(e) => setManual(e.target.value)}
              placeholder="Добавить вручную (chrome.exe, steam.exe)..."
              className="flex-1 p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 font-mono text-white disabled:opacity-40"
            />
            <button
              type="button"
              disabled={cfg.locked}
              onClick={addManual}
              className="px-3 py-2 rounded-xl bg-valtis-cyan/20 hover:bg-valtis-cyan/30 border border-valtis-cyan/40 text-valtis-cyan disabled:opacity-40"
            >
              <Plus className="w-4 h-4" />
            </button>
          </div>
          <div className="max-h-56 overflow-y-auto divide-y divide-white/5 font-mono text-[11px]">
            {(cfg.processes || []).length === 0 ? (
              <div className="py-6 text-center text-slate-500">Список пуст. Выберите процессы справа или добавьте вручную.</div>
            ) : (
              (cfg.processes || []).map((p) => (
                <div key={p} className="py-1.5 flex items-center justify-between gap-2">
                  <span className="text-white truncate">{p}</span>
                  <button
                    type="button"
                    disabled={cfg.locked}
                    onClick={() => toggleProc(p)}
                    className="text-slate-400 hover:text-rose-400 disabled:opacity-40"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              ))
            )}
          </div>
        </section>

        {/* Live running Windows processes */}
        <section className="vt-panel rounded-xl p-4 space-y-3">
          <div className="flex items-center justify-between gap-2">
            <span className="text-sm font-semibold text-valtis-cyan">Запущенные процессы Windows ({filteredProcs.length})</span>
            <button
              type="button"
              onClick={() => void load()}
              className="p-1.5 rounded-lg bg-white/5 hover:bg-valtis-cyan/15 text-slate-300 hover:text-valtis-cyan"
            >
              <RefreshCw className="w-3.5 h-3.5" />
            </button>
          </div>
          <div className="relative">
            <Search className="w-3.5 h-3.5 text-slate-400 absolute left-2.5 top-2.5" />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Поиск процесса (chrome, steam, discord)..."
              className="w-full pl-8 pr-3 py-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 font-mono text-white"
            />
          </div>
          <div className="max-h-56 overflow-y-auto divide-y divide-white/5 font-mono text-[11px]">
            {filteredProcs.map((p) => {
              const checked = selectedSet.has(p.name.toLowerCase())
              return (
                <label
                  key={`${p.name}-${p.pid}`}
                  className="py-1.5 px-1 flex items-center justify-between gap-2 cursor-pointer hover:bg-white/[0.03] rounded"
                >
                  <span className="flex items-center gap-2 min-w-0">
                    <input
                      type="checkbox"
                      disabled={cfg.locked}
                      checked={checked}
                      onChange={() => toggleProc(p.name)}
                      className="accent-valtis-cyan"
                    />
                    <span className="text-white truncate">{p.name}</span>
                  </span>
                  <span className="text-[10px] text-slate-500 shrink-0">PID {p.pid}</span>
                </label>
              )
            })}
          </div>
        </section>
      </div>
    </div>
  )
}
