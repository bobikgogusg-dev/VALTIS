import React, { useCallback, useEffect, useState } from 'react'
import { Download, Layout, Lock, Palette, RotateCcw, ShieldCheck, Upload } from 'lucide-react'
import {
  ExportLocationOverridesJSON,
  GetCustomizationMode,
  ImportLocationOverridesJSON,
  ResetToSafeDefaults,
  SetCustomizationMode,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { ModeState } from '../../wailsjs/valtis-next/backend/custom/models'
import { useAppearanceStore } from '../stores/useAppearanceStore'
import { pushToast } from '../stores/useToastStore'
import { ToggleSwitch } from './ui/Controls'

const ACCENT_PRESETS = [
  { hex: '#00FFFF', label: 'Cyan (VALTIS)' },
  { hex: '#10B981', label: 'Emerald' },
  { hex: '#8B5CF6', label: 'Violet' },
  { hex: '#F59E0B', label: 'Amber' },
  { hex: '#F43F5E', label: 'Rose' },
]

const DENSITY_OPTIONS = [
  { id: 'compact', label: 'Компактный', desc: 'Больше серверов на одном экране' },
  { id: 'normal', label: 'Стандартный', desc: 'Сбалансированный ритм строк' },
  { id: 'spacious', label: 'Просторный', desc: 'Крупные строки, удобно на 4K' },
]

const FONT_SCALES = [
  { id: 90, label: '90% (Компакт)' },
  { id: 100, label: '100% (Стандарт)' },
  { id: 110, label: '110% (Крупный)' },
]

const EXPIRY_FORMATS = [
  { id: 'date_days', label: 'Дата + дни', preview: 'до 25.01.2027 · 30 дн.' },
  { id: 'days_only', label: 'Только дни', preview: '30 дн.' },
  { id: 'date_only', label: 'Только дата', preview: 'до 25.01.2027' },
  { id: 'countdown', label: 'Таймер (дни и часы)', preview: '29 дн. 18 ч.' },
  { id: 'hidden', label: 'Скрыть из шапки', preview: 'Скрыто' },
]

const EXPIRY_STYLES = [
  { id: 'badge', label: 'Бейдж (рамка)' },
  { id: 'pill', label: 'Капсула (pill)' },
  { id: 'text', label: 'Чистый текст' },
]

const MODES = [
  { id: 'full_provider', label: 'Full Provider', desc: 'Провайдер задает бренд, локации, протоколы и дефолты' },
  { id: 'partial_provider', label: 'Partial Provider', desc: 'Провайдер задает бренд и базу, пользователь настраивает локации/маршруты' },
  { id: 'user', label: 'User Customization', desc: 'Полная свобода пользователя (с учетом явных блокировок провайдера)' },
]

export const CustomizationTab: React.FC = () => {
  const [state, setState] = useState<ModeState | null>(null)
  const [jsonDraft, setJsonDraft] = useState('')
  const [msg, setMsg] = useState('')

  const appearance = useAppearanceStore((s) => s.appearance)
  const updateAppearance = useAppearanceStore((s) => s.update)
  const resetAppearance = useAppearanceStore((s) => s.reset)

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

  return (
    <div className="space-y-5 text-xs">
      {/* Premium UI Appearance Customization */}
      <section className="vt-panel rounded-xl p-4 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm font-semibold text-[#F8FAFC]">
            <Layout className="w-4 h-4 text-[var(--valtis-primary)]" strokeWidth={1.7} />
            <span>Внешний вид и интерфейс (глобально для клиента)</span>
          </div>
          <button
            type="button"
            onClick={async () => {
              const ok = await resetAppearance()
              if (ok) {
                pushToast({ kind: 'info', message: 'Оформление сброшено к стандартному' })
              } else {
                pushToast({ kind: 'error', message: 'Не удалось сохранить сброс оформления' })
              }
            }}
            className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg bg-white/[0.05] hover:bg-white/[0.1] border border-white/10 text-[11px] text-[#CBD5E1]"
          >
            <RotateCcw className="w-3.5 h-3.5" strokeWidth={1.6} />
            <span>Сбросить оформление</span>
          </button>
        </div>

        {/* Accent Color */}
        <div className="space-y-2">
          <div className="text-[11px] text-[#94A3B8]">Акцентный цвет интерфейса</div>
          <div className="flex flex-wrap items-center gap-2">
            {ACCENT_PRESETS.map((c) => {
              const active = (appearance.accentColor || '#00FFFF').toUpperCase() === c.hex
              return (
                <button
                  key={c.hex}
                  type="button"
                  onClick={() => void updateAppearance({ accentColor: c.hex })}
                  className={`inline-flex items-center gap-2 px-2.5 py-1.5 rounded-lg border text-[11px] transition-colors ${
                    active
                      ? 'bg-white/[0.08] border-white/35 text-[#F8FAFC] font-medium'
                      : 'bg-[#0B0E13] border-white/10 text-[#94A3B8] hover:text-[#F8FAFC]'
                  }`}
                >
                  <span className="w-3 h-3 rounded-full shrink-0 border border-white/25" style={{ backgroundColor: c.hex }} />
                  <span>{c.label}</span>
                </button>
              )
            })}
            <label className="inline-flex items-center gap-2 px-2.5 py-1.5 rounded-lg bg-[#0B0E13] border border-white/10 text-[11px] text-[#94A3B8] cursor-pointer">
              <span>Свой HEX:</span>
              <input
                type="color"
                value={appearance.accentColor || '#00FFFF'}
                onChange={(e) => void updateAppearance({ accentColor: e.target.value.toUpperCase() })}
                className="w-5 h-5 rounded cursor-pointer bg-transparent border-0 p-0"
              />
              <span className="font-mono text-[#E2E8F0]">{appearance.accentColor || '#00FFFF'}</span>
            </label>
          </div>
        </div>

        {/* List Density */}
        <div className="space-y-2">
          <div className="text-[11px] text-[#94A3B8]">Плотность списка серверов</div>
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
            {DENSITY_OPTIONS.map((d) => {
              const active = (appearance.listDensity || 'normal') === d.id
              return (
                <button
                  key={d.id}
                  type="button"
                  onClick={() => void updateAppearance({ listDensity: d.id })}
                  className={`p-2.5 rounded-lg border text-left transition-colors ${
                    active
                      ? 'bg-[var(--valtis-primary)]/15 border-[var(--valtis-primary)]/50 text-[#F8FAFC]'
                      : 'bg-[#0B0E13] border-white/10 text-[#94A3B8] hover:text-[#F8FAFC]'
                  }`}
                >
                  <div className="font-medium text-xs">{d.label}</div>
                  <div className="text-[10px] text-[#64748B] mt-0.5">{d.desc}</div>
                </button>
              )
            })}
          </div>
        </div>

        {/* Font Scale */}
        <div className="space-y-2">
          <div className="text-[11px] text-[#94A3B8]">Масштаб шрифта</div>
          <div className="flex flex-wrap gap-2">
            {FONT_SCALES.map((fs) => {
              const active = (appearance.fontScale || 100) === fs.id
              return (
                <button
                  key={fs.id}
                  type="button"
                  onClick={() => void updateAppearance({ fontScale: fs.id })}
                  className={`px-3 py-1.5 rounded-lg border text-[11px] transition-colors ${
                    active
                      ? 'bg-[var(--valtis-primary)]/15 border-[var(--valtis-primary)]/50 text-[#F8FAFC] font-medium'
                      : 'bg-[#0B0E13] border-white/10 text-[#94A3B8] hover:text-[#F8FAFC]'
                  }`}
                >
                  {fs.label}
                </button>
              )
            })}
          </div>
        </div>

        {/* Main Screen Widgets */}
        <div className="divide-y divide-white/[0.06] rounded-lg border border-white/[0.07] bg-[#0B0E13]">
          <div className="px-3.5 py-2.5 flex items-center justify-between gap-3">
            <div>
              <div className="text-[#EDEDED] font-medium">Показывать 3D/2D Карту маршрута</div>
              <div className="text-[10px] text-[#64748B]">Отключение экономит RAM и место на небольших экранах.</div>
            </div>
            <ToggleSwitch
              checked={appearance.showRouteMap !== false}
              ariaLabel="Показывать карту маршрута"
              onChange={(v) => void updateAppearance({ showRouteMap: v })}
            />
          </div>
          <div className="px-3.5 py-2.5 flex items-center justify-between gap-3">
            <div>
              <div className="text-[#EDEDED] font-medium">Показывать панель счетчиков трафика</div>
              <div className="text-[10px] text-[#64748B]">Живая скорость, общие байты и до 3 своих счетчиков над списком.</div>
            </div>
            <ToggleSwitch
              checked={appearance.showTrafficBar !== false}
              ariaLabel="Показывать панель трафика"
              onChange={(v) => void updateAppearance({ showTrafficBar: v })}
            />
          </div>
          <div className="px-3.5 py-2.5 flex items-center justify-between gap-3">
            <div>
              <div className="text-[#EDEDED] font-medium">Показывать нижнюю строку статуса</div>
              <div className="text-[10px] text-[#64748B]">Версия, активный туннель, быстрые кнопки логов и диагностики.</div>
            </div>
            <ToggleSwitch
              checked={appearance.showStatusBar !== false}
              ariaLabel="Показывать нижнюю строку статуса"
              onChange={(v) => void updateAppearance({ showStatusBar: v })}
            />
          </div>
        </div>

        {/* Subscription Expiry Display Customization */}
        <div className="rounded-lg border border-white/[0.07] bg-[#0B0E13] p-3.5 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <div className="text-[#EDEDED] font-medium">Срок действия ключа / подписки в шапке</div>
              <div className="text-[10px] text-[#64748B]">
                Отображается рядом с названием подписки; для отдельной подписки можно задать свой вид через ПКМ.
              </div>
            </div>
            {appearance.expiryFormat !== 'hidden' && (
              <span
                className={
                  appearance.expiryBadgeStyle === 'pill'
                    ? 'inline-flex items-center px-2.5 py-0.5 rounded-full bg-emerald-500/15 border border-emerald-500/35 text-[10px] font-mono text-emerald-300'
                    : appearance.expiryBadgeStyle === 'text'
                      ? 'text-[10px] font-mono text-emerald-300'
                      : 'inline-flex items-center px-1.5 py-0.5 rounded bg-emerald-500/10 border border-emerald-500/30 text-[10px] font-mono text-emerald-300'
                }
              >
                {appearance.expiryLabel ? `${appearance.expiryLabel}: ` : ''}
                {EXPIRY_FORMATS.find((f) => f.id === (appearance.expiryFormat || 'date_days'))?.preview || 'до 25.01.2027 · 30 дн.'}
              </span>
            )}
          </div>

          <div className="flex flex-wrap gap-1.5">
            {EXPIRY_FORMATS.map((ef) => {
              const active = (appearance.expiryFormat || 'date_days') === ef.id
              return (
                <button
                  key={ef.id}
                  type="button"
                  onClick={() => void updateAppearance({ expiryFormat: ef.id })}
                  className={`px-2.5 py-1 rounded-lg border text-[11px] transition-colors ${
                    active
                      ? 'bg-[var(--valtis-primary)]/15 border-[var(--valtis-primary)]/50 text-[#F8FAFC] font-medium'
                      : 'bg-[#11161F] border-white/10 text-[#94A3B8] hover:text-[#F8FAFC]'
                  }`}
                >
                  {ef.label}
                </button>
              )
            })}
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5 pt-1">
            <div className="space-y-1">
              <div className="text-[10px] text-[#94A3B8]">Стиль плашки</div>
              <div className="flex gap-1">
                {EXPIRY_STYLES.map((st) => {
                  const active = (appearance.expiryBadgeStyle || 'badge') === st.id
                  return (
                    <button
                      key={st.id}
                      type="button"
                      onClick={() => void updateAppearance({ expiryBadgeStyle: st.id })}
                      className={`flex-1 px-2 py-1 rounded-md border text-[10px] transition-colors ${
                        active
                          ? 'bg-[var(--valtis-primary)]/15 border-[var(--valtis-primary)]/50 text-[#F8FAFC]'
                          : 'bg-[#11161F] border-white/10 text-[#94A3B8]'
                      }`}
                    >
                      {st.label}
                    </button>
                  )
                })}
              </div>
            </div>

            <div className="space-y-1">
              <div className="text-[10px] text-[#94A3B8]">Префикс (опционально)</div>
              <input
                type="text"
                maxLength={24}
                value={appearance.expiryLabel || ''}
                onChange={(e) => void updateAppearance({ expiryLabel: e.target.value })}
                placeholder="Напр.: Ключ / Активен"
                className="w-full px-2.5 py-1 rounded-md bg-[#11161F] border border-white/10 text-[11px] text-[#F8FAFC] placeholder:text-[#475569]"
              />
            </div>

            <div className="space-y-1">
              <div className="text-[10px] text-[#94A3B8]">Желтое предупреждение (дней: {appearance.expiryWarnDays || 7})</div>
              <input
                type="range"
                min={1}
                max={30}
                value={appearance.expiryWarnDays || 7}
                onChange={(e) => void updateAppearance({ expiryWarnDays: Number(e.target.value) })}
                className="w-full accent-[var(--valtis-primary)]"
              />
            </div>
          </div>
        </div>
      </section>

      {state && (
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
      )}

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
          placeholder='{"overrides": {...}, "order": [...]}'
          className="w-full p-2.5 rounded-xl bg-black/60 border border-white/10 font-mono text-[11px] text-slate-200 select-text"
        />
      </section>
    </div>
  )
}
