import { create } from 'zustand'
import {
  GetAppearanceSettings,
  ResetAppearanceSettings,
  UpdateAppearanceSettings,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { AppearanceSettings } from '../../wailsjs/valtis-next/backend/core/models'

const DEFAULT_APPEARANCE: AppearanceSettings = {
  accentColor: '#00FFFF',
  listDensity: 'normal',
  fontScale: 100,
  showRouteMap: true,
  routeMapMode: '3d',
  routeMapCollapsed: false,
  showTrafficBar: true,
  trafficBarStyle: 'happ',
  showStatusBar: true,
  beginnerTourCompleted: false,
  expiryFormat: 'date_days',
  expiryBadgeStyle: 'badge',
  expiryWarnDays: 7,
  expiryLabel: '',
  protocolFilters: [],
}

function hexToRgbTriplet(hex: string): string {
  const clean = (hex || '#00FFFF').replace('#', '').trim()
  if (clean.length !== 6) return '6 229 229'
  const r = Number.parseInt(clean.slice(0, 2), 16)
  const g = Number.parseInt(clean.slice(2, 4), 16)
  const b = Number.parseInt(clean.slice(4, 6), 16)
  if (Number.isNaN(r) || Number.isNaN(g) || Number.isNaN(b)) return '6 229 229'
  return `${r} ${g} ${b}`
}

export function applyAppearanceToDocument(cfg: AppearanceSettings): void {
  if (typeof document === 'undefined') return
  const root = document.documentElement
  const accent = /^#[0-9A-Fa-f]{6}$/.test(cfg.accentColor || '') ? cfg.accentColor : '#00FFFF'
  root.style.setProperty('--valtis-primary', accent)
  root.style.setProperty('--valtis-primary-rgb', hexToRgbTriplet(accent))

  root.classList.remove('vt-density-compact', 'vt-density-spacious')
  if (cfg.listDensity === 'compact') root.classList.add('vt-density-compact')
  if (cfg.listDensity === 'spacious') root.classList.add('vt-density-spacious')

  const scale = cfg.fontScale === 90 ? 14.4 : cfg.fontScale === 110 ? 17.6 : 16
  root.style.fontSize = `${scale}px`
}

interface AppearanceStore {
  appearance: AppearanceSettings
  confirmedAppearance: AppearanceSettings
  loaded: boolean
  sync: () => Promise<void>
  update: (patch: Partial<AppearanceSettings>) => Promise<boolean>
  reset: () => Promise<boolean>
}

let mutationSeq = 0
let persistQueue: Promise<unknown> = Promise.resolve()

export const useAppearanceStore = create<AppearanceStore>((set, get) => ({
  appearance: DEFAULT_APPEARANCE,
  confirmedAppearance: DEFAULT_APPEARANCE,
  loaded: false,

  sync: async () => {
    const seqAtStart = mutationSeq
    try {
      const cfg = await GetAppearanceSettings()
      if (cfg && seqAtStart === mutationSeq) {
        applyAppearanceToDocument(cfg)
        set({ appearance: cfg, confirmedAppearance: cfg, loaded: true })
        return
      }
      set({ loaded: true })
    } catch {
      set({ loaded: true })
    }
  },

  update: (patch) => {
    const seq = ++mutationSeq
    const next: AppearanceSettings = { ...get().appearance, ...patch }
    applyAppearanceToDocument(next)
    set({ appearance: next })

    const task = persistQueue.then(async () => {
      try {
        const saved = await UpdateAppearanceSettings(next)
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

  reset: () => {
    const seq = ++mutationSeq
    const task = persistQueue.then(async () => {
      try {
        const saved = await ResetAppearanceSettings()
        if (saved && seq === mutationSeq) {
          applyAppearanceToDocument(saved)
          set({ appearance: saved, confirmedAppearance: saved })
          return true
        }
        return Boolean(saved)
      } catch {
        return false
      }
    })
    persistQueue = task.catch(() => {})
    return task
  },
}))
