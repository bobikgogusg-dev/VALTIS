import React, { useEffect, useState } from 'react'
import { Check, Copy, Palette, RotateCcw, X } from 'lucide-react'
import { ExportProfileStyledURI } from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { CardStyle, Profile } from '../../wailsjs/valtis-next/backend/core/models'
import { copyWithToast } from '../utils/clipboard'
import { stripFlagEmojis } from './ServerIcon'
import { Tooltip } from './ui/Tooltip'

export const FONT_OPTIONS = [
  { id: 'sans', label: 'Inter', className: 'font-sans font-medium' },
  { id: 'mono', label: 'Mono', className: 'font-mono font-medium' },
  { id: 'bold', label: 'Жирный', className: 'font-sans font-bold tracking-tight' },
  { id: 'wide', label: 'Sci-Fi', className: 'font-sans font-semibold tracking-[0.14em]' },
  { id: 'italic', label: 'Курсив', className: 'font-sans italic font-medium' },
  { id: 'cyber', label: 'CYBER', className: 'font-mono font-bold uppercase tracking-[0.12em]' },
] as const

export const SEP_OPTIONS = [
  { id: 'none', label: 'Нет' },
  { id: 'line', label: 'Линия' },
  { id: 'glow', label: 'Неон' },
  { id: 'dashed', label: 'Пунктир' },
  { id: 'dots', label: 'Точки' },
  { id: 'pill', label: 'Капсула' },
] as const

const COLOR_PRESETS = ['#00FFFF', '#00FFAA', '#FF6B00', '#A855F7', '#38BDF8', '#F43F5E', '#FACC15', '#FFFFFF']
const BADGE_PRESETS = ['VIP', '25G', '4K', 'AI', 'GAME', 'NO ADS']

export function cardFontClass(font?: string): string {
  const found = FONT_OPTIONS.find((f) => f.id === (font || 'sans'))
  return found ? found.className : 'font-sans font-medium'
}

export const LocationDivider: React.FC<{ style?: CardStyle | null }> = ({ style }) => {
  if (!style) return null
  const sep = style.sepStyle || (style.sepTitle ? 'glow' : 'none')
  if (sep === 'none' && !style.sepTitle) return null

  const color = style.sepColor || style.accent || '#00FFFF'
  const title = style.sepTitle || style.group || ''
  const fontCls = cardFontClass(style.sepFont || 'wide')

  const lineElement = () => {
    if (sep === 'dashed') {
      return <div className="flex-1 border-t border-dashed opacity-55" style={{ borderColor: color }} />
    }
    if (sep === 'dots') {
      return <div className="flex-1 border-t-2 border-dotted opacity-60" style={{ borderColor: color }} />
    }
    if (sep === 'line') {
      return <div className="flex-1 h-px opacity-35" style={{ backgroundColor: color }} />
    }
    // glow or pill default gradient line
    return (
      <div
        className="flex-1 h-px"
        style={{
          background: `linear-gradient(90deg, transparent, ${color}, transparent)`,
          boxShadow: sep === 'glow' ? `0 0 10px ${color}` : undefined,
        }}
      />
    )
  }

  return (
    <div className="flex items-center gap-2.5 pt-2.5 pb-1 px-1 select-none">
      {lineElement()}
      {title &&
        (sep === 'pill' ? (
          <span
            className={`px-2.5 py-0.5 rounded-full text-[10px] border ${fontCls}`}
            style={{
              color,
              borderColor: `${color}66`,
              backgroundColor: `${color}18`,
              boxShadow: `0 0 12px ${color}25`,
            }}
          >
            {title}
          </span>
        ) : (
          <span className={`text-[10px] ${fontCls}`} style={{ color }}>
            {title}
          </span>
        ))}
      {title && lineElement()}
    </div>
  )
}

interface CardStyleModalProps {
  open: boolean
  profile: Profile | null
  onSave: (profileId: string, style: CardStyle) => Promise<void>
  onClose: () => void
}

export const CardStyleModal: React.FC<CardStyleModalProps> = ({ open, profile, onSave, onClose }) => {
  const [draft, setDraft] = useState<CardStyle>({
    group: '',
    font: 'sans',
    accent: '',
    badge: '',
    sepStyle: 'none',
    sepTitle: '',
    sepFont: 'wide',
    sepColor: '',
  })
  const [copied, setCopied] = useState(false)
  const [saving, setSaving] = useState(false)
  const [err, setErr] = useState('')

  useEffect(() => {
    if (!open || !profile) return
    setDraft({
      group: profile.style?.group || '',
      font: profile.style?.font || 'sans',
      accent: profile.style?.accent || '',
      badge: profile.style?.badge || '',
      sepStyle: profile.style?.sepStyle || 'none',
      sepTitle: profile.style?.sepTitle || '',
      sepFont: profile.style?.sepFont || 'wide',
      sepColor: profile.style?.sepColor || '',
    })
    setCopied(false)
    setErr('')
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, profile, onClose])

  if (!open || !profile) return null

  const handleSave = async () => {
    setSaving(true)
    try {
      await onSave(profile.id, draft)
      onClose()
    } finally {
      setSaving(false)
    }
  }

  const handleReset = async () => {
    setSaving(true)
    try {
      await onSave(profile.id, {
        group: '',
        font: 'sans',
        accent: '',
        badge: '',
        sepStyle: 'none',
        sepTitle: '',
        sepFont: 'sans',
        sepColor: '',
      })
      onClose()
    } finally {
      setSaving(false)
    }
  }

  const handleCopyStyledURI = async () => {
    setSaving(true)
    setErr('')
    try {
      await onSave(profile.id, draft)
      const uri = await ExportProfileStyledURI(profile.id)
      const ok = await copyWithToast(uri, 'ключ со стилем')
      if (ok) {
        setCopied(true)
        setTimeout(() => setCopied(false), 2000)
      }
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setSaving(false)
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Оформление локации и разделителя"
        className="w-full max-w-lg rounded-2xl bg-[#0e0f12] border border-valtis-cyan/30 shadow-2xl overflow-hidden flex flex-col max-h-[88vh] vt-modal-enter"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="px-4 py-3 border-b border-white/10 flex items-center justify-between">
          <div className="flex items-center gap-2 text-sm font-semibold text-valtis-cyan">
            <Palette className="w-4 h-4" />
            <span>Оформление локации и разделителя</span>
          </div>
          <button type="button" onClick={onClose} className="p-1 rounded-lg text-slate-400 hover:text-white">
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="p-4 overflow-y-auto space-y-4 text-xs">
          {/* Live Preview */}
          <div className="rounded-xl bg-black/60 border border-white/10 p-3 space-y-1.5">
            <div className="text-[10px] font-mono uppercase text-slate-500">Предпросмотр</div>
            <LocationDivider style={draft} />
            <div
              className="px-3 py-2.5 rounded-xl border flex items-center justify-between"
              style={{
                borderColor: draft.accent ? `${draft.accent}66` : 'rgba(0,255,255,0.25)',
                backgroundColor: draft.accent ? `${draft.accent}12` : 'rgba(255,255,255,0.03)',
                borderLeftWidth: draft.accent ? '3px' : '1px',
                borderLeftColor: draft.accent || undefined,
              }}
            >
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <span className={`text-sm text-white truncate ${cardFontClass(draft.font)}`}>
                    {stripFlagEmojis(profile.name)}
                  </span>
                  {draft.badge && (
                    <span
                      className="px-1.5 py-0.5 rounded text-[9px] font-mono font-semibold uppercase"
                      style={{
                        color: draft.accent || '#00FFFF',
                        backgroundColor: `${draft.accent || '#00FFFF'}22`,
                        border: `1px solid ${draft.accent || '#00FFFF'}55`,
                      }}
                    >
                      {draft.badge}
                    </span>
                  )}
                </div>
                <div className="text-[11px] font-mono text-slate-400 mt-0.5">
                  {profile.address && !profile.address.includes('скрыт') ? profile.address : 'IP скрыт'}
                </div>
              </div>
            </div>
          </div>

          {/* Separator Section */}
          <div className="space-y-2">
            <div className="text-slate-300 font-medium">Разделитель сверху над локацией</div>
            <div className="grid grid-cols-3 sm:grid-cols-6 gap-1.5">
              {SEP_OPTIONS.map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  onClick={() => setDraft({ ...draft, sepStyle: opt.id })}
                  className={`py-1.5 rounded-lg border text-[11px] transition-colors ${
                    (draft.sepStyle || 'none') === opt.id
                      ? 'bg-valtis-cyan/20 border-valtis-cyan/50 text-valtis-cyan'
                      : 'bg-white/[0.03] border-white/10 text-slate-400 hover:text-white'
                  }`}
                >
                  {opt.label}
                </button>
              ))}
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <label className="space-y-1">
                <span className="text-slate-400">Заголовок разделителя</span>
                <input
                  value={draft.sepTitle || ''}
                  onChange={(e) =>
                    setDraft({
                      ...draft,
                      sepTitle: e.target.value,
                      sepStyle: draft.sepStyle === 'none' && e.target.value ? 'glow' : draft.sepStyle,
                    })
                  }
                  placeholder="Например: Игровые · 25 Гбит/с"
                  className="w-full p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 text-white"
                />
              </label>

              <label className="space-y-1">
                <span className="text-slate-400">Шрифт разделителя</span>
                <select
                  value={draft.sepFont || 'wide'}
                  onChange={(e) => setDraft({ ...draft, sepFont: e.target.value })}
                  className="w-full p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 text-white"
                >
                  {FONT_OPTIONS.map((f) => (
                    <option key={f.id} value={f.id}>
                      {f.label}
                    </option>
                  ))}
                </select>
              </label>
            </div>
          </div>

          {/* Card Font */}
          <div className="space-y-1.5">
            <div className="text-slate-300 font-medium">Шрифт названия локации</div>
            <div className="grid grid-cols-3 gap-1.5">
              {FONT_OPTIONS.map((f) => (
                <button
                  key={f.id}
                  type="button"
                  onClick={() => setDraft({ ...draft, font: f.id })}
                  className={`py-1.5 px-2 rounded-lg border text-[11px] transition-colors ${f.className} ${
                    (draft.font || 'sans') === f.id
                      ? 'bg-valtis-cyan/20 border-valtis-cyan/50 text-valtis-cyan'
                      : 'bg-white/[0.03] border-white/10 text-slate-300 hover:text-white'
                  }`}
                >
                  {f.label}
                </button>
              ))}
            </div>
          </div>

          {/* Colors (Card Accent + Separator Color) */}
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div className="space-y-1.5">
              <div className="flex items-center justify-between text-slate-300">
                <span>Цвет акцента карточки</span>
                {draft.accent && (
                  <button
                    type="button"
                    onClick={() => setDraft({ ...draft, accent: '' })}
                    className="text-[10px] text-slate-400 hover:text-white"
                  >
                    Сброс
                  </button>
                )}
              </div>
              <div className="flex flex-wrap items-center gap-1.5">
                {COLOR_PRESETS.map((hex) => (
                  <Tooltip key={hex} content={`Цвет акцента ${hex}`}>
                    <button
                      type="button"
                      aria-label={`Выбрать цвет ${hex}`}
                      onClick={() => setDraft({ ...draft, accent: hex })}
                      className={`w-6 h-6 rounded-full border-2 ${
                        draft.accent === hex ? 'border-white scale-110' : 'border-transparent'
                      }`}
                      style={{ backgroundColor: hex }}
                    />
                  </Tooltip>
                ))}
                <Tooltip content="Выбрать произвольный цвет акцента">
                  <input
                    type="color"
                    aria-label="Свой цвет акцента"
                    value={draft.accent || '#00FFFF'}
                    onChange={(e) => setDraft({ ...draft, accent: e.target.value.toUpperCase() })}
                    className="w-6 h-6 rounded cursor-pointer bg-transparent border-0"
                  />
                </Tooltip>
              </div>
            </div>

            <div className="space-y-1.5">
              <div className="flex items-center justify-between text-slate-300">
                <span>Цвет разделителя</span>
                {draft.sepColor && (
                  <button
                    type="button"
                    onClick={() => setDraft({ ...draft, sepColor: '' })}
                    className="text-[10px] text-slate-400 hover:text-white"
                  >
                    Сброс
                  </button>
                )}
              </div>
              <div className="flex flex-wrap items-center gap-1.5">
                {COLOR_PRESETS.map((hex) => (
                  <Tooltip key={hex} content={`Цвет разделителя ${hex}`}>
                    <button
                      type="button"
                      aria-label={`Выбрать цвет разделителя ${hex}`}
                      onClick={() => setDraft({ ...draft, sepColor: hex })}
                      className={`w-6 h-6 rounded-full border-2 ${
                        draft.sepColor === hex ? 'border-white scale-110' : 'border-transparent'
                      }`}
                      style={{ backgroundColor: hex }}
                    />
                  </Tooltip>
                ))}
                <Tooltip content="Выбрать произвольный цвет разделителя">
                  <input
                    type="color"
                    aria-label="Свой цвет разделителя"
                    value={draft.sepColor || '#00FFFF'}
                    onChange={(e) => setDraft({ ...draft, sepColor: e.target.value.toUpperCase() })}
                    className="w-6 h-6 rounded cursor-pointer bg-transparent border-0"
                  />
                </Tooltip>
              </div>
            </div>
          </div>

          {/* Custom Badge */}
          <div className="space-y-1.5">
            <div className="text-slate-300 font-medium">Метка / Бейдж на карточке</div>
            <div className="flex flex-wrap items-center gap-1.5">
              {BADGE_PRESETS.map((b) => (
                <button
                  key={b}
                  type="button"
                  onClick={() => setDraft({ ...draft, badge: draft.badge === b ? '' : b })}
                  className={`px-2 py-0.5 rounded-md font-mono text-[10px] border ${
                    draft.badge === b
                      ? 'bg-valtis-mint/20 border-valtis-mint/50 text-valtis-mint'
                      : 'bg-white/5 border-white/10 text-slate-400 hover:text-white'
                  }`}
                >
                  {b}
                </button>
              ))}
              <input
                value={draft.badge || ''}
                onChange={(e) => setDraft({ ...draft, badge: e.target.value })}
                placeholder="Своя метка..."
                maxLength={24}
                className="flex-1 min-w-[110px] px-2.5 py-1 rounded-lg bg-valtis-bg border border-valtis-cyan/25 font-mono text-white"
              />
            </div>
          </div>
        </div>

        {/* Footer Actions */}
        {err && (
          <div className="mx-4 mb-2 px-3 py-1.5 rounded-lg bg-rose-500/10 border border-rose-500/40 font-mono text-[11px] text-rose-300">
            {err}
          </div>
        )}
        <div className="px-4 py-3 border-t border-white/10 flex flex-wrap items-center justify-between gap-2 bg-black/40">
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              disabled={saving}
              onClick={() => void handleReset()}
              className="flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-white/5 hover:bg-rose-500/20 text-xs text-slate-300"
            >
              <RotateCcw className="w-3.5 h-3.5" />
              <span>Сбросить</span>
            </button>
            <Tooltip content="Копирует VPN-ключ с v_sep, v_font, v_color, v_badge (можно вставить в подписку)">
              <button
                type="button"
                disabled={saving}
                onClick={() => void handleCopyStyledURI()}
                className="flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-valtis-cyan/15 hover:bg-valtis-cyan/25 border border-valtis-cyan/35 text-xs text-valtis-cyan"
              >
                {copied ? <Check className="w-3.5 h-3.5 text-valtis-mint" /> : <Copy className="w-3.5 h-3.5" />}
                <span>{copied ? 'Ключ скопирован!' : 'Копировать ключ со стилем'}</span>
              </button>
            </Tooltip>
          </div>

          <button
            type="button"
            disabled={saving}
            onClick={() => void handleSave()}
            className="vt-btn vt-btn-primary px-4 py-1.5 text-xs"
          >
            Сохранить
          </button>
        </div>
      </div>
    </div>
  )
}
