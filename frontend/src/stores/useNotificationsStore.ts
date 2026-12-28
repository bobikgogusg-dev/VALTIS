import { create } from 'zustand'
import {
  DeleteCustomSound,
  GetNotificationSettings,
  UpdateNotificationSettings,
  UploadCustomSound,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { NotificationSettings } from '../../wailsjs/valtis-next/backend/core/models'
import { invalidateCustomSoundCache, syncSoundSettings, type SoundKind } from '../utils/sounds'
import { useToastStore } from './useToastStore'

const DEFAULT_CFG: NotificationSettings = {
  toastInApp: true,
  windowsNative: true,
  soundEffects: true,
  trayNotifications: true,
  notifyConnect: true,
  notifyDisconnect: true,
  notifyErrors: true,
  notifySubscription: true,
  notifyDegradation: true,
  soundPreset: 'glass',
  soundVolume: 70,
  customSounds: {},
  toastPosition: 'bottom-right',
  toastDurationSec: 4,
  doNotDisturb: false,
  customTemplates: {},
}

interface NotificationsStore {
  cfg: NotificationSettings
  confirmed: NotificationSettings
  initialized: boolean
  loadError: string
  pendingOps: number
  sync: () => Promise<boolean>
  update: (patch: Partial<NotificationSettings>) => Promise<boolean>
  uploadSound: (ev: SoundKind, filename: string, dataUrl: string) => Promise<{ ok: boolean; error?: string }>
  deleteSound: (ev: SoundKind) => Promise<{ ok: boolean; error?: string }>
}

// Application-wide singleton serialization queue + monotonic revision counter (survives tab remounts cleanly!)
let opSeq = 0
let writeQueue: Promise<unknown> = Promise.resolve()

function applySyncedSideEffects(cfg: NotificationSettings): void {
  syncSoundSettings(cfg)
  useToastStore.getState().setPreferences(cfg.toastPosition, cfg.toastDurationSec)
}

export const useNotificationsStore = create<NotificationsStore>((set, get) => ({
  cfg: DEFAULT_CFG,
  confirmed: DEFAULT_CFG,
  initialized: false,
  loadError: '',
  pendingOps: 0,

  sync: () => {
    set({ loadError: '' })
    // Serialize sync through writeQueue so a read started during a pending write ALWAYS observes committed state!
    const task = writeQueue.then(async () => {
      const seqAtExec = opSeq
      try {
        const loaded = await GetNotificationSettings()
        if (!loaded) {
          set({ loadError: 'Сервер вернул пустую конфигурацию уведомлений' })
          return false
        }
        if (seqAtExec === opSeq) {
          applySyncedSideEffects(loaded)
          set({ cfg: loaded, confirmed: loaded, initialized: true, loadError: '' })
        } else {
          set({ initialized: true, loadError: '' })
        }
        return true
      } catch (e: unknown) {
        set({ loadError: e instanceof Error ? e.message : 'Не удалось загрузить настройки уведомлений' })
        return false
      }
    })
    writeQueue = task.catch(() => {})
    return task
  },

  update: (patch) => {
    if (!get().initialized) {
      return Promise.resolve(false)
    }
    const seq = ++opSeq
    const optimistic: NotificationSettings = { ...get().cfg, ...patch }
    applySyncedSideEffects(optimistic)
    set((s) => ({ cfg: optimistic, pendingOps: s.pendingOps + 1 }))

    const task = writeQueue.then(async () => {
      try {
        // Construct outgoing payload INSIDE the serialized queue from latest confirmed state + patch
        // so preceding uploadSound/deleteSound mappings are NEVER overwritten by stale snapshots!
        const payload: NotificationSettings = { ...get().confirmed, ...patch }
        const saved = await UpdateNotificationSettings(payload)
        set((s) => {
          const nextPending = Math.max(0, s.pendingOps - 1)
          if (seq === opSeq) {
            applySyncedSideEffects(saved)
            return { cfg: saved, confirmed: saved, pendingOps: nextPending }
          }
          return { confirmed: saved, pendingOps: nextPending }
        })
        return true
      } catch {
        set((s) => {
          const nextPending = Math.max(0, s.pendingOps - 1)
          if (seq === opSeq) {
            applySyncedSideEffects(s.confirmed)
            return { cfg: s.confirmed, pendingOps: nextPending }
          }
          return { pendingOps: nextPending }
        })
        return false
      }
    })
    writeQueue = task.catch(() => {})
    return task
  },

  uploadSound: (ev, filename, dataUrl) => {
    if (!get().initialized) {
      return Promise.resolve({ ok: false, error: 'Настройки уведомлений еще не загружены' })
    }
    const seq = ++opSeq
    set((s) => ({ pendingOps: s.pendingOps + 1 }))
    const task = writeQueue.then(async () => {
      try {
        const saved = await UploadCustomSound(ev, filename, dataUrl)
        invalidateCustomSoundCache(ev)
        set((s) => {
          const nextPending = Math.max(0, s.pendingOps - 1)
          if (seq === opSeq) {
            applySyncedSideEffects(saved)
            return { cfg: saved, confirmed: saved, pendingOps: nextPending }
          }
          return { confirmed: saved, pendingOps: nextPending }
        })
        return { ok: true }
      } catch (e: unknown) {
        set((s) => {
          const nextPending = Math.max(0, s.pendingOps - 1)
          if (seq === opSeq) {
            applySyncedSideEffects(s.confirmed)
            return { cfg: s.confirmed, pendingOps: nextPending }
          }
          return { pendingOps: nextPending }
        })
        return { ok: false, error: e instanceof Error ? e.message : String(e) }
      }
    })
    writeQueue = task.catch(() => {})
    return task
  },

  deleteSound: (ev) => {
    if (!get().initialized) {
      return Promise.resolve({ ok: false, error: 'Настройки уведомлений еще не загружены' })
    }
    const seq = ++opSeq
    set((s) => ({ pendingOps: s.pendingOps + 1 }))
    const task = writeQueue.then(async () => {
      try {
        const saved = await DeleteCustomSound(ev)
        invalidateCustomSoundCache(ev)
        set((s) => {
          const nextPending = Math.max(0, s.pendingOps - 1)
          if (seq === opSeq) {
            applySyncedSideEffects(saved)
            return { cfg: saved, confirmed: saved, pendingOps: nextPending }
          }
          return { confirmed: saved, pendingOps: nextPending }
        })
        return { ok: true }
      } catch (e: unknown) {
        set((s) => {
          const nextPending = Math.max(0, s.pendingOps - 1)
          if (seq === opSeq) {
            applySyncedSideEffects(s.confirmed)
            return { cfg: s.confirmed, pendingOps: nextPending }
          }
          return { pendingOps: nextPending }
        })
        return { ok: false, error: e instanceof Error ? e.message : String(e) }
      }
    })
    writeQueue = task.catch(() => {})
    return task
  },
}))
