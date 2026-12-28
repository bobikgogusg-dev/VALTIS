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
  connectedProfileId: string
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

let connOpSeq = 0

export const useConnectionStore = create<ConnectionStore>((set, get) => ({
  status: null,
  metrics: null,
  killSwitchService: null,
  connectedProfileId: '',
  logs: [],
  busy: false,
  error: '',

  sync: async () => {
    const seq = ++connOpSeq
    try {
      const [status, metrics, killSwitchService] = await Promise.all([
        GetState(),
        GetMetrics(),
        GetKillSwitchServiceStatus(),
      ])
      if (seq !== connOpSeq) return
      const st = status?.state || 'IDLE'
      const keepId = st === 'CONNECTED' || st === 'CONNECTING' || st === 'RECONNECTING'
      set({
        status,
        metrics,
        killSwitchService,
        connectedProfileId: keepId ? get().connectedProfileId : '',
        error: '',
      })
    } catch (e: unknown) {
      if (seq !== connOpSeq) return
      set({ error: e instanceof Error ? e.message : String(e) })
    }
  },

  syncLive: async () => {
    const seq = connOpSeq
    try {
      const [status, metrics] = await Promise.all([GetState(), GetMetrics()])
      if (seq !== connOpSeq) return
      const st = status?.state || 'IDLE'
      const keepId = st === 'CONNECTED' || st === 'CONNECTING' || st === 'RECONNECTING'
      set({
        status,
        metrics,
        connectedProfileId: keepId ? get().connectedProfileId : '',
      })
    } catch {
      // Preserve last known live snapshot on transient poll errors
    }
  },

  connect: async (uriOrId: string) => {
    const seq = ++connOpSeq
    set({ busy: true, error: '', connectedProfileId: uriOrId })
    try {
      const metrics = await StartProfile(uriOrId)
      const [status, killSwitchService] = await Promise.all([
        GetState().catch(() => get().status),
        GetKillSwitchServiceStatus().catch(() => get().killSwitchService),
      ])
      if (seq !== connOpSeq) return
      const st = status?.state || 'IDLE'
      const keepId = st === 'CONNECTED' || st === 'CONNECTING' || st === 'RECONNECTING'
      set({
        status,
        metrics,
        killSwitchService,
        connectedProfileId: keepId ? uriOrId : '',
        busy: false,
        error: '',
      })
    } catch (e: unknown) {
      const [status, metrics, killSwitchService] = await Promise.all([
        GetState().catch(() => get().status),
        GetMetrics().catch(() => get().metrics),
        GetKillSwitchServiceStatus().catch(() => get().killSwitchService),
      ])
      if (seq !== connOpSeq) return
      const st = status?.state || 'IDLE'
      const keepId = st === 'CONNECTED' || st === 'CONNECTING' || st === 'RECONNECTING'
      set({
        status,
        metrics,
        killSwitchService,
        connectedProfileId: keepId ? get().connectedProfileId : '',
        busy: false,
        error: e instanceof Error ? e.message : String(e),
      })
    }
  },

  disconnect: async () => {
    const seq = ++connOpSeq
    set({ busy: true, error: '' })
    try {
      await Stop()
      const [status, metrics, killSwitchService] = await Promise.all([
        GetState().catch(() => get().status),
        GetMetrics().catch(() => get().metrics),
        GetKillSwitchServiceStatus().catch(() => get().killSwitchService),
      ])
      if (seq !== connOpSeq) return
      set({ status, metrics, killSwitchService, connectedProfileId: '', busy: false, error: '' })
    } catch (e: unknown) {
      const [status, metrics, killSwitchService] = await Promise.all([
        GetState().catch(() => get().status),
        GetMetrics().catch(() => get().metrics),
        GetKillSwitchServiceStatus().catch(() => get().killSwitchService),
      ])
      if (seq !== connOpSeq) return
      set({
        status,
        metrics,
        killSwitchService,
        connectedProfileId: '',
        busy: false,
        error: e instanceof Error ? e.message : String(e),
      })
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
