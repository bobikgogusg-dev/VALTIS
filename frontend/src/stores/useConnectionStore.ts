import { create } from 'zustand'
import {
  GetKillSwitchServiceStatus,
  GetLogs,
  GetMetrics,
  GetState,
  StartProfile,
  Stop,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { KillSwitchServiceStatus, Metrics } from '../../wailsjs/valtis-next/backend/core/models'
import type { Status } from '../../wailsjs/valtis-next/backend/state/models'

interface ConnectionStore {
  status: Status | null
  metrics: Metrics | null
  killSwitchService: KillSwitchServiceStatus | null
  logs: string[]
  busy: boolean
  error: string
  sync: () => Promise<void>
  syncLive: () => Promise<void>
  connect: (uriOrId: string) => Promise<void>
  disconnect: () => Promise<void>
  refreshLogs: () => Promise<void>
  refreshKillSwitchService: () => Promise<void>
}

export const useConnectionStore = create<ConnectionStore>((set) => ({
  status: null,
  metrics: null,
  killSwitchService: null,
  logs: [],
  busy: false,
  error: '',

  sync: async () => {
    try {
      const [status, metrics, killSwitchService] = await Promise.all([
        GetState(),
        GetMetrics(),
        GetKillSwitchServiceStatus(),
      ])
      set({ status, metrics, killSwitchService, error: '' })
    } catch (e: unknown) {
      set({ error: e instanceof Error ? e.message : String(e) })
    }
  },

  syncLive: async () => {
    try {
      const [status, metrics] = await Promise.all([GetState(), GetMetrics()])
      set({ status, metrics, error: '' })
    } catch (e: unknown) {
      set({ error: e instanceof Error ? e.message : String(e) })
    }
  },

  connect: async (uriOrId: string) => {
    set({ busy: true, error: '' })
    try {
      const metrics = await StartProfile(uriOrId)
      const [status, killSwitchService] = await Promise.all([GetState(), GetKillSwitchServiceStatus()])
      set({ status, metrics, killSwitchService, busy: false })
    } catch (e: unknown) {
      const [status, killSwitchService] = await Promise.all([
        GetState().catch(() => null),
        GetKillSwitchServiceStatus().catch(() => null),
      ])
      set({
        status,
        killSwitchService,
        busy: false,
        error: e instanceof Error ? e.message : String(e),
      })
    }
  },

  disconnect: async () => {
    set({ busy: true, error: '' })
    try {
      await Stop()
      const [status, metrics, killSwitchService] = await Promise.all([
        GetState(),
        GetMetrics(),
        GetKillSwitchServiceStatus(),
      ])
      set({ status, metrics, killSwitchService, busy: false })
    } catch (e: unknown) {
      set({ busy: false, error: e instanceof Error ? e.message : String(e) })
    }
  },

  refreshLogs: async () => {
    try {
      const logs = await GetLogs()
      set({ logs: Array.isArray(logs) ? logs : [] })
    } catch {
      // Keep previous logs if backend unavailable in preview
    }
  },

  refreshKillSwitchService: async () => {
    try {
      const killSwitchService = await GetKillSwitchServiceStatus()
      set({ killSwitchService })
    } catch {
      // Keep previous status if backend unavailable in preview
    }
  },
}))
