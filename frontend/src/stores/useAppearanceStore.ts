import { create } from 'zustand'
import {
  DeleteCustomWallpaper,
  DeleteCustomWallpaperByID,
  GetAppearanceSettings,
  ListCustomWallpapers,
  ResetAppearanceSettings,
  UpdateAppearanceSettings,
  UploadCustomWallpaper,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { AppearanceSettings, CustomWallpaperMeta } from '../../wailsjs/valtis-next/backend/core/models'
import { WALLPAPER_BY_ID } from '../data/wallpapers'

const DEFAULT_APPEARANCE: AppearanceSettings = {
  uiMode: 'minimal',
  accentColor: '#00FFFF',
  themePreset: 'obsidian',
  cornerRadius: 'rounded',
  listDensity: 'normal',
  fontScale: 100,
  showRouteMap: true,
  routeMapMode: '3d',
  routeMapCollapsed: false,
  showTrafficBar: true,
  trafficBarStyle: 'happ',
  showStatusBar: true,
  showProtocolColumn: true,
  showFlags: true,
  pingErrorStyle: 'question',
  announcementBadgeStyle: 'exclamation',
  beginnerTourCompleted: false,
  expiryFormat: 'date_days',
  expiryBadgeStyle: 'badge',
  expiryWarnDays: 7,
  expiryLabel: '',
  pingDisplayStyle: 'exact_source',
  wallpaperEnabled: false,
  wallpaperGlassEnabled: true,
  wallpaperId: 'valtis-obsidian-peaks',
  wallpaperDimming: 56,
  wallpaperBlur: 2,
  wallpaperGlassOpacity: 68,
  wallpaperSyncTheme: true,
  wallpaperPerformanceMode: false,
  customWallpaperName: '',
  protocolFilters: [],
}

function hexToRgbTriplet(hex: string, fallback = '6 229 229'): string {
  const clean = (hex || '').replace('#', '').trim()
  if (clean.length !== 6) return fallback
  const r = Number.parseInt(clean.slice(0, 2), 16)
  const g = Number.parseInt(clean.slice(2, 4), 16)
  const b = Number.parseInt(clean.slice(4, 6), 16)
  if (Number.isNaN(r) || Number.isNaN(g) || Number.isNaN(b)) return fallback
  return `${r} ${g} ${b}`
}

export type UIMode = 'minimal' | 'expanded'

export function resolveInterface(a: AppearanceSettings) {
  const expanded = a.uiMode === 'expanded'
  return {
    expanded,
    minimal: !expanded,
    headerQuickActions: expanded,
    routeMap: expanded && a.showRouteMap !== false,
    trafficBar: expanded && a.showTrafficBar !== false,
    protocolColumn: expanded && a.showProtocolColumn !== false,
    statusBar: expanded && a.showStatusBar !== false,
    serviceChecks: expanded,
    protectionDock: expanded,
    tunnelDock: expanded,
    pingToolbar: expanded,
    advancedFilters: expanded,
    advancedActions: expanded,
    flags: a.showFlags !== false,
  }
}

export function resolveEffectiveTheme(cfg: AppearanceSettings): {
  wallpaperActive: boolean
  glassActive: boolean
  syncActive: boolean
  effectiveTheme: string
  effectiveAccent: string
  scrimTint: string
  dimmingPct: number
  glassPct: number
} {
  const wpId = cfg.wallpaperId || 'valtis-obsidian-peaks'
  const preset = WALLPAPER_BY_ID[wpId]
  const wallpaperActive = Boolean(cfg.wallpaperEnabled) && wpId !== 'none'
  const glassActive = Boolean(wallpaperActive && cfg.wallpaperGlassEnabled !== false)
  const syncActive = Boolean(wallpaperActive && cfg.wallpaperSyncTheme !== false && preset)

  const effectiveTheme = syncActive ? preset.themePreset : cfg.themePreset || 'obsidian'
  const rawAccent = syncActive ? preset.accentColor : cfg.accentColor || '#00FFFF'
  const effectiveAccent = /^#[0-9A-Fa-f]{6}$/.test(rawAccent) ? rawAccent : '#00FFFF'
  const scrimTint = preset?.scrimTint || '#050A10'
  const dimmingPct = Math.max(20, Math.min(90, cfg.wallpaperDimming || preset?.defaultDimming || 56))
  const glassPct = Math.max(25, Math.min(95, cfg.wallpaperGlassOpacity || 68))

  return {
    wallpaperActive,
    glassActive,
    syncActive,
    effectiveTheme,
    effectiveAccent,
    scrimTint,
    dimmingPct,
    glassPct,
  }
}

export function applyAppearanceToDocument(cfg: AppearanceSettings): void {
  if (typeof document === 'undefined') return
  const root = document.documentElement
  const eff = resolveEffectiveTheme(cfg)

  root.style.setProperty('--valtis-primary', eff.effectiveAccent)
  root.style.setProperty('--valtis-primary-rgb', hexToRgbTriplet(eff.effectiveAccent))

  root.classList.remove('vt-density-compact', 'vt-density-spacious')
  if (cfg.listDensity === 'compact') root.classList.add('vt-density-compact')
  if (cfg.listDensity === 'spacious') root.classList.add('vt-density-spacious')

  root.classList.remove('vt-theme-obsidian', 'vt-theme-midnight', 'vt-theme-carbon', 'vt-theme-slate', 'vt-theme-amoled')
  root.classList.add(`vt-theme-${eff.effectiveTheme}`)

  root.classList.remove('vt-radius-sharp', 'vt-radius-rounded', 'vt-radius-soft')
  const rad = cfg.cornerRadius || 'rounded'
  root.classList.add(`vt-radius-${rad}`)

  // Wallpaper & Obsidian Glass CSS contract (translucency active ONLY when wallpaper is ON and glass is enabled)
  root.dataset.uiMode = cfg.uiMode === 'expanded' ? 'expanded' : 'minimal'
  root.dataset.wallpaper = eff.wallpaperActive ? 'on' : 'off'
  root.dataset.glass = eff.glassActive ? 'on' : 'off'
  root.dataset.renderMode = cfg.wallpaperPerformanceMode ? 'performance' : 'quality'
  root.style.setProperty('--vt-scrim-rgb', hexToRgbTriplet(eff.scrimTint, '5 10 16'))
  root.style.setProperty('--vt-dimming', (eff.dimmingPct / 100).toFixed(2))
  root.style.setProperty('--vt-glass-shell', `${Math.max(18, eff.glassPct - 12)}%`)
  root.style.setProperty('--vt-glass-panel', `${eff.glassPct}%`)
  root.style.setProperty('--vt-glass-inset', `${Math.min(95, eff.glassPct + 8)}%`)
  root.style.setProperty('--vt-glass-raised', `${Math.min(96, eff.glassPct + 12)}%`)

  const scale = cfg.fontScale === 90 ? 14.4 : cfg.fontScale === 110 ? 17.6 : 16
  root.style.fontSize = `${scale}px`
}

interface AppearanceStore {
  appearance: AppearanceSettings
  confirmedAppearance: AppearanceSettings
  customWallpapers: CustomWallpaperMeta[]
  loaded: boolean
  sync: () => Promise<void>
  syncCustomWallpapers: () => Promise<void>
  update: (patch: Partial<AppearanceSettings>) => Promise<boolean>
  uploadCustomWallpaper: (filename: string, dataUrl: string) => Promise<{ ok: boolean; error?: string }>
  deleteCustomWallpaper: () => Promise<boolean>
  deleteCustomWallpaperById: (id: string) => Promise<boolean>
  reset: () => Promise<boolean>
}

let mutationSeq = 0
let persistQueue: Promise<unknown> = Promise.resolve()

export const useAppearanceStore = create<AppearanceStore>((set, get) => ({
  appearance: DEFAULT_APPEARANCE,
  confirmedAppearance: DEFAULT_APPEARANCE,
  customWallpapers: [],
  loaded: false,

  syncCustomWallpapers: async () => {
    try {
      const list = (await ListCustomWallpapers().catch(() => [])) || []
      set({ customWallpapers: list })
    } catch {
      // keep previous list in standalone preview mode
    }
  },

  sync: () => {
    const task = persistQueue.then(async () => {
      const seqAtExec = mutationSeq
      try {
        const [cfg, customs] = await Promise.all([
          GetAppearanceSettings(),
          ListCustomWallpapers().catch(() => [] as CustomWallpaperMeta[]),
        ])
        if (cfg && seqAtExec === mutationSeq) {
          applyAppearanceToDocument(cfg)
          set({ appearance: cfg, confirmedAppearance: cfg, customWallpapers: customs || [], loaded: true })
          return
        }
        if (cfg) {
          set({ confirmedAppearance: cfg, customWallpapers: customs || [], loaded: true })
          return
        }
        applyAppearanceToDocument(get().appearance)
        set({ customWallpapers: customs || [], loaded: true })
      } catch {
        applyAppearanceToDocument(get().appearance)
        set({ loaded: true })
      }
    })
    persistQueue = task.catch(() => {})
    return task
  },

  update: (patch) => {
    const seq = ++mutationSeq
    const optimistic: AppearanceSettings = { ...get().appearance, ...patch }
    applyAppearanceToDocument(optimistic)
    set({ appearance: optimistic })

    const task = persistQueue.then(async () => {
      try {
        let base = get().confirmedAppearance
        if (!get().loaded) {
          try {
            const loaded = await GetAppearanceSettings()
            if (loaded) {
              base = loaded
              set({ confirmedAppearance: loaded, loaded: true })
            }
          } catch {}
        }
        const payload: AppearanceSettings = { ...base, ...patch }
        const saved = await UpdateAppearanceSettings(payload)
        if (saved && seq === mutationSeq) {
          applyAppearanceToDocument(saved)
          set({ appearance: saved, confirmedAppearance: saved })
        } else if (saved) {
          set({ confirmedAppearance: saved })
        }
        return true
      } catch {
        if (seq === mutationSeq) {
          const fallback = get().confirmedAppearance
          applyAppearanceToDocument(fallback)
          set({ appearance: fallback })
        }
        return false
      }
    })
    persistQueue = task.catch(() => {})
    return task
  },

  uploadCustomWallpaper: (filename, dataUrl) => {
    const seq = ++mutationSeq
    const task = persistQueue.then(async () => {
      try {
        const saved = await UploadCustomWallpaper(filename, dataUrl)
        const customs = (await ListCustomWallpapers().catch(() => [])) || []
        if (saved && seq === mutationSeq) {
          applyAppearanceToDocument(saved)
          set({ appearance: saved, confirmedAppearance: saved, customWallpapers: customs, loaded: true })
        } else if (saved) {
          set({ confirmedAppearance: saved, customWallpapers: customs, loaded: true })
        }
        return { ok: true }
      } catch (e: unknown) {
        return { ok: false, error: e instanceof Error ? e.message : String(e) }
      }
    })
    persistQueue = task.catch(() => {})
    return task
  },

  deleteCustomWallpaper: () => {
    const seq = ++mutationSeq
    const task = persistQueue.then(async () => {
      try {
        const saved = await DeleteCustomWallpaper()
        const customs = (await ListCustomWallpapers().catch(() => [])) || []
        if (saved && seq === mutationSeq) {
          applyAppearanceToDocument(saved)
          set({ appearance: saved, confirmedAppearance: saved, customWallpapers: customs, loaded: true })
        } else if (saved) {
          set({ confirmedAppearance: saved, customWallpapers: customs, loaded: true })
        }
        return true
      } catch {
        return false
      }
    })
    persistQueue = task.catch(() => {})
    return task
  },

  deleteCustomWallpaperById: (id) => {
    const seq = ++mutationSeq
    const task = persistQueue.then(async () => {
      try {
        const saved = await DeleteCustomWallpaperByID(id)
        const customs = (await ListCustomWallpapers().catch(() => [])) || []
        if (saved && seq === mutationSeq) {
          applyAppearanceToDocument(saved)
          set({ appearance: saved, confirmedAppearance: saved, customWallpapers: customs, loaded: true })
        } else if (saved) {
          set({ confirmedAppearance: saved, customWallpapers: customs, loaded: true })
        }
        return true
      } catch {
        return false
      }
    })
    persistQueue = task.catch(() => {})
    return task
  },

  reset: () => {
    const seq = ++mutationSeq
    const task = persistQueue.then(async () => {
      try {
        const saved = await ResetAppearanceSettings()
        if (saved && seq === mutationSeq) {
          applyAppearanceToDocument(saved)
          set({ appearance: saved, confirmedAppearance: saved, loaded: true })
        } else if (saved) {
          set({ confirmedAppearance: saved, loaded: true })
        }
        return true
      } catch {
        return false
      }
    })
    persistQueue = task.catch(() => {})
    return task
  },
}))
