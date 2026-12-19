import { create } from 'zustand'
import { GetSettings, UpdateSettings } from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { ClientSettings } from '../../wailsjs/valtis-next/backend/core/models'

interface SettingsStore {
  settings: ClientSettings | null
  saving: boolean
  sync: () => Promise<void>
  save: (next: ClientSettings) => Promise<void>
}

export const useSettingsStore = create<SettingsStore>((set) => ({
  settings: null,
  saving: false,

  sync: async () => {
    try {
      const settings = await GetSettings()
      set({ settings })
    } catch {
      // Backend unavailable outside desktop shell
    }
  },

  save: async (next: ClientSettings) => {
    set({ saving: true })
    try {
      const updated = await UpdateSettings(next)
      set({ settings: updated, saving: false })
    } catch {
      set({ saving: false })
    }
  },
}))
