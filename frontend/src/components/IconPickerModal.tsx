import React, { useEffect, useMemo, useRef, useState } from 'react'
import { ImagePlus, RotateCcw, Search, Sparkles, Upload, X } from 'lucide-react'
import { COUNTRIES, CountryFlagSVG, ICON_PRESETS, ServerIcon, stripFlagEmojis } from './ServerIcon'

interface IconPickerModalProps {
  open: boolean
  heading: string
  subtitle?: string
  autoCountry: string
  currentIcon: string
  lang: 'ru' | 'en'
  onSelect: (customIcon: string) => Promise<void> | void
  onClose: () => void
}

async function fileToResizedDataURI(file: File): Promise<string> {
  if (file.type === 'image/svg+xml') {
    if (file.size > 120 * 1024) {
      throw new Error('SVG too large (max 120 KB)')
    }
    const text = await file.text()
    const bytes = new TextEncoder().encode(text)
    let bin = ''
    for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i])
    return `img:data:image/svg+xml;base64,${btoa(bin)}`
  }

  const dataUrl = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result || ''))
    reader.onerror = () => reject(new Error('Failed to read image file'))
    reader.readAsDataURL(file)
  })

  const img = await new Promise<HTMLImageElement>((resolve, reject) => {
    const el = new Image()
    el.onload = () => resolve(el)
    el.onerror = () => reject(new Error('Unsupported or corrupted image'))
    el.src = dataUrl
  })

  const target = 128
  const canvas = document.createElement('canvas')
  canvas.width = target
  canvas.height = target
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('Canvas unavailable')

  // Center-crop cover fit for crisp square icon display
  const side = Math.min(img.width, img.height)
  const sx = (img.width - side) / 2
  const sy = (img.height - side) / 2
  ctx.imageSmoothingEnabled = true
  ctx.imageSmoothingQuality = 'high'
  ctx.drawImage(img, sx, sy, side, side, 0, 0, target, target)

  const png = canvas.toDataURL('image/png')
  if (png.length < 180_000) {
    return `img:${png}`
  }
  const webp = canvas.toDataURL('image/webp', 0.88)
  return `img:${webp}`
}

export const IconPickerModal: React.FC<IconPickerModalProps> = ({
  open,
  heading,
  subtitle,
  autoCountry,
  currentIcon,
  lang,
  onSelect,
  onClose,
}) => {
  const ru = lang !== 'en'
  const t = (r: string, e: string) => (ru ? r : e)

  const initialTab = currentIcon.startsWith('img:')
    ? 'upload'
    : currentIcon.startsWith('icon:')
      ? 'icons'
      : 'flags'

  const [mode, setMode] = useState<'flags' | 'icons' | 'upload'>(initialTab)
  const [query, setQuery] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [dragOver, setDragOver] = useState(false)
  const fileRef = useRef<HTMLInputElement | null>(null)

  useEffect(() => {
    if (!open) return
    setMode(currentIcon.startsWith('img:') ? 'upload' : currentIcon.startsWith('icon:') ? 'icons' : 'flags')
    setQuery('')
    setErr('')
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, currentIcon, onClose])

  const filteredCountries = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return COUNTRIES
    return COUNTRIES.filter(
      (c) =>
        c.code.toLowerCase().includes(q) ||
        c.ru.toLowerCase().includes(q) ||
        c.en.toLowerCase().includes(q),
    )
  }, [query])

  if (!open) return null

  const applyIcon = async (val: string) => {
    setBusy(true)
    setErr('')
    try {
      await onSelect(val)
      onClose()
    } catch (e: any) {
      setErr(String(e?.message || e))
    } finally {
      setBusy(false)
    }
  }

  const handleFile = async (file?: File | null) => {
    if (!file) return
    const isIcoName = file.name.toLowerCase().endsWith('.ico')
    if (!file.type.startsWith('image/') && !isIcoName) {
      setErr(t('Выберите изображение (PNG, JPG, WebP, SVG, ICO)', 'Please choose an image file (PNG, JPG, WebP, SVG, ICO)'))
      return
    }
    setBusy(true)
    setErr('')
    try {
      const encoded = await fileToResizedDataURI(file)
      await onSelect(encoded)
      onClose()
    } catch (e: any) {
      setErr(String(e?.message || e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Выбор иконки и флага"
        className="w-full max-w-xl rounded-2xl bg-white dark:bg-[#131A29] border border-slate-200 dark:border-white/[0.10] shadow-2xl overflow-hidden flex flex-col max-h-[85vh] vt-modal-enter"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header + Live Preview */}
        <div className="px-5 py-4 border-b border-slate-200 dark:border-white/[0.08] flex items-center justify-between gap-3">
          <div className="flex items-center gap-3 min-w-0">
            <ServerIcon country={autoCountry} customIcon={currentIcon} size="lg" />
            <div className="min-w-0">
              <h3 className="text-sm font-semibold truncate">
                {t('Иконка и флаг', 'Icon & Flag')}: {stripFlagEmojis(heading)}
              </h3>
              <p className="text-[11px] text-slate-500 dark:text-slate-400 truncate mt-0.5">
                {subtitle ||
                  t(
                    'Выберите флаг страны, готовую иконку или загрузите свою картинку',
                    'Pick a country flag, a vector icon, or upload your own image',
                  )}
              </p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="p-1.5 rounded-lg text-slate-400 hover:text-slate-900 dark:hover:text-white shrink-0"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        {/* Mode Switcher + Reset */}
        <div className="px-5 pt-3.5 pb-2 flex flex-wrap items-center justify-between gap-2">
          <div className="inline-flex rounded-xl p-1 bg-slate-100 dark:bg-[#0D131F] border border-slate-200/80 dark:border-white/[0.06]">
            <button
              onClick={() => setMode('flags')}
              className={`px-3 py-1.5 rounded-lg text-xs font-medium transition-colors ${
                mode === 'flags'
                  ? 'bg-white dark:bg-[#1C263B] text-slate-900 dark:text-white shadow-sm'
                  : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
              }`}
            >
              {t('Флаги стран', 'Country Flags')}
            </button>
            <button
              onClick={() => setMode('icons')}
              className={`flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium transition-colors ${
                mode === 'icons'
                  ? 'bg-white dark:bg-[#1C263B] text-slate-900 dark:text-white shadow-sm'
                  : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
              }`}
            >
              <Sparkles className="w-3.5 h-3.5" />
              <span>{t('Иконки', 'Icons')}</span>
            </button>
            <button
              onClick={() => setMode('upload')}
              className={`flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium transition-colors ${
                mode === 'upload'
                  ? 'bg-white dark:bg-[#1C263B] text-slate-900 dark:text-white shadow-sm'
                  : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
              }`}
            >
              <ImagePlus className="w-3.5 h-3.5" />
              <span>{t('Своя картинка', 'Custom Image')}</span>
            </button>
          </div>

          {currentIcon && (
            <button
              onClick={() => void applyIcon('')}
              disabled={busy}
              className="flex items-center gap-1.5 px-2.5 py-1.5 rounded-xl text-xs font-medium bg-slate-100 dark:bg-[#1A2334] hover:bg-slate-200 dark:hover:bg-[#222E44] text-slate-600 dark:text-slate-300 transition-colors"
            >
              <RotateCcw className="w-3.5 h-3.5" />
              <span>{t('Авто', 'Auto')}</span>
            </button>
          )}
        </div>

        {err && (
          <div className="mx-5 mt-1 px-3 py-2 rounded-xl text-xs bg-rose-50 dark:bg-rose-500/10 text-rose-600 dark:text-rose-300 border border-rose-200 dark:border-rose-500/20">
            {err}
          </div>
        )}

        {/* Body */}
        <div className="p-5 pt-2 overflow-y-auto flex-1 min-h-[260px]">
          {mode === 'flags' && (
            <div className="space-y-3">
              <div className="relative">
                <Search className="w-3.5 h-3.5 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" />
                <input
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder={t('Поиск страны: Германия, США, NL, FI...', 'Search country: Germany, US, NL, FI...')}
                  className="w-full pl-8 pr-3 py-2 text-xs rounded-xl bg-slate-50 dark:bg-[#0B101A] border border-slate-200 dark:border-white/[0.08] focus:border-teal-400 select-text"
                />
              </div>

              <div className="grid grid-cols-2 sm:grid-cols-3 gap-1.5">
                {filteredCountries.map((c) => {
                  const active = currentIcon === `flag:${c.code}` || (!currentIcon && autoCountry === c.code)
                  return (
                    <button
                      key={c.code}
                      onClick={() => void applyIcon(`flag:${c.code}`)}
                      disabled={busy}
                      className={`flex items-center gap-2.5 px-2.5 py-2 rounded-xl border text-left transition-all ${
                        active
                          ? 'bg-teal-500/15 border-teal-400/50 text-teal-700 dark:text-teal-200'
                          : 'bg-slate-50/70 dark:bg-[#0D131F] border-transparent hover:border-slate-200 dark:hover:border-white/[0.12] hover:bg-slate-100 dark:hover:bg-[#172133]'
                      }`}
                    >
                      <CountryFlagSVG code={c.code} size="sm" />
                      <div className="min-w-0">
                        <div className="text-xs font-medium truncate">{ru ? c.ru : c.en}</div>
                        <div className="text-[10px] font-mono text-slate-500 dark:text-slate-400">{c.code}</div>
                      </div>
                    </button>
                  )
                })}
              </div>
              {filteredCountries.length === 0 && (
                <div className="text-center text-xs text-slate-500 py-8">
                  {t('Страна не найдена', 'No matching country')}
                </div>
              )}
            </div>
          )}

          {mode === 'icons' && (
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-2 pt-1">
              {ICON_PRESETS.map((preset) => {
                const active = currentIcon === `icon:${preset.id}`
                const IconComp = preset.Icon
                return (
                  <button
                    key={preset.id}
                    onClick={() => void applyIcon(`icon:${preset.id}`)}
                    disabled={busy}
                    className={`flex flex-col items-center justify-center gap-2 p-3 rounded-xl border transition-all ${
                      active
                        ? 'bg-teal-500/15 border-teal-400/50'
                        : 'bg-slate-50/70 dark:bg-[#0D131F] border-transparent hover:border-slate-200 dark:hover:border-white/[0.12] hover:bg-slate-100 dark:hover:bg-[#172133]'
                    }`}
                  >
                    <span
                      className={`w-9 h-9 rounded-xl border flex items-center justify-center ${preset.bg} ${preset.fg}`}
                    >
                      <IconComp className="w-4 h-4" />
                    </span>
                    <span className="text-xs font-medium">{ru ? preset.ru : preset.en}</span>
                  </button>
                )
              })}
            </div>
          )}

          {mode === 'upload' && (
            <div className="pt-1 space-y-3">
              <input
                ref={fileRef}
                type="file"
                accept="image/png,image/jpeg,image/webp,image/svg+xml,image/x-icon,.png,.jpg,.jpeg,.webp,.svg,.ico"
                className="hidden"
                onChange={(e) => void handleFile(e.target.files?.[0])}
              />
              <div
                onDragOver={(e) => {
                  e.preventDefault()
                  setDragOver(true)
                }}
                onDragLeave={() => setDragOver(false)}
                onDrop={(e) => {
                  e.preventDefault()
                  setDragOver(false)
                  void handleFile(e.dataTransfer.files?.[0])
                }}
                onClick={() => fileRef.current?.click()}
                className={`rounded-2xl border-2 border-dashed p-8 text-center cursor-pointer transition-all space-y-3 ${
                  dragOver
                    ? 'border-teal-400 bg-teal-500/10'
                    : 'border-slate-300 dark:border-slate-700 hover:border-teal-400/70 bg-slate-50/60 dark:bg-[#0D131F]'
                }`}
              >
                <div className="w-12 h-12 rounded-2xl mx-auto bg-teal-500/15 text-teal-500 dark:text-teal-400 flex items-center justify-center">
                  <Upload className="w-5 h-5" />
                </div>
                <div>
                  <div className="text-sm font-semibold">
                    {t('Перетащите картинку сюда или нажмите для выбора', 'Drop an image here or click to browse')}
                  </div>
                  <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">
                    {t(
                      'PNG (с прозрачностью), JPG, WebP, SVG, ICO. Автоматически обрежется в четкую квадратную иконку 128x128 и сохранится даже после обновления подписки.',
                      'PNG (with transparency), JPG, WebP, SVG, or ICO. Automatically resized to a crisp 128x128 square icon and preserved across subscription refreshes.',
                    )}
                  </p>
                </div>
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
