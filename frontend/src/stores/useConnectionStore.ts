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

let commandSeq = 0
let pollSeq = 0

function resolveConnectedProfileId(
  statusState: string,
  metrics: Metrics | null | undefined,
  fallbackId: string,
): string {
  const keepId = statusState === 'CONNECTED' || statusState === 'CONNECTING' || statusState === 'RECONNECTING'
  if (!keepId) return ''
  const fromBackend = (metrics as (Metrics & { runningProfileId?: string }) | null | undefined)?.runningProfileId
  return fromBackend || fallbackId
}

export const useConnectionStore = create<ConnectionStore>((set, get) => ({
  status: null,
  metrics: null,
  killSwitchService: null,
  connectedProfileId: '',
  logs: [],
  busy: false,
  error: '',

  sync: async () => {
    const startCmd = commandSeq
    const seq = ++pollSeq
    try {
      const [status, metrics, killSwitchService] = await Promise.all([
        GetState(),
        GetMetrics(),
        GetKillSwitchServiceStatus(),
      ])
      // Never overwrite state from a poll that started before a connect/disconnect command or newer poll
      if (startCmd !== commandSeq || seq !== pollSeq || get().busy) return
      const st = status?.state || 'IDLE'
      set({
        status,
        metrics,
        killSwitchService,
        connectedProfileId: resolveConnectedProfileId(st, metrics, get().connectedProfileId),
        error: '',
      })
    } catch (e: unknown) {
      if (startCmd !== commandSeq || seq !== pollSeq || get().busy) return
      set({ error: e instanceof Error ? e.message : String(e) })
    }
  },

  syncLive: async () => {
    if (get().busy) return
    const startCmd = commandSeq
    const seq = ++pollSeq
    try {
      const [status, metrics] = await Promise.all([GetState(), GetMetrics()])
      // Stale poll started before a Disconnect/Connect command MUST NEVER flip IDLE back to CONNECTED!
      if (startCmd !== commandSeq || seq !== pollSeq || get().busy) return
      const st = status?.state || 'IDLE'
      set({
        status,
        metrics,
        connectedProfileId: resolveConnectedProfileId(st, metrics, get().connectedProfileId),
      })
    } catch {
      // Preserve last known live snapshot on transient poll errors
    }
  },

  connect: async (uriOrId: string) => {
    const seq = ++commandSeq
    set({ busy: true, error: '', connectedProfileId: uriOrId })
    let nextErr = ''
    let nextMetrics = get().metrics
    try {
      nextMetrics = await StartProfile(uriOrId)
    } catch (e: unknown) {
      nextErr = e instanceof Error ? e.message : String(e)
      nextMetrics = await GetMetrics().catch(() => get().metrics)
    }
    try {
      const [status, killSwitchService] = await Promise.all([
        GetState().catch(() => get().status),
        GetKillSwitchServiceStatus().catch(() => get().killSwitchService),
      ])
      if (seq !== commandSeq) return
      const st = status?.state || 'IDLE'
      const fallbackId = nextErr ? get().connectedProfileId : uriOrId
      set({
        status,
        metrics: nextMetrics,
        killSwitchService,
        connectedProfileId: resolveConnectedProfileId(st, nextMetrics, fallbackId),
        error: nextErr,
      })
    } finally {
      if (seq === commandSeq) {
        set({ busy: false })
      }
    }
  },

  disconnect: async () => {
    const seq = ++commandSeq
    set({ busy: true, error: '' })
    let nextErr = ''
    try {
      await Stop()
    } catch (e: unknown) {
      nextErr = e instanceof Error ? e.message : String(e)
    }
    try {
      const [status, metrics, killSwitchService] = await Promise.all([
        GetState().catch(() => get().status),
        GetMetrics().catch(() => get().metrics),
        GetKillSwitchServiceStatus().catch(() => get().killSwitchService),
      ])
      if (seq !== commandSeq) return
      const st = status?.state || 'IDLE'
      set({
        status,
        metrics,
        killSwitchService,
        connectedProfileId: resolveConnectedProfileId(st, metrics, ''),
        error: nextErr,
      })
    } finally {
      if (seq === commandSeq) {
        set({ busy: false })
      }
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
