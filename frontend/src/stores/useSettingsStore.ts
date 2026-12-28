import { create } from 'zustand'
import { GetSettings, UpdateSettings } from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { ClientSettings } from '../../wailsjs/valtis-next/backend/core/models'

interface SettingsStore {
  settings: ClientSettings | null
  saving: boolean
  error: string | null
  sync: () => Promise<ClientSettings | null>
  save: (next: ClientSettings) => Promise<boolean>
  patch: (updater: (cur: ClientSettings) => ClientSettings) => Promise<boolean>
}

let settingsOpSeq = 0
let settingsQueue: Promise<unknown> = Promise.resolve()

export const useSettingsStore = create<SettingsStore>((set, get) => ({
  settings: null,
  saving: false,
  error: null,

  sync: () => {
    const task = settingsQueue.then(async () => {
      const seq = settingsOpSeq
      try {
        const settings = await GetSettings()
        if (seq === settingsOpSeq) {
          set({ settings, error: null })
        }
        return settings
      } catch {
        // Backend unavailable outside desktop shell
        return get().settings
      }
    })
    settingsQueue = task.catch(() => {})
    return task
  },

  save: (next: ClientSettings) => {
    const seq = ++settingsOpSeq
    set({ saving: true, error: null })
    const task = settingsQueue.then(async () => {
      try {
        const updated = await UpdateSettings(next)
        if (seq === settingsOpSeq) {
          set({ settings: updated, saving: false, error: null })
        } else {
          set({ settings: updated })
        }
        return true
      } catch (e: unknown) {
        const msg = e instanceof Error ? e.message : String(e)
        set({ saving: seq === settingsOpSeq ? false : get().saving, error: msg || 'Не удалось сохранить настройки' })
        return false
      }
    })
    settingsQueue = task.catch(() => {})
    return task
  },

  patch: (updater: (cur: ClientSettings) => ClientSettings) => {
    const seq = ++settingsOpSeq
    set({ saving: true, error: null })
    const task = settingsQueue.then(async () => {
      try {
        const fresh = (await GetSettings().catch(() => null)) || get().settings
        if (!fresh) {
          if (seq === settingsOpSeq) set({ saving: false, error: 'Настройки не загружены' })
          return false
        }
        const updated = await UpdateSettings(updater(fresh))
        if (seq === settingsOpSeq) {
          set({ settings: updated, saving: false, error: null })
        } else {
          set({ settings: updated })
        }
        return true
      } catch (e: unknown) {
        const msg = e instanceof Error ? e.message : String(e)
        set({ saving: seq === settingsOpSeq ? false : get().saving, error: msg || 'Не удалось сохранить настройки' })
        return false
      }
    })
    settingsQueue = task.catch(() => {})
    return task
  },
}))
