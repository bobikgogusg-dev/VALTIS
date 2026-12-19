import React, { useCallback, useEffect, useState } from 'react'
import { Download, Lock, Palette, RotateCcw, ShieldCheck, Upload } from 'lucide-react'
import {
  ExportLocationOverridesJSON,
  GetCustomizationMode,
  ImportLocationOverridesJSON,
  ResetToSafeDefaults,
  SetCustomizationMode,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { ModeState } from '../../wailsjs/valtis-next/backend/custom/models'

const MODES = [
  { id: 'full_provider', label: 'Full Provider', desc: 'Провайдер задает бренд, локации, протоколы и дефолты' },
  { id: 'partial_provider', label: 'Partial Provider', desc: 'Провайдер задает бренд и базу, пользователь настраивает локации/маршруты' },
  { id: 'user', label: 'User Customization', desc: 'Полная свобода пользователя (с учетом явных блокировок провайдера)' },
]

export const CustomizationTab: React.FC = () => {
  const [state, setState] = useState<ModeState | null>(null)
  const [jsonDraft, setJsonDraft] = useState('')
  const [msg, setMsg] = useState('')

  const load = useCallback(async () => {
    try {
      setState(await GetCustomizationMode())
    } catch {}
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const handleMode = async (mode: string) => {
    setMsg('')
    try {
      const next = await SetCustomizationMode(mode)
      setState(next)
      setMsg(`Режим кастомизации: ${next.mode}`)
    } catch (e: unknown) {
      setMsg(e instanceof Error ? e.message : String(e))
    }
  }

  const handleResetDefaults = async () => {
    setMsg('')
    try {
      await ResetToSafeDefaults()
      setMsg('Применены безопасные дефолты: Smart routing, DoH+AdBlock, Auto-Switch, Kill Switch ON, Split OFF, Sub 12ч.')
    } catch (e: unknown) {
      setMsg(e instanceof Error ? e.message : String(e))
    }
  }

  const handleExport = async () => {
    try {
      const raw = await ExportLocationOverridesJSON()
      setJsonDraft(raw)
      setMsg('Экспорт переименований, тегов, групп и порядка выполнен.')
    } catch (e: unknown) {
      setMsg(e instanceof Error ? e.message : String(e))
    }
  }

  const handleImport = async () => {
    if (!jsonDraft.trim()) return
    try {
      await ImportLocationOverridesJSON(jsonDraft)
      setMsg('Переименования, теги, группы и порядок успешно импортированы.')
    } catch (e: unknown) {
      setMsg(e instanceof Error ? e.message : String(e))
    }
  }

  if (!state) return null

  return (
    <div className="space-y-4 text-xs">
      <section className="vt-panel rounded-xl p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm font-semibold text-valtis-cyan">
            <Palette className="w-4 h-4" />
            <span>Режим кастомизации (Provider / User)</span>
            {state.providerLocked && (
              <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-amber-500/15 border border-amber-400/35 text-amber-200 text-[10px] font-mono">
                <Lock className="w-3 h-3" /> Locked by Provider
              </span>
            )}
          </div>
          <button
            type="button"
            onClick={() => void handleResetDefaults()}
            className="flex items-center gap-1.5 px-3 py-1.5 rounded-xl bg-valtis-mint/15 hover:bg-valtis-mint/25 border border-valtis-mint/40 text-valtis-mint font-semibold"
          >
            <RotateCcw className="w-3.5 h-3.5" />
            <span>Безопасные дефолты</span>
          </button>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 gap-2">
          {MODES.map((m) => (
            <button
              key={m.id}
              type="button"
              disabled={state.providerLocked && state.mode !== m.id}
              onClick={() => void handleMode(m.id)}
              className={`text-left p-3 rounded-xl border transition-all disabled:opacity-40 ${
                state.mode === m.id
                  ? 'bg-valtis-cyan/15 border-valtis-cyan/50 text-white'
                  : 'bg-black/45 border-white/10 text-slate-300'
              }`}
            >
              <div className="font-semibold text-white">{m.label}</div>
              <div className="text-[10px] text-slate-400 mt-0.5">{m.desc}</div>
            </button>
          ))}
        </div>

        <div className="flex flex-wrap gap-2 font-mono text-[10px]">
          <span className={`px-2 py-0.5 rounded border ${state.canEditBrand ? 'border-valtis-mint/35 text-valtis-mint' : 'border-white/10 text-slate-500'}`}>
            Brand: {state.canEditBrand ? 'editable' : 'provider'}
          </span>
          <span className={`px-2 py-0.5 rounded border ${state.canEditLocations ? 'border-valtis-mint/35 text-valtis-mint' : 'border-white/10 text-slate-500'}`}>
            Locations: {state.canEditLocations ? 'editable' : 'provider'}
          </span>
          <span className={`px-2 py-0.5 rounded border ${state.canEditProtocols ? 'border-valtis-mint/35 text-valtis-mint' : 'border-white/10 text-slate-500'}`}>
            Protocols: {state.canEditProtocols ? 'editable' : 'provider'}
          </span>
          <span className={`px-2 py-0.5 rounded border ${state.canEditSettings ? 'border-valtis-mint/35 text-valtis-mint' : 'border-white/10 text-slate-500'}`}>
            Settings: {state.canEditSettings ? 'editable' : 'provider'}
          </span>
          <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-valtis-cyan/30 text-valtis-cyan">
            <ShieldCheck className="w-3 h-3" /> Safe Defaults Ready
          </span>
        </div>

        {msg && <div className="p-2 rounded-xl bg-black/50 border border-white/10 font-mono text-[11px] text-valtis-mint">{msg}</div>}
      </section>

      <section className="vt-panel rounded-xl p-4 space-y-2.5">
        <div className="flex items-center justify-between gap-2">
          <div className="text-sm font-semibold text-valtis-mint">Экспорт / импорт переименований, тегов, групп и порядка</div>
          <div className="flex gap-2">
            <button
              type="button"
              onClick={() => void handleExport()}
              className="flex items-center gap-1 px-3 py-1 rounded-lg bg-white/5 hover:bg-valtis-cyan/15 border border-white/10 text-slate-200 hover:text-valtis-cyan"
            >
              <Download className="w-3.5 h-3.5" />
              <span>Экспорт JSON</span>
            </button>
            <button
              type="button"
              disabled={!jsonDraft.trim()}
              onClick={() => void handleImport()}
              className="flex items-center gap-1 px-3 py-1 rounded-lg bg-valtis-cyan/20 hover:bg-valtis-cyan/30 border border-valtis-cyan/40 text-valtis-cyan disabled:opacity-40"
            >
              <Upload className="w-3.5 h-3.5" />
              <span>Импорт JSON</span>
            </button>
          </div>
        </div>
        <textarea
          rows={5}
          value={jsonDraft}
          onChange={(e) => setJsonDraft(e.target.value)}
          placeholder='Нажмите "Экспорт JSON" или вставьте резервную копию user_overrides.json...'
          className="w-full p-2.5 rounded-xl bg-valtis-bg border border-valtis-cyan/20 font-mono text-[11px] text-white select-text"
        />
      </section>
    </div>
  )
}
