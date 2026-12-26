import { create } from 'zustand'
import { GetSettings, UpdateSettings } from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { ClientSettings } from '../../wailsjs/valtis-next/backend/core/models'

interface SettingsStore {
  settings: ClientSettings | null
  saving: boolean
  error: string | null
  sync: () => Promise<void>
  save: (next: ClientSettings) => Promise<boolean>
}

export const useSettingsStore = create<SettingsStore>((set) => ({
  settings: null,
  saving: false,
  error: null,

  sync: async () => {
    try {
      const settings = await GetSettings()
      set({ settings, error: null })
    } catch {
      // Backend unavailable outside desktop shell
    }
  },

  save: async (next: ClientSettings) => {
    set({ saving: true, error: null })
    try {
      const updated = await UpdateSettings(next)
      set({ settings: updated, saving: false, error: null })
      return true
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e)
      set({ saving: false, error: msg || 'Не удалось сохранить настройки' })
      return false
    }
  },
}))
