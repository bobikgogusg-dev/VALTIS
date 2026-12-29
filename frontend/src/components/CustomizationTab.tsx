import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Bookmark, Check, Download, FolderHeart, Image as ImageIcon, Layout, Lock, Palette, RotateCcw, Save, Search, ShieldCheck, SlidersHorizontal, Sparkles, Trash2, Upload } from 'lucide-react'
import {
  ApplyUserPreset,
  DeleteUserPreset,
  ExportLocationOverridesJSON,
  GetCustomWallpaperThumbDataURLByID,
  GetCustomizationMode,
  GetSubscriptions,
  GetUserPresets,
  ImportLocationOverridesJSON,
  ResetToSafeDefaults,
  SaveUserPreset,
  SetCustomizationMode,
  SetLocationClickAction,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { PresetApplyReport, Subscription, UserPreset } from '../../wailsjs/valtis-next/backend/core/models'
import type { ModeState } from '../../wailsjs/valtis-next/backend/custom/models'
import { resolveEffectiveTheme, useAppearanceStore } from '../stores/useAppearanceStore'
import { useNotificationsStore } from '../stores/useNotificationsStore'
import { useServersStore } from '../stores/useServersStore'
import { useSettingsStore } from '../stores/useSettingsStore'
import { pushToast } from '../stores/useToastStore'
import {
  getWallpaperThumbUrl,
  isCustomWallpaperId,
  WALLPAPER_CATEGORIES,
  WALLPAPER_COUNT_2D,
  WALLPAPER_COUNT_3D,
  WALLPAPER_PRESETS,
  type WallpaperCategory,
} from '../data/wallpapers'
import { getProceduralThumbDataURL } from '../utils/proceduralWallpapers'
import { ToggleSwitch } from './ui/Controls'
import { PING_DISPLAY_STYLE_OPTIONS } from './PingTest'

const ACCENT_PRESETS = [
  { hex: '#00FFFF', label: 'Cyan (VALTIS)' },
  { hex: '#10B981', label: 'Emerald' },
  { hex: '#8B5CF6', label: 'Violet' },
  { hex: '#F59E0B', label: 'Amber' },
  { hex: '#F43F5E', label: 'Rose' },
]

const THEME_PRESETS = [
  { id: 'obsidian', label: 'Obsidian', swatch: '#090B0E', desc: 'Классический глубокий темный' },
  { id: 'midnight', label: 'Midnight', swatch: '#08101C', desc: 'Холодный синий графит' },
  { id: 'carbon', label: 'Carbon', swatch: '#111214', desc: 'Нейтральный матовый карбон' },
  { id: 'slate', label: 'Slate', swatch: '#0F172A', desc: 'Мягкий контрастный сланец' },
  { id: 'amoled', label: 'AMOLED', swatch: '#000000', desc: 'Абсолютный черный для OLED' },
]

const CORNER_RADIUS_OPTIONS = [
  { id: 'sharp', label: 'Строгие (Sharp)', desc: 'Минимальные скругления' },
  { id: 'rounded', label: 'Стандарт (Rounded)', desc: 'Сбалансированные углы' },
  { id: 'soft', label: 'Мягкие (Soft)', desc: 'Плавные карточки и кнопки' },
]

const CLICK_ACTION_OPTIONS = [
  {
    id: 'switch_when_connected',
    label: '1 клик выбирает; при вкл. VPN переключает (по умолчанию)',
    desc: 'Когда VPN выключен, клик просто выбирает локацию (включение кнопкой «Подключить»); если VPN уже включен, клик по другой локации сразу переключает ее.',
  },
  {
    id: 'always_connect',
    label: '1 клик сразу подключает и переключает',
    desc: 'Клик по серверу мгновенно запускает VPN даже из выключенного состояния.',
  },
  {
    id: 'select_only',
    label: '1 клик только выбирает (2 клика подключают)',
    desc: 'Клик только выделяет локацию даже при включенном VPN; переключение по двойному клику или кнопке.',
  },
]

const PING_ERROR_STYLES = [
  { id: 'question', label: 'Значок «?» (по умолчанию)', desc: 'Компактный «?» · клик сразу перепроверяет узел' },
  { id: 'na', label: 'Текст «Н/Д»', desc: 'Классическая подпись недоступности' },
]

const BELL_BADGE_STYLES = [
  { id: 'exclamation', label: 'Знак «!» (по умолчанию)', desc: 'Заметный значок «!» на колокольчике' },
  { id: 'count', label: 'Счетчик (1, 2...)', desc: 'Количество объявлений от владельца' },
  { id: 'dot', label: 'Компактная точка', desc: 'Аккуратный пульсирующий индикатор' },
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
  const [presets, setPresets] = useState<UserPreset[]>([])
  const [subs, setSubs] = useState<Subscription[]>([])
  const [presetName, setPresetName] = useState('')
  const [presetDesc, setPresetDesc] = useState('')
  const [presetTargetSub, setPresetTargetSub] = useState('')
  const [applyReport, setApplyReport] = useState<PresetApplyReport | null>(null)

  const appearance = useAppearanceStore((s) => s.appearance)
  const customWallpapers = useAppearanceStore((s) => s.customWallpapers)
  const syncCustomWallpapers = useAppearanceStore((s) => s.syncCustomWallpapers)
  const updateAppearance = useAppearanceStore((s) => s.update)
  const syncAppearance = useAppearanceStore((s) => s.sync)
  const resetAppearance = useAppearanceStore((s) => s.reset)
  const uploadCustomWallpaper = useAppearanceStore((s) => s.uploadCustomWallpaper)
  const deleteCustomWallpaperById = useAppearanceStore((s) => s.deleteCustomWallpaperById)
  const clientSettings = useSettingsStore((s) => s.settings)
  const syncClientSettings = useSettingsStore((s) => s.sync)
  const [accentDraft, setAccentDraft] = useState(appearance.accentColor || '#00FFFF')
  const [expiryLabelDraft, setExpiryLabelDraft] = useState(appearance.expiryLabel || '')
  const [expiryWarnDraft, setExpiryWarnDraft] = useState(appearance.expiryWarnDays || 7)
  const [wpView, setWpView] = useState<'all' | '3d' | '2d' | 'custom'>('all')
  const [wpCategory, setWpCategory] = useState<WallpaperCategory>('all')
  const [wpSearch, setWpSearch] = useState('')
  const [customThumbMap, setCustomThumbMap] = useState<Record<string, string>>({})
  const [wpDimmingDraft, setWpDimmingDraft] = useState<number>(appearance.wallpaperDimming ?? 56)
  const [wpGlassDraft, setWpGlassDraft] = useState<number>(appearance.wallpaperGlassOpacity ?? 68)
  const [wpBlurDraft, setWpBlurDraft] = useState<number>(appearance.wallpaperBlur ?? 2)
  const [uploadingWp, setUploadingWp] = useState(false)
  const wpFileInputRef = useRef<HTMLInputElement | null>(null)
  const debounceRef = useRef<number | null>(null)
  const pendingPatchRef = useRef<Partial<typeof appearance>>({})
  const inflightThumbsRef = useRef<Set<string>>(new Set())

  useEffect(() => {
    void syncCustomWallpapers()
  }, [syncCustomWallpapers])

  // Codex #12: Fetch ONLY lightweight ~6-12 KB Go JPEG thumbnails while on "Кастомные",
  // deduplicate requests, and release references immediately when leaving the tab!
  useEffect(() => {
    if (wpView !== 'custom') {
      setCustomThumbMap((prev) => (Object.keys(prev).length > 0 ? {} : prev))
      inflightThumbsRef.current.clear()
      return
    }
    if (customWallpapers.length === 0) return
    let cancelled = false
    void (async () => {
      for (const item of customWallpapers) {
        if (cancelled) return
        if (inflightThumbsRef.current.has(item.id)) continue
        inflightThumbsRef.current.add(item.id)
        const url = await GetCustomWallpaperThumbDataURLByID(item.id).catch(() => '')
        if (!cancelled && url) {
          setCustomThumbMap((prev) => (prev[item.id] === url ? prev : { ...prev, [item.id]: url }))
        }
      }
    })()
    return () => {
      cancelled = true
    }
  }, [wpView, customWallpapers])

  useEffect(() => {
    setWpDimmingDraft(appearance.wallpaperDimming ?? 56)
    setWpGlassDraft(appearance.wallpaperGlassOpacity ?? 68)
    setWpBlurDraft(appearance.wallpaperBlur ?? 2)
  }, [appearance.wallpaperDimming, appearance.wallpaperGlassOpacity, appearance.wallpaperBlur])

  const handleUploadWallpaperFile = async (file: File | null) => {
    if (!file) return
    if (file.size > 12 * 1024 * 1024) {
      pushToast({ kind: 'error', message: 'Размер обоев превышает лимит 12 МБ' })
      return
    }
    setUploadingWp(true)
    try {
      const dataUrl = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader()
        reader.onload = () => resolve(String(reader.result || ''))
        reader.onerror = () => reject(new Error('Не удалось прочитать файл'))
        reader.readAsDataURL(file)
      })
      const res = await uploadCustomWallpaper(file.name, dataUrl)
      if (!res.ok) {
        pushToast({ kind: 'error', message: res.error || 'Не удалось загрузить обои' })
      } else {
        setWpView('custom')
        pushToast({ kind: 'success', message: `Загружен свой фон «${file.name}»` })
      }
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
    } finally {
      setUploadingWp(false)
    }
  }

  useEffect(() => {
    setAccentDraft(appearance.accentColor || '#00FFFF')
  }, [appearance.accentColor])

  useEffect(() => {
    setExpiryLabelDraft(appearance.expiryLabel || '')
  }, [appearance.expiryLabel])

  useEffect(() => {
    setExpiryWarnDraft(appearance.expiryWarnDays || 7)
  }, [appearance.expiryWarnDays])

  const flushPendingAppearancePatch = useCallback(() => {
    if (debounceRef.current !== null) {
      window.clearTimeout(debounceRef.current)
      debounceRef.current = null
    }
    const patch = pendingPatchRef.current
    if (Object.keys(patch).length > 0) {
      pendingPatchRef.current = {}
      void updateAppearance(patch)
    }
  }, [updateAppearance])

  const cancelPendingAppearancePatch = useCallback(() => {
    if (debounceRef.current !== null) {
      window.clearTimeout(debounceRef.current)
      debounceRef.current = null
    }
    pendingPatchRef.current = {}
  }, [])

  // Codex #16: Flush any pending merged slider patches on unmount so leaving the tab never discards preferences
  useEffect(() => {
    return () => {
      flushPendingAppearancePatch()
    }
  }, [flushPendingAppearancePatch])

  const scheduleAppearancePatch = (patch: Partial<typeof appearance>) => {
    pendingPatchRef.current = { ...pendingPatchRef.current, ...patch }
    if (debounceRef.current !== null) window.clearTimeout(debounceRef.current)
    debounceRef.current = window.setTimeout(() => {
      flushPendingAppearancePatch()
    }, 240)
  }

  const syncAllClientStores = async () => {
    await Promise.all([
      syncAppearance(),
      useServersStore.getState().sync(),
      useSettingsStore.getState().sync(),
      useNotificationsStore.getState().sync(),
    ])
  }

  const load = useCallback(async () => {
    try {
      const [modeSt, ps, subList] = await Promise.all([
        GetCustomizationMode(),
        GetUserPresets().catch(() => []),
        GetSubscriptions().catch(() => []),
      ])
      setState(modeSt)
      setPresets(ps || [])
      setSubs(subList || [])
    } catch {}
  }, [])

  const handleSavePreset = async () => {
    if (!presetName.trim()) return
    setMsg('')
    try {
      const next = await SaveUserPreset(presetName.trim(), presetDesc.trim())
      setPresets(next || [])
      setPresetName('')
      setPresetDesc('')
      pushToast({ kind: 'info', message: 'Пресет настроек и кастомизации сохранен' })
    } catch (e: unknown) {
      setMsg(e instanceof Error ? e.message : String(e))
    }
  }

  const handleApplyPreset = async (id: string) => {
    setMsg('')
    setApplyReport(null)
    try {
      const rep = await ApplyUserPreset(id, presetTargetSub)
      setApplyReport(rep)
      await syncAllClientStores()
      pushToast({
        kind: rep.skippedLocked?.length ? 'warn' : 'info',
        message: rep.skippedLocked?.length
          ? `Пресет «${rep.presetName}» применен частично (${rep.skippedLocked.length} под запретом владельца)`
          : `Пресет «${rep.presetName}» полностью применен`,
      })
    } catch (e: unknown) {
      setMsg(e instanceof Error ? e.message : String(e))
    }
  }

  const handleDeletePreset = async (id: string) => {
    try {
      const next = await DeleteUserPreset(id)
      setPresets(next || [])
    } catch (e: unknown) {
      setMsg(e instanceof Error ? e.message : String(e))
    }
  }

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
      await syncAllClientStores()
      await load()
      setMsg('Применены безопасные дефолты: Smart routing, DoH+AdBlock, Auto-Switch, Kill Switch OFF (для Smart/RU-Direct), Split OFF, Sub 12ч.')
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
      await syncAllClientStores()
      setMsg('Переименования, теги, группы и порядок успешно импортированы.')
    } catch (e: unknown) {
      setMsg(e instanceof Error ? e.message : String(e))
    }
  }

  const wallpaperEnabled = Boolean(appearance.wallpaperEnabled)
  const activeWpId = appearance.wallpaperId || 'valtis-obsidian-peaks'
  const isWallpaperOn = wallpaperEnabled && activeWpId !== 'none'
  const glassEnabled = appearance.wallpaperGlassEnabled !== false
  const transparencyPct = Math.max(5, Math.min(75, 100 - wpGlassDraft))
  const syncThemeOn = appearance.wallpaperSyncTheme !== false
  const effectiveThemeInfo = resolveEffectiveTheme(appearance)
  const effectiveSyncActive = effectiveThemeInfo.syncActive
  const dimensionPool = useMemo(() => {
    if (wpView === '3d') return WALLPAPER_PRESETS.filter((w) => w.dimension === '3d')
    if (wpView === '2d') return WALLPAPER_PRESETS.filter((w) => w.dimension === '2d')
    return WALLPAPER_PRESETS
  }, [wpView])

  const visibleCategories = useMemo(() => {
    return WALLPAPER_CATEGORIES.filter((cat) => {
      if (cat.id === 'all') return true
      if (wpView === '3d') return cat.dimension === '3d'
      if (wpView === '2d') return cat.dimension === '2d'
      return true
    }).map((cat) => ({
      ...cat,
      count: cat.id === 'all' ? dimensionPool.length : dimensionPool.filter((w) => w.category === cat.id).length,
    }))
  }, [wpView, dimensionPool])

  const filteredWallpapers = useMemo(() => {
    const q = wpSearch.trim().toLowerCase()
    return dimensionPool.filter((w) => {
      if (wpCategory !== 'all' && w.category !== wpCategory) return false
      if (!q) return true
      return w.name.toLowerCase().includes(q) || w.subtitle.toLowerCase().includes(q)
    })
  }, [dimensionPool, wpCategory, wpSearch])

  const activeUiMode = (appearance.uiMode === 'expanded' ? 'expanded' : 'minimal') as 'minimal' | 'expanded'

  return (
    <div className="space-y-5 text-xs">
      {/* Interface View Mode Selector: Minimalist (Default) vs Maximally Expanded (Pro) */}
      <section className="vt-panel rounded-xl p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm font-semibold text-[#F8FAFC]">
            <Layout className="w-4 h-4 text-[var(--valtis-primary)]" strokeWidth={1.7} />
            <span>Вид интерфейса VALTIS</span>
          </div>
          <span className="px-2 py-0.5 rounded-full bg-[rgb(var(--valtis-primary-rgb)/0.14)] border border-[rgb(var(--valtis-primary-rgb)/0.4)] text-[10px] font-mono text-[var(--valtis-primary)]">
            {activeUiMode === 'minimal' ? 'Минималистичный (по умолчанию)' : 'Максимально расширенный (Профи)'}
          </span>
        </div>
        <p className="text-[11px] text-[#B8C6D8] leading-relaxed">
          Оба вида заранее настроены для комфортной работы. Переключение мгновенно меняет интерфейс (также доступно в 1 клик в верхней шапке) и не сбрасывает ваши ключи, фон и детальные настройки панелей.
        </p>
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
          <button
            type="button"
            aria-pressed={activeUiMode === 'minimal'}
            onClick={() => void updateAppearance({ uiMode: 'minimal' })}
            className={`p-3.5 rounded-xl border text-left transition-all space-y-1.5 ${
              activeUiMode === 'minimal'
                ? 'bg-[rgb(var(--valtis-primary-rgb)/0.14)] border-[rgb(var(--valtis-primary-rgb)/0.55)] text-[#F8FAFC]'
                : 'bg-[#0B0E13] border-white/10 text-[#B8C6D8] hover:text-[#F8FAFC] hover:border-white/20'
            }`}
          >
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-semibold text-[#F8FAFC]">Минималистичный</span>
              <span className="text-[10px] font-mono px-1.5 py-0.5 rounded bg-white/[0.07] text-[#C4CFDD]">По умолчанию</span>
            </div>
            <div className="text-[11px] text-[#B8C6D8] leading-snug">
              Крупная сбалансированная кнопка подключения, карточка локации, компактный туннель, одна чистая строка действий с выбором режима пинга, поиск, квоты и 14 основных разделов настроек (+4 дополнительных).
            </div>
          </button>

          <button
            type="button"
            aria-pressed={activeUiMode === 'expanded'}
            onClick={() => void updateAppearance({ uiMode: 'expanded' })}
            className={`p-3.5 rounded-xl border text-left transition-all space-y-1.5 ${
              activeUiMode === 'expanded'
                ? 'bg-[rgb(var(--valtis-primary-rgb)/0.14)] border-[rgb(var(--valtis-primary-rgb)/0.55)] text-[#F8FAFC]'
                : 'bg-[#0B0E13] border-white/10 text-[#B8C6D8] hover:text-[#F8FAFC] hover:border-white/20'
            }`}
          >
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-semibold text-[#F8FAFC]">Максимально расширенный (Профи)</span>
              <span className="text-[10px] font-mono px-1.5 py-0.5 rounded bg-white/[0.07] text-[#C4CFDD]">Все инструменты</span>
            </div>
            <div className="text-[11px] text-[#B8C6D8] leading-snug">
              3D/2D-карта маршрута, счетчики трафика, проверка Exit IP и сервисов, панель ТСПУ, 2-я строка пинга, хештеги, фильтры протоколов, статус-бар и все 18 разделов настроек.
            </div>
          </button>
        </div>
      </section>

      {/* Curated 58 VALTIS Wallpapers (3D: 43, 2D 8K: 15) + Dedicated Custom Tab */}
      <section className="vt-panel rounded-xl p-4 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm font-semibold text-[#F8FAFC]">
            <ImageIcon className="w-4 h-4 text-[var(--valtis-primary)]" strokeWidth={1.7} />
            <span>Фоны и пейзажи VALTIS ({WALLPAPER_PRESETS.length})</span>
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            {/* Top-level All / 3D / 2D / Custom Switcher */}
            <div className="inline-flex flex-wrap rounded-lg bg-[#0B0E13] border border-white/10 p-0.5">
              <button
                type="button"
                onClick={() => {
                  setWpView('all')
                  setWpCategory('all')
                }}
                className={`px-2.5 py-1 rounded-md text-[11px] transition-colors ${
                  wpView === 'all'
                    ? 'bg-[rgb(var(--valtis-primary-rgb)/0.20)] text-[#F8FAFC] font-medium'
                    : 'text-[#B8C6D8] hover:text-[#F8FAFC]'
                }`}
              >
                Все ({WALLPAPER_PRESETS.length})
              </button>
              <button
                type="button"
                onClick={() => {
                  setWpView('3d')
                  setWpCategory('all')
                }}
                className={`px-2.5 py-1 rounded-md text-[11px] transition-colors ${
                  wpView === '3d'
                    ? 'bg-[rgb(var(--valtis-primary-rgb)/0.20)] text-[#F8FAFC] font-medium'
                    : 'text-[#B8C6D8] hover:text-[#F8FAFC]'
                }`}
              >
                3D ({WALLPAPER_COUNT_3D})
              </button>
              <button
                type="button"
                onClick={() => {
                  setWpView('2d')
                  setWpCategory('all')
                }}
                className={`px-2.5 py-1 rounded-md text-[11px] transition-colors ${
                  wpView === '2d'
                    ? 'bg-[rgb(var(--valtis-primary-rgb)/0.20)] text-[#F8FAFC] font-medium'
                    : 'text-[#B8C6D8] hover:text-[#F8FAFC]'
                }`}
              >
                2D ({WALLPAPER_COUNT_2D})
              </button>
              <button
                type="button"
                onClick={() => setWpView('custom')}
                className={`inline-flex items-center gap-1 px-2.5 py-1 rounded-md text-[11px] transition-colors ${
                  wpView === 'custom'
                    ? 'bg-[rgb(var(--valtis-primary-rgb)/0.20)] text-[#F8FAFC] font-medium'
                    : 'text-[#B8C6D8] hover:text-[#F8FAFC]'
                }`}
              >
                <FolderHeart className="w-3.5 h-3.5" strokeWidth={1.7} />
                <span>Кастомные ({customWallpapers.length}/10)</span>
              </button>
            </div>
            <button
              type="button"
              disabled={uploadingWp || customWallpapers.length >= 10}
              onClick={() => wpFileInputRef.current?.click()}
              className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg bg-[rgb(var(--valtis-primary-rgb)/0.16)] hover:bg-[rgb(var(--valtis-primary-rgb)/0.25)] border border-[rgb(var(--valtis-primary-rgb)/0.45)] text-[11px] font-medium text-[#F8FAFC] disabled:opacity-45"
            >
              <Upload className="w-3.5 h-3.5 text-[var(--valtis-primary)]" strokeWidth={1.7} />
              <span>{uploadingWp ? 'Загрузка...' : 'Загрузить'}</span>
            </button>
            <input
              ref={wpFileInputRef}
              type="file"
              accept=".webp,.jpg,.jpeg,.png,image/webp,image/jpeg,image/png"
              tabIndex={-1}
              aria-hidden="true"
              className="sr-only"
              onChange={(e) => {
                const f = e.target.files?.[0] || null
                e.target.value = ''
                void handleUploadWallpaperFile(f)
              }}
            />
          </div>
        </div>

        {/* Master Wallpaper On/Off + Auto-Theme Sync + GPU Performance Controls */}
        <div className="divide-y divide-white/[0.06] rounded-lg border border-white/[0.08] vt-panel-inset">
          <div className="px-3.5 py-2.5 flex items-center justify-between gap-3">
            <div className="min-w-0">
              <div className="text-[#F1F5F9] font-medium flex items-center gap-1.5">
                <ImageIcon className="w-3.5 h-3.5 text-[var(--valtis-primary)] shrink-0" strokeWidth={1.7} />
                <span>Показывать фон интерфейса</span>
              </div>
              <div className="text-[10px] text-[#B8C6D8] mt-0.5">
                По умолчанию выключено (строгий однотонный интерфейс с нулевой нагрузкой на GPU). Включите или выберите любой фон ниже: последний выбор сохраняется.
              </div>
            </div>
            <ToggleSwitch
              checked={isWallpaperOn}
              ariaLabel="Показывать фон интерфейса"
              onChange={(v) => {
                cancelPendingAppearancePatch()
                if (v) {
                  void updateAppearance({
                    wallpaperEnabled: true,
                    wallpaperId: activeWpId === 'none' ? 'valtis-obsidian-peaks' : activeWpId,
                  })
                } else {
                  void updateAppearance({ wallpaperEnabled: false })
                }
              }}
            />
          </div>
          <div className="px-3.5 py-2.5 flex items-center justify-between gap-3">
            <div className="min-w-0">
              <div className="text-[#F1F5F9] font-medium flex items-center gap-1.5">
                <SlidersHorizontal className="w-3.5 h-3.5 text-[var(--valtis-primary)] shrink-0" strokeWidth={1.7} />
                <span>Прозрачность панелей (Obsidian Glass)</span>
                {!isWallpaperOn && (
                  <span className="px-1.5 py-0.5 rounded bg-white/[0.06] border border-white/10 text-[9px] font-mono text-[#94A3B8]">
                    при вкл. фоне
                  </span>
                )}
              </div>
              <div className="text-[10px] text-[#B8C6D8] mt-0.5">
                Включена по умолчанию и работает только при активном фоне. Выключите, если нужны плотные непрозрачные панели, или настройте силу прозрачности ниже.
              </div>
            </div>
            <ToggleSwitch
              checked={glassEnabled}
              ariaLabel="Прозрачность панелей"
              onChange={(v) => {
                cancelPendingAppearancePatch()
                void updateAppearance({ wallpaperGlassEnabled: v })
              }}
            />
          </div>
          <div className="px-3.5 py-2.5 flex items-center justify-between gap-3">
            <div className="min-w-0">
              <div className="text-[#F1F5F9] font-medium flex items-center gap-1.5">
                <Sparkles className="w-3.5 h-3.5 text-[var(--valtis-primary)] shrink-0" strokeWidth={1.7} />
                <span>Подстраивать тему и акцент под фон</span>
              </div>
              <div className="text-[10px] text-[#B8C6D8] mt-0.5">
                Каждый из {WALLPAPER_PRESETS.length} фонов (3D: {WALLPAPER_COUNT_3D}, 2D: {WALLPAPER_COUNT_2D}) автоматически подбирает гармоничную палитру и акцент (ручные настройки темы сохраняются и вернутся после отключения).
              </div>
            </div>
            <ToggleSwitch
              checked={syncThemeOn}
              ariaLabel="Подстраивать тему и акцент под фон"
              onChange={(v) => void updateAppearance({ wallpaperSyncTheme: v })}
            />
          </div>
          <div className="px-3.5 py-2.5 flex items-center justify-between gap-3">
            <div className="min-w-0">
              <div className="text-[#F1F5F9] font-medium">Режим экономии GPU (без размытия blur)</div>
              <div className="text-[10px] text-[#B8C6D8] mt-0.5">
                Отключает backdrop-filter на панелях для максимальной плавности на слабых ПК; в RAM всегда хранится только 1 активный фон.
              </div>
            </div>
            <ToggleSwitch
              checked={Boolean(appearance.wallpaperPerformanceMode)}
              ariaLabel="Режим экономии GPU"
              onChange={(v) => void updateAppearance({ wallpaperPerformanceMode: v })}
            />
          </div>
        </div>

        {wpView !== 'custom' ? (
          <>
            {/* Category Filter Bar + Compact Search */}
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-1.5">
                {visibleCategories.length > 2 &&
                  visibleCategories.map((cat) => {
                    const active = wpCategory === cat.id
                    return (
                      <button
                        key={cat.id}
                        type="button"
                        onClick={() => setWpCategory(cat.id)}
                        className={`px-2.5 py-1 rounded-md border text-[11px] transition-colors ${
                          active
                            ? 'bg-[rgb(var(--valtis-primary-rgb)/0.16)] border-[rgb(var(--valtis-primary-rgb)/0.50)] text-[#F8FAFC] font-medium'
                            : 'bg-[#0B0E13] border-white/10 text-[#B8C6D8] hover:text-[#F8FAFC]'
                        }`}
                      >
                        {cat.label} ({cat.count})
                      </button>
                    )
                  })}
                {wpView === '2d' && (
                  <span className="text-[11px] text-[#B8C6D8]">
                    2D Минимал 8K: {WALLPAPER_COUNT_2D} легких векторных фонов без нагрузки на диск и RAM
                  </span>
                )}
              </div>
              <div className="relative w-full sm:w-44">
                <Search className="w-3.5 h-3.5 text-[#94A3B8] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                <input
                  type="text"
                  value={wpSearch}
                  onChange={(e) => setWpSearch(e.target.value)}
                  placeholder="Поиск фона..."
                  aria-label="Поиск фона"
                  className="w-full pl-8 pr-2.5 py-1 rounded-md bg-[#0B0E13] border border-white/10 text-[11px] text-[#F1F5F9] placeholder:text-[#94A3B8] focus:outline-none focus:border-[rgb(var(--valtis-primary-rgb)/0.65)]"
                />
              </div>
            </div>

            {/* Wallpaper Cards Grid (scrollable cleanly so 58 cards stay ergonomic) */}
            <div className="max-h-[430px] overflow-y-auto pr-1 grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 gap-2.5">
              {/* No Wallpaper (Solid Theme): shown in default "Все" view */}
              {wpView === 'all' && wpCategory === 'all' && !wpSearch.trim() && (
                <button
                  type="button"
                  onClick={() => {
                    cancelPendingAppearancePatch()
                    void updateAppearance({ wallpaperEnabled: false })
                  }}
                  className={`group relative rounded-lg overflow-hidden border text-left transition-all ${
                    !isWallpaperOn
                      ? 'border-[var(--valtis-primary)] ring-1 ring-[rgb(var(--valtis-primary-rgb)/0.50)]'
                      : 'border-white/10 hover:border-white/25'
                  }`}
                >
                  <div className="h-20 w-full bg-gradient-to-br from-[#090B0E] via-[#11151B] to-[#171C24] flex items-center justify-center">
                    <span className="text-[10px] font-mono text-[#B8C6D8]">Чистый цвет</span>
                  </div>
                  <div className="p-2 bg-[#0B0E13]/95">
                    <div className="text-[11px] font-medium text-[#F1F5F9] truncate">Без фона (выкл)</div>
                    <div className="text-[9px] text-[#94A3B8] truncate">По умолчанию · строгий UI</div>
                  </div>
                  {!isWallpaperOn && (
                    <span className="absolute top-1.5 right-1.5 w-5 h-5 rounded-full bg-[var(--valtis-primary)] text-[#061014] flex items-center justify-center">
                      <Check className="w-3 h-3" strokeWidth={2.5} />
                    </span>
                  )}
                </button>
              )}

              {/* Curated VALTIS 3D & 2D Wallpapers */}
              {filteredWallpapers.map((wp) => {
                const active = isWallpaperOn && activeWpId === wp.id
                const thumb = wp.kind === 'procedural' ? getProceduralThumbDataURL(wp.id) : getWallpaperThumbUrl(wp.id)
                return (
                <button
                  key={wp.id}
                  type="button"
                  onClick={() => {
                    cancelPendingAppearancePatch()
                    void updateAppearance({
                      wallpaperEnabled: true,
                      wallpaperId: wp.id,
                      wallpaperDimming: wp.defaultDimming,
                    })
                  }}
                  className={`group relative rounded-lg overflow-hidden border text-left transition-all ${
                    active
                      ? 'border-[var(--valtis-primary)] ring-1 ring-[rgb(var(--valtis-primary-rgb)/0.50)]'
                      : 'border-white/10 hover:border-white/25'
                  }`}
                >
                    <div className="relative h-20 w-full overflow-hidden bg-[#090B0E]">
                      {thumb && (
                        <img
                          src={thumb}
                          alt={wp.name}
                          loading="lazy"
                          decoding="async"
                          className="w-full h-full object-cover transition-transform duration-300 group-hover:scale-105"
                          style={{ objectPosition: wp.position }}
                        />
                      )}
                      <div className="absolute inset-0 bg-gradient-to-t from-black/55 via-transparent to-transparent" />
                      {wp.badge && (
                        <span
                          className={`absolute top-1.5 left-1.5 px-1.5 py-0.5 rounded bg-black/75 border text-[8px] font-mono font-semibold ${
                            wp.flagship
                              ? 'border-[#63E6EA]/60 text-[#63E6EA]'
                              : wp.dimension === '2d'
                                ? 'border-[#C4B5FD]/50 text-[#E9D5FF]'
                                : wp.badge === '3D'
                                  ? 'border-[#5EEAD4]/50 text-[#99F6E4]'
                                  : 'border-white/25 text-[#CBD5E1]'
                          }`}
                        >
                          {wp.badge}
                        </span>
                      )}
                      <span
                        className="absolute bottom-1.5 right-1.5 w-2.5 h-2.5 rounded-full border border-white/50"
                        style={{ backgroundColor: wp.accentColor }}
                      />
                    </div>
                    <div className="p-2 bg-[#0B0E13]/95">
                      <div className="text-[11px] font-medium text-[#F1F5F9] truncate">{wp.name}</div>
                      <div className="text-[9px] text-[#B8C6D8] truncate">{wp.subtitle}</div>
                    </div>
                    {active && (
                      <span className="absolute top-1.5 right-1.5 w-5 h-5 rounded-full bg-[var(--valtis-primary)] text-[#061014] flex items-center justify-center shadow">
                        <Check className="w-3 h-3" strokeWidth={2.5} />
                      </span>
                    )}
                  </button>
                )
              })}

              {filteredWallpapers.length === 0 && (
                <div className="col-span-full py-8 text-center text-[#94A3B8]">
                  По запросу «{wpSearch}» ничего не найдено.
                </div>
              )}
            </div>
          </>
        ) : (
          /* Dedicated Separate Section: Custom User Wallpapers (up to 10 slots, max 12 MB each) */
          <div className="space-y-3">
            <div className="rounded-lg border border-dashed border-white/15 bg-[#0B0E13]/70 p-4 flex flex-wrap items-center justify-between gap-3">
              <div>
                <div className="text-xs font-medium text-[#F1F5F9]">
                  Ваши кастомные фоны ({customWallpapers.length} из 10 слотов)
                </div>
                <div className="text-[10px] text-[#B8C6D8] mt-0.5">
                  Поддерживаются PNG, JPG и WebP до 12 МБ (включая 4K/8K фото). Хранятся локально на вашем ПК и не замедляют запуск приложения.
                </div>
              </div>
              <button
                type="button"
                disabled={uploadingWp || customWallpapers.length >= 10}
                onClick={() => wpFileInputRef.current?.click()}
                className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-[rgb(var(--valtis-primary-rgb)/0.16)] hover:bg-[rgb(var(--valtis-primary-rgb)/0.25)] border border-[rgb(var(--valtis-primary-rgb)/0.45)] text-[11px] font-medium text-[#F8FAFC] disabled:opacity-45"
              >
                <Upload className="w-3.5 h-3.5 text-[var(--valtis-primary)]" strokeWidth={1.7} />
                <span>{uploadingWp ? 'Загрузка...' : 'Добавить свой фон'}</span>
              </button>
            </div>

            {customWallpapers.length === 0 ? (
              <div className="py-8 text-center text-[#94A3B8] rounded-lg border border-white/[0.06] bg-[#0B0E13]/50">
                Пока нет загруженных фонов. Нажмите «Добавить свой фон», чтобы выбрать изображение с ПК.
              </div>
            ) : (
              <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 gap-2.5">
                {customWallpapers.map((item) => {
                  const active = isWallpaperOn && (activeWpId === item.id || (isCustomWallpaperId(activeWpId) && item.id === 'custom' && activeWpId === 'custom'))
                  const previewUrl = customThumbMap[item.id]
                  const sizeLabel =
                    item.sizeBytes >= 1048576
                      ? `${(item.sizeBytes / 1048576).toFixed(1)} МБ`
                      : `${Math.max(1, Math.round(item.sizeBytes / 1024))} КБ`
                  return (
                    <div
                      key={item.id}
                      className={`group relative rounded-lg overflow-hidden border transition-all ${
                        active
                          ? 'border-[var(--valtis-primary)] ring-1 ring-[rgb(var(--valtis-primary-rgb)/0.50)]'
                          : 'border-white/10 hover:border-white/25'
                      }`}
                    >
                      <button
                        type="button"
                        onClick={() => {
                          cancelPendingAppearancePatch()
                          void updateAppearance({
                            wallpaperEnabled: true,
                            wallpaperId: item.id,
                            customWallpaperName: item.name,
                          })
                        }}
                        className="w-full text-left block"
                      >
                        <div className="relative h-20 w-full overflow-hidden bg-[#090B0E] flex items-center justify-center">
                          {previewUrl ? (
                            <img
                              src={previewUrl}
                              alt={item.name}
                              loading="lazy"
                              decoding="async"
                              className="w-full h-full object-cover transition-transform duration-300 group-hover:scale-105"
                            />
                          ) : (
                            <span className="text-[10px] font-mono text-[#94A3B8] px-2 truncate">{item.name}</span>
                          )}
                          <div className="absolute inset-0 bg-gradient-to-t from-black/55 via-transparent to-transparent" />
                          <span className="absolute top-1.5 left-1.5 px-1.5 py-0.5 rounded bg-black/75 border border-white/20 text-[8px] font-mono text-[#CBD5E1]">
                            {sizeLabel}
                          </span>
                        </div>
                        <div className="p-2 bg-[#0B0E13]/95 pr-8">
                          <div className="text-[11px] font-medium text-[#F1F5F9] truncate">{item.name}</div>
                          <div className="text-[9px] text-[#94A3B8] truncate">Свой фон ({item.ext.replace('.', '').toUpperCase()})</div>
                        </div>
                      </button>

                      {active && (
                        <span className="pointer-events-none absolute top-1.5 right-1.5 w-5 h-5 rounded-full bg-[var(--valtis-primary)] text-[#061014] flex items-center justify-center shadow">
                          <Check className="w-3 h-3" strokeWidth={2.5} />
                        </span>
                      )}

                      <button
                        type="button"
                        aria-label={`Удалить кастомный фон ${item.name}`}
                        onClick={async () => {
                          const ok = await deleteCustomWallpaperById(item.id)
                          if (ok) {
                            setCustomThumbMap((prev) => {
                              const next = { ...prev }
                              delete next[item.id]
                              return next
                            })
                            pushToast({ kind: 'info', message: `Фон «${item.name}» удален` })
                          }
                        }}
                        className="absolute bottom-2 right-2 p-1 rounded bg-red-500/15 hover:bg-red-500/30 border border-red-500/30 text-red-300 transition-colors"
                      >
                        <Trash2 className="w-3 h-3" strokeWidth={1.7} />
                      </button>
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        )}

        {/* Optical Fine-Tuning Sliders */}
        {isWallpaperOn && (
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 pt-1">
            <div className="space-y-1">
              <div className="flex items-center justify-between text-[10px]">
                <span className="text-[#B8C6D8]">Затемнение фона</span>
                <span className="font-mono text-[#F1F5F9]">{wpDimmingDraft}%</span>
              </div>
              <input
                type="range"
                min={20}
                max={90}
                step={1}
                aria-label="Затемнение фона"
                value={wpDimmingDraft}
                onChange={(e) => {
                  const v = Number(e.target.value)
                  setWpDimmingDraft(v)
                  scheduleAppearancePatch({ wallpaperDimming: v })
                }}
                onPointerUp={flushPendingAppearancePatch}
                className="w-full accent-[var(--valtis-primary)]"
              />
            </div>

            <div className="space-y-1">
              <div className="flex items-center justify-between text-[10px]">
                <span className="text-[#B8C6D8]">Прозрачность панелей</span>
                <span className="font-mono text-[#F1F5F9]">
                  {glassEnabled ? `${transparencyPct}%` : 'Выкл (плотные)'}
                </span>
              </div>
              <input
                type="range"
                min={5}
                max={75}
                step={1}
                disabled={!glassEnabled}
                aria-label="Прозрачность стеклянных панелей"
                value={transparencyPct}
                onChange={(e) => {
                  const nextTransparency = Number(e.target.value)
                  const nextOpacity = Math.max(25, Math.min(95, 100 - nextTransparency))
                  setWpGlassDraft(nextOpacity)
                  scheduleAppearancePatch({ wallpaperGlassOpacity: nextOpacity })
                }}
                onPointerUp={flushPendingAppearancePatch}
                className="w-full accent-[var(--valtis-primary)] disabled:opacity-40"
              />
              {glassEnabled && (
                <div className="flex items-center gap-1 pt-0.5">
                  {[
                    { label: 'Легкая', op: 84 },
                    { label: 'Баланс', op: 68 },
                    { label: 'Стекло', op: 44 },
                  ].map((preset) => (
                    <button
                      key={preset.label}
                      type="button"
                      onClick={() => {
                        setWpGlassDraft(preset.op)
                        void updateAppearance({ wallpaperGlassOpacity: preset.op })
                      }}
                      className={`px-1.5 py-0.5 rounded text-[9px] font-mono border transition-colors ${
                        Math.abs(wpGlassDraft - preset.op) <= 4
                          ? 'bg-[rgb(var(--valtis-primary-rgb)/0.18)] border-[rgb(var(--valtis-primary-rgb)/0.55)] text-[#F8FAFC]'
                          : 'bg-[#0B0E13]/80 border-white/10 text-[#94A3B8] hover:text-[#F8FAFC]'
                      }`}
                    >
                      {preset.label}
                    </button>
                  ))}
                </div>
              )}
            </div>

            <div className="space-y-1">
              <div className="flex items-center justify-between text-[10px]">
                <span className="text-[#B8C6D8]">Размытие фона</span>
                <span className="font-mono text-[#F1F5F9]">
                  {appearance.wallpaperPerformanceMode ? 'Выкл (GPU)' : `${wpBlurDraft}px`}
                </span>
              </div>
              <input
                type="range"
                min={0}
                max={20}
                step={1}
                disabled={Boolean(appearance.wallpaperPerformanceMode)}
                aria-label="Размытие фона"
                value={wpBlurDraft}
                onChange={(e) => {
                  const v = Number(e.target.value)
                  setWpBlurDraft(v)
                  scheduleAppearancePatch({ wallpaperBlur: v })
                }}
                onPointerUp={flushPendingAppearancePatch}
                className="w-full accent-[var(--valtis-primary)] disabled:opacity-40"
              />
            </div>
          </div>
        )}
      </section>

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
              cancelPendingAppearancePatch()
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
          <div className="flex items-center justify-between gap-2 text-[11px] text-[#94A3B8]">
            <span>Акцентный цвет интерфейса</span>
            {effectiveSyncActive && (
              <span className="text-[10px] font-mono text-[var(--valtis-primary)]">
                Авто от фона (ручной выбор выключит авто-подстройку)
              </span>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {ACCENT_PRESETS.map((c) => {
              const active = !effectiveSyncActive && (appearance.accentColor || '#00FFFF').toUpperCase() === c.hex
              return (
                <button
                  key={c.hex}
                  type="button"
                  onClick={() => void updateAppearance({ accentColor: c.hex, wallpaperSyncTheme: false })}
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
                value={accentDraft}
                onChange={(e) => {
                  const hex = e.target.value.toUpperCase()
                  setAccentDraft(hex)
                  scheduleAppearancePatch({ accentColor: hex, wallpaperSyncTheme: false })
                }}
                className="w-5 h-5 rounded cursor-pointer bg-transparent border-0 p-0"
              />
              <span className="font-mono text-[#E2E8F0]">{accentDraft}</span>
            </label>
          </div>
        </div>

        {/* Surface Theme Preset */}
        <div className="space-y-2">
          <div className="text-[11px] text-[#94A3B8]">Палитра фона (Surface Theme)</div>
          <div className="grid grid-cols-2 sm:grid-cols-5 gap-2">
            {THEME_PRESETS.map((th) => {
              const active = !effectiveSyncActive && (appearance.themePreset || 'obsidian') === th.id
              return (
                <button
                  key={th.id}
                  type="button"
                  onClick={() => void updateAppearance({ themePreset: th.id, wallpaperSyncTheme: false })}
                  className={`p-2 rounded-lg border text-left transition-colors ${
                    active
                      ? 'bg-[rgb(var(--valtis-primary-rgb)/0.16)] border-[rgb(var(--valtis-primary-rgb)/0.50)] text-[#F8FAFC]'
                      : 'bg-[#0B0E13] border-white/10 text-[#94A3B8] hover:text-[#F8FAFC]'
                  }`}
                >
                  <div className="flex items-center gap-2">
                    <span
                      className="w-3.5 h-3.5 rounded-sm border border-white/25 shrink-0"
                      style={{ backgroundColor: th.swatch }}
                    />
                    <span className="font-medium text-[11px] truncate">{th.label}</span>
                  </div>
                  <div className="text-[10px] text-[#94A3B8] mt-1 line-clamp-1">{th.desc}</div>
                </button>
              )
            })}
          </div>
        </div>

        {/* Corner Radius */}
        <div className="space-y-2">
          <div className="text-[11px] text-[#94A3B8]">Форма углов и карточек</div>
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
            {CORNER_RADIUS_OPTIONS.map((cr) => {
              const active = (appearance.cornerRadius || 'rounded') === cr.id
              return (
                <button
                  key={cr.id}
                  type="button"
                  onClick={() => void updateAppearance({ cornerRadius: cr.id })}
                  className={`p-2 rounded-lg border text-left transition-colors ${
                    active
                      ? 'bg-[rgb(var(--valtis-primary-rgb)/0.16)] border-[rgb(var(--valtis-primary-rgb)/0.50)] text-[#F8FAFC]'
                      : 'bg-[#0B0E13] border-white/10 text-[#94A3B8] hover:text-[#F8FAFC]'
                  }`}
                >
                  <div className="font-medium text-[11px]">{cr.label}</div>
                  <div className="text-[10px] text-[#64748B] mt-0.5">{cr.desc}</div>
                </button>
              )
            })}
          </div>
        </div>

        {/* 1-Click Location Behavior */}
        <div className="space-y-2">
          <div className="text-[11px] text-[#94A3B8]">Поведение клика по локации в списке серверов</div>
          <div className="grid grid-cols-1 gap-2">
            {CLICK_ACTION_OPTIONS.map((opt) => {
              const active = (clientSettings?.locationClickAction || 'switch_when_connected') === opt.id
              return (
                <button
                  key={opt.id}
                  type="button"
                  onClick={async () => {
                    try {
                      await SetLocationClickAction(opt.id)
                      await syncClientSettings()
                      pushToast({ kind: 'info', message: `Клик по локации: ${opt.label}` })
                    } catch (e: unknown) {
                      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
                    }
                  }}
                  className={`p-2.5 rounded-lg border text-left transition-colors ${
                    active
                      ? 'bg-[rgb(var(--valtis-primary-rgb)/0.16)] border-[rgb(var(--valtis-primary-rgb)/0.50)] text-[#F8FAFC]'
                      : 'bg-[#0B0E13] border-white/10 text-[#94A3B8] hover:text-[#F8FAFC]'
                  }`}
                >
                  <div className="font-medium text-xs">{opt.label}</div>
                  <div className="text-[10px] text-[#64748B] mt-0.5">{opt.desc}</div>
                </button>
              )
            })}
          </div>
        </div>

        {/* Ping Error Badge + Announcement Bell Badge */}
        <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
          <div className="space-y-1.5">
            <div className="text-[11px] text-[#94A3B8]">Значок ошибки замера пинга</div>
            <div className="grid grid-cols-1 gap-1.5">
              {PING_ERROR_STYLES.map((st) => {
                const active = (appearance.pingErrorStyle || 'question') === st.id
                return (
                  <button
                    key={st.id}
                    type="button"
                    onClick={() => void updateAppearance({ pingErrorStyle: st.id })}
                    className={`p-2 rounded-lg border text-left transition-colors ${
                      active
                        ? 'bg-[rgb(var(--valtis-primary-rgb)/0.16)] border-[rgb(var(--valtis-primary-rgb)/0.50)] text-[#F8FAFC]'
                        : 'bg-[#0B0E13] border-white/10 text-[#94A3B8] hover:text-[#F8FAFC]'
                    }`}
                  >
                    <div className="font-medium text-[11px]">{st.label}</div>
                    <div className="text-[10px] text-[#64748B]">{st.desc}</div>
                  </button>
                )
              })}
            </div>
          </div>

          <div className="space-y-1.5">
            <div className="text-[11px] text-[#94A3B8]">Индикатор колокольчика объявлений ключа</div>
            <div className="grid grid-cols-1 gap-1.5">
              {BELL_BADGE_STYLES.map((st) => {
                const active = (appearance.announcementBadgeStyle || 'exclamation') === st.id
                return (
                  <button
                    key={st.id}
                    type="button"
                    onClick={() => void updateAppearance({ announcementBadgeStyle: st.id })}
                    className={`p-2 rounded-lg border text-left transition-colors ${
                      active
                        ? 'bg-[rgb(var(--valtis-primary-rgb)/0.16)] border-[rgb(var(--valtis-primary-rgb)/0.50)] text-[#F8FAFC]'
                        : 'bg-[#0B0E13] border-white/10 text-[#94A3B8] hover:text-[#F8FAFC]'
                    }`}
                  >
                    <div className="font-medium text-[11px]">{st.label}</div>
                    <div className="text-[10px] text-[#64748B]">{st.desc}</div>
                  </button>
                )
              })}
            </div>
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
                      ? 'bg-[rgb(var(--valtis-primary-rgb)/0.16)] border-[rgb(var(--valtis-primary-rgb)/0.50)] text-[#F8FAFC]'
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

        {/* Ping Display Style */}
        <div className="space-y-2">
          <div className="text-[11px] text-[#94A3B8]">Вид отображения отклика пинга в списке локаций</div>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2">
            {PING_DISPLAY_STYLE_OPTIONS.map((opt) => {
              const active = (appearance.pingDisplayStyle || 'exact_source') === opt.id
              return (
                <button
                  key={opt.id}
                  type="button"
                  onClick={() => void updateAppearance({ pingDisplayStyle: opt.id })}
                  className={`p-2.5 rounded-lg border text-left transition-colors ${
                    active
                      ? 'bg-[rgb(var(--valtis-primary-rgb)/0.16)] border-[rgb(var(--valtis-primary-rgb)/0.50)] text-[#F8FAFC]'
                      : 'bg-[#0B0E13] border-white/10 text-[#94A3B8] hover:text-[#F8FAFC]'
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-medium text-xs truncate">{opt.shortLabel}</span>
                    <span className="text-[10px] font-mono text-[#00FFFF] whitespace-nowrap shrink-0">{opt.preview}</span>
                  </div>
                  <div className="text-[10px] text-[#64748B] mt-0.5">{opt.desc}</div>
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
                      ? 'bg-[rgb(var(--valtis-primary-rgb)/0.16)] border-[rgb(var(--valtis-primary-rgb)/0.50)] text-[#F8FAFC] font-medium'
                      : 'bg-[#0B0E13] border-white/10 text-[#94A3B8] hover:text-[#F8FAFC]'
                  }`}
                >
                  {fs.label}
                </button>
              )
            })}
          </div>
        </div>

        {/* Pro Mode Panels + Global Flag Toggle */}
        <div className="space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <div className="text-[11px] font-medium text-[#E2E8F0]">Панели режима «Профи» и элементы списка</div>
              {activeUiMode === 'minimal' && (
                <div className="text-[10px] text-[#B8C6D8] mt-0.5">
                  Первые 4 тумблера применяются в режиме «Профи» и сохраняются при переключении видов.
                </div>
              )}
            </div>
            <div className="flex flex-wrap items-center gap-1.5">
              {activeUiMode === 'minimal' && (
                <button
                  type="button"
                  onClick={() => void updateAppearance({ uiMode: 'expanded' })}
                  className="px-2.5 py-1 rounded-lg bg-[rgb(var(--valtis-primary-rgb)/0.16)] hover:bg-[rgb(var(--valtis-primary-rgb)/0.26)] border border-[rgb(var(--valtis-primary-rgb)/0.45)] text-[10px] font-medium text-[#F8FAFC]"
                >
                  Перейти в Профи
                </button>
              )}
              <button
                type="button"
                onClick={() =>
                  void updateAppearance({
                    showRouteMap: true,
                    showTrafficBar: true,
                    showProtocolColumn: true,
                    showStatusBar: true,
                    showFlags: true,
                  })
                }
                className="px-2.5 py-1 rounded-lg bg-white/[0.06] hover:bg-white/[0.12] border border-white/10 text-[10px] text-[#C4CFDD]"
              >
                Включить все панели
              </button>
            </div>
          </div>
          <div className="divide-y divide-white/[0.06] rounded-lg border border-white/[0.07] bg-[#0B0E13]">
            <div className="px-3.5 py-2.5 flex items-center justify-between gap-3">
              <div>
                <div className="text-[#EDEDED] font-medium">Показывать 3D/2D Карту маршрута</div>
                <div className="text-[10px] text-[#94A3B8]">Отключение экономит RAM и место на небольших экранах (режим Профи).</div>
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
                <div className="text-[10px] text-[#94A3B8]">Живая скорость, общие байты и до 3 своих счетчиков над списком (режим Профи).</div>
              </div>
              <ToggleSwitch
                checked={appearance.showTrafficBar !== false}
                ariaLabel="Показывать панель трафика"
                onChange={(v) => void updateAppearance({ showTrafficBar: v })}
              />
            </div>
            <div className="px-3.5 py-2.5 flex items-center justify-between gap-3">
              <div>
                <div className="text-[#EDEDED] font-medium">Показывать колонку протоколов</div>
                <div className="text-[10px] text-[#94A3B8]">Отображение протокола и транспорта в таблице серверов (режим Профи).</div>
              </div>
              <ToggleSwitch
                checked={appearance.showProtocolColumn !== false}
                ariaLabel="Показывать колонку протоколов"
                onChange={(v) => void updateAppearance({ showProtocolColumn: v })}
              />
            </div>
            <div className="px-3.5 py-2.5 flex items-center justify-between gap-3">
              <div>
                <div className="text-[#EDEDED] font-medium">Показывать нижнюю строку статуса</div>
                <div className="text-[10px] text-[#94A3B8]">Версия, активный туннель, быстрые кнопки логов и диагностики (режим Профи).</div>
              </div>
              <ToggleSwitch
                checked={appearance.showStatusBar !== false}
                ariaLabel="Показывать нижнюю строку статуса"
                onChange={(v) => void updateAppearance({ showStatusBar: v })}
              />
            </div>
            <div className="px-3.5 py-2.5 flex items-center justify-between gap-3">
              <div>
                <div className="text-[#EDEDED] font-medium">Показывать флаги и иконки стран</div>
                <div className="text-[10px] text-[#94A3B8]">Отображение флагов и пользовательских иконок рядом с локациями (оба режима).</div>
              </div>
              <ToggleSwitch
                checked={appearance.showFlags !== false}
                ariaLabel="Показывать флаги и иконки стран"
                onChange={(v) => void updateAppearance({ showFlags: v })}
              />
            </div>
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
                      ? 'bg-[rgb(var(--valtis-primary-rgb)/0.16)] border-[rgb(var(--valtis-primary-rgb)/0.50)] text-[#F8FAFC] font-medium'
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
                          ? 'bg-[rgb(var(--valtis-primary-rgb)/0.16)] border-[rgb(var(--valtis-primary-rgb)/0.50)] text-[#F8FAFC]'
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
                value={expiryLabelDraft}
                onChange={(e) => {
                  const v = e.target.value
                  setExpiryLabelDraft(v)
                  scheduleAppearancePatch({ expiryLabel: v })
                }}
                placeholder="Напр.: Ключ / Активен"
                className="w-full px-2.5 py-1 rounded-md bg-[#11161F] border border-white/10 text-[11px] text-[#F8FAFC] placeholder:text-[#94A3B8]"
              />
            </div>

            <div className="space-y-1">
              <div className="text-[10px] text-[#94A3B8]">Желтое предупреждение (дней: {expiryWarnDraft})</div>
              <input
                type="range"
                min={1}
                max={30}
                value={expiryWarnDraft}
                onChange={(e) => {
                  const n = Number(e.target.value)
                  setExpiryWarnDraft(n)
                  scheduleAppearancePatch({ expiryWarnDays: n })
                }}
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

      <section className="vt-panel rounded-xl p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm font-semibold text-valtis-cyan">
            <Bookmark className="w-4 h-4" />
            <span>Мои сохраненные пресеты настроек (до 10)</span>
          </div>
          <span className="text-[10px] font-mono text-slate-400">
            Сохранено: {presets.length}/10 · Запреты владельца ключа всегда соблюдаются
          </span>
        </div>

        <p className="text-[11px] text-slate-400 leading-relaxed">
          Сохраняйте текущие настройки (оформление, 2D/3D карта, фильтры протоколов, срок действия, пинг, маршрутизация, DNS, автозапуск, ТСПУ). При применении к ключу с запретами владельца применятся <strong className="text-slate-200">только разрешенные параметры</strong>.
        </p>

        <div className="grid grid-cols-1 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] gap-2">
          <input
            value={presetName}
            onChange={(e) => setPresetName(e.target.value)}
            maxLength={40}
            placeholder="Название (напр.: Игровой / Рабочий)"
            className="p-2 rounded-xl bg-[#0B0E13] border border-white/10 text-white text-[11px]"
          />
          <input
            value={presetDesc}
            onChange={(e) => setPresetDesc(e.target.value)}
            maxLength={120}
            placeholder="Краткое описание (опционально)"
            className="p-2 rounded-xl bg-[#0B0E13] border border-white/10 text-white text-[11px]"
          />
          <button
            type="button"
            disabled={
              !presetName.trim() ||
              (presets.length >= 10 &&
                !presets.some((p) => p.name.trim().toLowerCase() === presetName.trim().toLowerCase()))
            }
            onClick={() => void handleSavePreset()}
            className="inline-flex items-center justify-center gap-1.5 px-3 py-2 rounded-xl bg-valtis-cyan/20 hover:bg-valtis-cyan/30 border border-valtis-cyan/40 text-valtis-cyan font-medium disabled:opacity-40"
          >
            <Save className="w-3.5 h-3.5" />
            <span>Сохранить текущий</span>
          </button>
        </div>

        {presets.length > 0 && (
          <div className="space-y-2">
            {subs.length > 0 && (
              <div className="flex flex-wrap items-center gap-2 text-[11px] text-slate-400">
                <span>Применять пресет к:</span>
                <select
                  value={presetTargetSub}
                  onChange={(e) => setPresetTargetSub(e.target.value)}
                  className="px-2.5 py-1 rounded-lg bg-[#0B0E13] border border-white/15 text-white font-mono text-[11px]"
                >
                  <option value="">Глобально (весь клиент)</option>
                  {subs.map((s) => (
                    <option key={s.id} value={s.id}>
                      Подписка: {s.name}
                    </option>
                  ))}
                </select>
              </div>
            )}

            <div className="divide-y divide-white/[0.06] rounded-xl border border-white/[0.08] bg-black/35">
              {presets.map((pr) => (
                <div key={pr.id} className="px-3 py-2 flex flex-wrap items-center justify-between gap-2">
                  <div className="min-w-0">
                    <div className="font-medium text-white truncate">{pr.name}</div>
                    <div className="text-[10px] text-slate-400 truncate">
                      {pr.description || `Карта: ${(pr.appearance?.routeMapMode || '3d').toUpperCase()} · Пинг: ${pr.quickPingMode || 'clash_unified'} · Маршрут: ${pr.routingProfile || 'smart'}`}
                    </div>
                  </div>
                  <div className="flex items-center gap-1.5 shrink-0">
                    <button
                      type="button"
                      onClick={() => void handleApplyPreset(pr.id)}
                      className="inline-flex items-center gap-1 px-2.5 py-1 rounded-lg bg-valtis-mint/15 hover:bg-valtis-mint/25 border border-valtis-mint/35 text-valtis-mint text-[11px] font-medium"
                    >
                      <Check className="w-3 h-3" />
                      <span>Применить</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleDeletePreset(pr.id)}
                      className="p-1.5 rounded-lg bg-white/5 hover:bg-rose-500/15 border border-white/10 text-slate-400 hover:text-rose-400"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}

        {applyReport && (
          <div className="p-3 rounded-xl bg-black/50 border border-white/10 space-y-1.5 text-[11px]">
            <div className="font-semibold text-white">
              Отчет применения «{applyReport.presetName}» ({applyReport.targetScope}):
            </div>
            {(applyReport.applied || []).length > 0 && (
              <div className="text-emerald-300">
                Применено: {applyReport.applied.join(' · ')}
              </div>
            )}
            {(applyReport.skippedLocked || []).length > 0 && (
              <div className="text-amber-300">
                Пропущено (запрет владельца ключа): {applyReport.skippedLocked.join(' · ')}
              </div>
            )}
          </div>
        )}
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
          placeholder='{"overrides": {...}, "order": [...]}'
          className="w-full p-2.5 rounded-xl bg-black/60 border border-white/10 font-mono text-[11px] text-slate-200 select-text"
        />
      </section>
    </div>
  )
}
