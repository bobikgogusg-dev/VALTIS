import { Events } from '@wailsio/runtime'
import { create } from 'zustand'
import {
  CancelAllProbes,
  CancelFullProbe,
  CancelQuickPing,
  DeleteProfile,
  DeleteSubscription,
  DismissSubscriptionRefreshDiff,
  GetActiveProfileID,
  GetAllProbeResults,
  GetAutomationConfig,
  GetDeviceInfo,
  GetProbeSettings,
  GetProfiles,
  GetSettings,
  GetSubscriptions,
  ImportProfiles,
  InvalidateProbeCache,
  RefreshSingleSubscription,
  RefreshSubscriptions,
  ResetSubscriptionCustomizations,
  RunSpeedTest,
  SelectProfile,
  SetAllSubscriptionsCollapsed,
  SetProfileIcon,
  SetProfileStyle,
  SetSubscriptionExpiryDisplay,
  SetSubscriptionIcon,
  SetSubscriptionOrder,
  SetSubscriptionTags,
  SetSubscriptionUpdatesState,
  StartFullProbe,
  StartQuickPingForSubscription,
  StartQuickPingWithMode,
  ToggleSubscriptionCollapse,
  ToggleSubscriptionPin,
  TriggerBackgroundSubRefreshNow,
  UpdateProbeSettings,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { CardStyle, ProbeProgress, Profile, Subscription } from '../../wailsjs/valtis-next/backend/core/models'
import type { DeviceInfo } from '../../wailsjs/valtis-next/backend/hwid/models'
import type {
  HostKind,
  LayerResult,
  ProbeResult,
  Settings as ProbeSettings,
} from '../../wailsjs/valtis-next/backend/probe/models'
import { CacheSource, Health, LayerName, ProbeMode, QuickStatus } from '../../wailsjs/valtis-next/backend/probe/models'

export interface FullProbeProgress {
  active: boolean
  step: number
  totalSteps: number
  currentLayer: string
}

interface ProbePartialPayload {
  batchId?: number
  runToken?: string
  locationId?: string
  name?: string
  mode?: string
  layer?: LayerName
  step?: number
  totalSteps?: number
  layerResult?: LayerResult
  quickResult?: {
    locationId: string
    name?: string
    protocol?: string
    target?: string
    method?: LayerName
    methodLabel?: string
    endpointLabel?: string
    quickMode?: string
    availabilityOnly?: boolean
    cloudflareColo?: string
    exitIp?: string
    spikeDetected?: boolean
    spikeRechecked?: boolean
    spikeRecovered?: boolean
    spikePrevMs?: number
    spikePeakMs?: number
    spikeDeltaMs?: number
    spikeReason?: string
    outboundUsed?: string
    tunActive?: boolean
    tcpFallbackOk?: boolean
    slow?: boolean
    latencyMs: number
    subMs?: boolean
    jitterMs?: number
    rawProbes?: number[]
    status: QuickStatus
    hostKind?: HostKind
    suspicious?: boolean
    cacheSource?: CacheSource
    errorCode?: string
    fromCache?: boolean
    timestamp?: string
  }
  done?: number
  total?: number
}

interface ProbeCompletePayload {
  batchId?: number
  runToken?: string
  locationId?: string
  mode?: string
  result?: ProbeResult
  done?: number
  total?: number
  elapsedMs?: number
}

interface ProbeCancelledPayload {
  batchId?: number
  runToken?: string
  locationId?: string
  mode?: string
}

interface ServersStore {
  profiles: Profile[]
  subscriptions: Subscription[]
  manualPinned: boolean
  manualCollapsed: boolean
  busySubId: string
  activeProfileId: string
  device: DeviceInfo | null
  protocolFilter: string
  probeResults: Record<string, ProbeResult>
  refreshingIds: Record<string, boolean>
  streamingLayers: Record<string, Partial<Record<LayerName, LayerResult>>>
  fullProbeState: Record<string, FullProbeProgress>
  speedTestingIds: Record<string, boolean>
  probeProgress: ProbeProgress | null
  probeSettings: ProbeSettings | null
  activeRunToken: string
  lastQuickElapsedMs: number
  busyImport: boolean
  busyPing: boolean
  initialLoading: boolean
  autoQuickRan: boolean
  eventsBound: boolean
  error: string
  notice: string
  initProbeEvents: () => () => void
  sync: () => Promise<void>
  syncProbes: () => Promise<void>
  importRaw: (raw: string) => Promise<boolean>
  refreshSubscription: () => Promise<void>
  refreshSingleSub: (subId: string) => Promise<void>
  deleteSubscription: (subId: string) => Promise<void>
  toggleSubPin: (subId: string) => Promise<void>
  toggleSubCollapse: (subId: string) => Promise<void>
  setAllSubsCollapsed: (collapsed: boolean) => Promise<void>
  setSubscriptionOrder: (orderedSubIds: string[]) => Promise<void>
  setSubscriptionTags: (subId: string, tags: string[]) => Promise<void>
  startQuickPingAll: (force?: boolean) => Promise<void>
  startQuickPingWithMode: (mode: string, force?: boolean) => Promise<void>
  startQuickPingForSubscription: (subId: string, force?: boolean) => Promise<void>
  setQuickPingModeAndRun: (mode: string) => Promise<void>
  setPingLoadMode: (loadMode: string) => Promise<void>
  forceRefreshAll: () => Promise<void>
  cancelQuickPing: () => Promise<void>
  pingAll: () => Promise<void>
  startFullProbe: (id: string, force?: boolean) => Promise<void>
  cancelFullProbe: (id: string) => Promise<void>
  cancelAllProbes: () => Promise<void>
  runSpeedTest: (id: string) => Promise<LayerResult | null>
  selectProfile: (id: string) => Promise<void>
  deleteProfile: (id: string) => Promise<void>
  setCustomIcon: (profileId: string, icon: string) => Promise<void>
  setSubscriptionIcon: (subId: string, icon: string) => Promise<void>
  setSubscriptionExpiryDisplay: (subId: string, format: string, label: string, warnDays: number) => Promise<void>
  dismissSubRefreshDiff: (subId: string) => Promise<void>
  setSubUpdatesState: (subId: string, hidden: boolean, markRead: boolean) => Promise<void>
  resetSubCustomizations: (subId: string) => Promise<void>
  setProfileStyle: (profileId: string, style: CardStyle) => Promise<void>
  setProtocolFilter: (proto: string) => void
  clearMessages: () => void
}

function toProbeMap(
  input: ProbeResult[] | Record<string, ProbeResult | undefined> | null | undefined,
): Record<string, ProbeResult> {
  const map: Record<string, ProbeResult> = {}
  if (!input) return map
  if (Array.isArray(input)) {
    for (const r of input) {
      if (r?.locationId) map[r.locationId] = r
    }
    return map
  }
  for (const [k, r] of Object.entries(input)) {
    if (r) map[r.locationId || k] = r
  }
  return map
}

function unwrapEventData<T>(ev: unknown): T | null {
  if (!ev || typeof ev !== 'object') return null
  const maybe = (ev as { data?: unknown }).data
  if (Array.isArray(maybe)) {
    return (maybe[0] ?? null) as T | null
  }
  return (maybe ?? ev) as T | null
}

function nextLayerLabel(justCompleted: LayerName | undefined, totalSteps: number): string {
  switch (justCompleted) {
    case LayerName.LayerTCP:
      return 'TLS'
    case LayerName.LayerTLS:
      return 'Protocol'
    case LayerName.LayerProtocol:
      return totalSteps >= 4 ? 'ICMP' : 'Scoring'
    default:
      return 'Scoring'
  }
}

export const useServersStore = create<ServersStore>((set, get) => ({
  profiles: [],
  subscriptions: [],
  manualPinned: false,
  manualCollapsed: false,
  busySubId: '',
  activeProfileId: '',
  device: null,
  protocolFilter: 'ALL',
  probeResults: {},
  refreshingIds: {},
  streamingLayers: {},
  fullProbeState: {},
  speedTestingIds: {},
  probeProgress: null,
  probeSettings: null,
  activeRunToken: '',
  lastQuickElapsedMs: 0,
  busyImport: false,
  busyPing: false,
  initialLoading: true,
  autoQuickRan: false,
  eventsBound: false,
  error: '',
  notice: '',

  initProbeEvents: () => {
    if (get().eventsBound) return () => {}
    set({ eventsBound: true })

    let offPartial = () => {}
    let offComplete = () => {}
    let offCancelled = () => {}

    // Micro-batch streaming quick ping partial events (85ms) so parallel probes don't clone probeResults 100x/sec
    let pendingQuickBatch: ProbePartialPayload[] = []
    let quickFlushTimer: number | null = null

    const flushQuickBatch = () => {
      if (quickFlushTimer !== null) {
        window.clearTimeout(quickFlushTimer)
        quickFlushTimer = null
      }
      if (pendingQuickBatch.length === 0) return
      const batch = pendingQuickBatch
      pendingQuickBatch = []
      const curTok = get().activeRunToken
      set((s) => {
        const nextResults = { ...s.probeResults }
        const nextRefreshing = { ...s.refreshingIds }
        let lastDone = s.probeProgress?.done ?? 0
        let lastTotal = s.probeProgress?.total ?? s.profiles.length
        let lastName = s.probeProgress?.currentName ?? ''
        let lastTunActive = Boolean(s.probeProgress?.tunActive)
        let changed = false

        for (const data of batch) {
          if (!curTok || data.runToken !== curTok) continue
          const qr = data.quickResult
          if (!qr || qr.cacheSource === CacheSource.CacheSourceBench) continue
          changed = true
          const id = qr.locationId
          const method = qr.method || LayerName.LayerTCP
          const isAlive = qr.status === QuickStatus.QuickStatusOK || qr.status === QuickStatus.QuickStatusDegraded
          const latencyVal = isAlive ? qr.latencyMs : -1
          const prev = nextResults[id]
          delete nextRefreshing[id]

          let nextRes: ProbeResult
          const isProtoURLTest = method === LayerName.LayerProtocol
          const methodLabel =
            (qr.methodLabel || '').trim() ||
            (isProtoURLTest ? `URLTest via ${(qr.protocol || 'PROXY').toUpperCase()}` : String(method))
          if (qr.status === QuickStatus.QuickStatusUnknown) {
            nextRes = prev
              ? { ...prev, quickStatus: QuickStatus.QuickStatusUnknown }
              : ({
                  locationId: id,
                  name: qr.name || '',
                  protocol: qr.protocol || '',
                  target: qr.target || '',
                  mode: ProbeMode.ModeQuick,
                  quickStatus: QuickStatus.QuickStatusUnknown,
                  layers: [],
                  latencyMs: -1,
                  latencyLayer: method,
                  methodLabel,
                  hostKind: qr.hostKind,
                  cacheSource: qr.cacheSource || CacheSource.CacheSourceLive,
                  locationAlive: false,
                  protocolWorking: false,
                  protocolTested: false,
                  protocolDetail: '',
                  health: '',
                  healthReason: '',
                  successRatePct: 0,
                  consecutiveFails: 0,
                  autoDisabled: false,
                  fromCache: false,
                  timestamp: qr.timestamp || '',
                  timestampUnixMs: Date.now(),
                } as ProbeResult)
          } else if (
            !isProtoURLTest &&
            qr.quickMode !== 'tcp_only' &&
            qr.quickMode !== 'protocol_handshake' &&
            prev &&
            prev.protocolTested
          ) {
            nextRes = {
              ...prev,
              target: qr.target || prev.target,
              quickStatus: qr.status,
              fromCache: Boolean(qr.fromCache),
              hostKind: qr.hostKind || prev.hostKind,
              suspicious: Boolean(qr.suspicious),
              cloudflareColo: prev.cloudflareColo,
              exitIp: '',
              spikeDetected: Boolean(qr.spikeDetected),
              spikeRechecked: Boolean(qr.spikeRechecked),
              spikeRecovered: Boolean(qr.spikeRecovered),
              spikePrevMs: qr.spikePrevMs || 0,
              spikePeakMs: qr.spikePeakMs || 0,
              spikeDeltaMs: qr.spikeDeltaMs || 0,
              spikeReason: qr.spikeReason || '',
              cacheSource: qr.cacheSource || CacheSource.CacheSourceLive,
              timestampUnixMs: Date.now(),
              latencyMs: isAlive && prev.latencyLayer === LayerName.LayerTCP ? latencyVal : prev.latencyMs,
              subMs: isAlive && prev.latencyLayer === LayerName.LayerTCP ? Boolean(qr.subMs) : prev.subMs,
              jitterMs: qr.jitterMs ?? prev.jitterMs,
              rawProbes: qr.rawProbes || prev.rawProbes,
            }
          } else {
            const tcpFallback = Boolean(qr.tcpFallbackOk)
            const prevFails = prev?.consecutiveFails || 0
            const nextFails = isAlive || tcpFallback ? 0 : prevFails + 1
            const tcpLayer: LayerResult = {
              layer: method,
              success: isAlive,
              latencyMs: latencyVal,
              jitterMs: qr.jitterMs || 0,
              lossPct: 0,
              probes: qr.rawProbes || [],
              errorCode: qr.errorCode || '',
              skipped: false,
              detail: isAlive
                ? isProtoURLTest
                  ? `${methodLabel}${qr.endpointLabel ? ` (${qr.endpointLabel})` : ''} OK`
                  : `quick ${method} ok`
                : tcpFallback
                  ? 'TCP OK, URLTest timeout'
                  : qr.errorCode || '',
            }
            const protoHealth = isProtoURLTest
              ? isAlive
                ? latencyVal >= 0 && latencyVal < 250
                  ? Health.HealthGreen
                  : Health.HealthYellow
                : tcpFallback
                  ? Health.HealthYellow
                  : Health.HealthRed
              : ('' as Health)
            nextRes = {
              locationId: id,
              name: qr.name || '',
              protocol: qr.protocol || '',
              target: qr.target || '',
              mode: ProbeMode.ModeQuick,
              quickStatus: !isAlive && tcpFallback ? QuickStatus.QuickStatusDegraded : qr.status,
              layers: [tcpLayer],
              latencyMs: latencyVal,
              subMs: Boolean(qr.subMs && isAlive),
              jitterMs: qr.jitterMs || 0,
              rawProbes: qr.rawProbes || [],
              latencyLayer: method,
              methodLabel,
              endpointLabel: qr.endpointLabel || '',
              quickMode: qr.quickMode || '',
              availabilityOnly: Boolean(qr.availabilityOnly),
              cloudflareColo: qr.cloudflareColo || '',
              exitIp: qr.exitIp || '',
              spikeDetected: Boolean(qr.spikeDetected),
              spikeRechecked: Boolean(qr.spikeRechecked),
              spikeRecovered: Boolean(qr.spikeRecovered),
              spikePrevMs: qr.spikePrevMs || 0,
              spikePeakMs: qr.spikePeakMs || 0,
              spikeDeltaMs: qr.spikeDeltaMs || 0,
              spikeReason: qr.spikeReason || '',
              outboundUsed: qr.outboundUsed || '',
              tunActive: Boolean(qr.tunActive),
              tcpFallbackOk: tcpFallback,
              slow: Boolean(qr.slow || (isAlive && latencyVal >= 1000)),
              hostKind: qr.hostKind,
              suspicious: Boolean(qr.suspicious),
              cacheSource: qr.cacheSource || CacheSource.CacheSourceLive,
              locationAlive: isAlive || tcpFallback,
              protocolWorking: isProtoURLTest && isAlive,
              protocolTested: isProtoURLTest,
              protocolDetail: isProtoURLTest
                ? isAlive
                  ? `${methodLabel}${qr.endpointLabel ? ` (${qr.endpointLabel})` : ''} OK`
                  : tcpFallback
                    ? 'TCP OK, URLTest timeout'
                    : qr.errorCode || 'proxy failed'
                : '',
              health: protoHealth,
              healthReason: isProtoURLTest
                ? isAlive
                  ? 'proxy ok'
                  : tcpFallback
                    ? 'TCP OK, URLTest timeout'
                    : qr.errorCode || 'proxy unreachable'
                : '',
              successRatePct: isProtoURLTest ? (isAlive ? 100 : 0) : 0,
              consecutiveFails: isProtoURLTest ? nextFails : 0,
              autoDisabled: isProtoURLTest && !isAlive && !tcpFallback && nextFails >= 3,
              fromCache: Boolean(qr.fromCache),
              timestamp: qr.timestamp || '',
              timestampUnixMs: Date.now(),
            } as ProbeResult
          }

          nextResults[id] = nextRes
          lastTotal = data.total ?? lastTotal
          lastDone = data.done ?? lastDone + 1
          lastName = data.name || qr.name || lastName
          if (qr.tunActive) lastTunActive = true
        }

        if (!changed) return s
        return {
          probeResults: nextResults,
          refreshingIds: nextRefreshing,
          probeProgress: {
            running: s.busyPing && lastDone < lastTotal,
            done: lastDone,
            total: lastTotal,
            currentName: lastName,
            tunActive: lastTunActive,
            tunAdapters: s.probeProgress?.tunAdapters,
          },
        }
      })
    }

    try {
      offPartial = Events.On('probe:partial', (ev) => {
        const data = unwrapEventData<ProbePartialPayload>(ev)
        if (!data) return

        // 1. Streaming Quick Ping result (micro-batched every 85ms for smooth 60fps UI on 100+ nodes!)
        if (data.mode === ProbeMode.ModeQuick && data.quickResult) {
          const curTok = get().activeRunToken
          if (!curTok || data.runToken !== curTok) return
          pendingQuickBatch.push(data)
          if (pendingQuickBatch.length >= 12) {
            flushQuickBatch()
          } else if (quickFlushTimer === null) {
            quickFlushTimer = window.setTimeout(flushQuickBatch, 85)
          }
          return
        }

        // 2. Streaming Full Probe layer (TCP -> TLS -> Protocol -> ICMP one by one!)
        if (data.mode === ProbeMode.ModeFull && data.locationId && data.layerResult) {
          const id = data.locationId
          const lr = data.layerResult
          const totalSteps = data.totalSteps || 4
          const step = data.step || 1
          set((s) => {
            const curLayers = { ...(s.streamingLayers[id] || {}), [lr.layer]: lr }
            return {
              streamingLayers: { ...s.streamingLayers, [id]: curLayers },
              fullProbeState: {
                ...s.fullProbeState,
                [id]: {
                  active: step < totalSteps,
                  step,
                  totalSteps,
                  currentLayer: nextLayerLabel(lr.layer, totalSteps),
                },
              },
            }
          })
          return
        }

        // 3. Explicit Speed Test (Data layer)
        if (data.mode === ProbeMode.ModeSpeed && data.locationId && data.layerResult) {
          const id = data.locationId
          const lr = data.layerResult
          set((s) => ({
            streamingLayers: {
              ...s.streamingLayers,
              [id]: { ...(s.streamingLayers[id] || {}), [lr.layer]: lr },
            },
          }))
        }
      })

      offComplete = Events.On('probe:complete', (ev) => {
        const data = unwrapEventData<ProbeCompletePayload>(ev)
        if (!data) return

        if (data.mode === ProbeMode.ModeQuick) {
          const curTok = get().activeRunToken
          if (curTok && data.runToken !== curTok) return
          flushQuickBatch()
          set((s) => ({
            busyPing: false,
            refreshingIds: {},
            lastQuickElapsedMs: data.elapsedMs || s.lastQuickElapsedMs,
            probeProgress: {
              running: false,
              done: data.done ?? s.probeProgress?.done ?? s.profiles.length,
              total: data.total ?? s.probeProgress?.total ?? s.profiles.length,
              currentName: '',
            },
          }))
          return
        }

        if (data.mode === ProbeMode.ModeFull && data.locationId) {
          const id = data.locationId
          set((s) => {
            const nextFull = { ...s.fullProbeState }
            delete nextFull[id]
            const nextResults = data.result
              ? { ...s.probeResults, [id]: data.result }
              : s.probeResults
            return {
              fullProbeState: nextFull,
              probeResults: nextResults,
            }
          })
          return
        }

        if (data.mode === ProbeMode.ModeSpeed && data.locationId) {
          const id = data.locationId
          set((s) => {
            const nextSpeed = { ...s.speedTestingIds }
            delete nextSpeed[id]
            const nextResults = data.result
              ? { ...s.probeResults, [id]: data.result }
              : s.probeResults
            return {
              speedTestingIds: nextSpeed,
              probeResults: nextResults,
            }
          })
        }
      })

      offCancelled = Events.On('probe:cancelled', (ev) => {
        const data = unwrapEventData<ProbeCancelledPayload>(ev)
        if (!data) return
        if (data.mode === ProbeMode.ModeQuick) {
          const curTok = get().activeRunToken
          if (curTok && data.runToken !== curTok) return
          flushQuickBatch()
          set((s) => ({
            busyPing: false,
            refreshingIds: {},
            probeProgress: s.probeProgress ? { ...s.probeProgress, running: false } : null,
          }))
          return
        }
        if (data.mode === ProbeMode.ModeFull && data.locationId) {
          const id = data.locationId
          set((s) => {
            const nextFull = { ...s.fullProbeState }
            delete nextFull[id]
            return { fullProbeState: nextFull }
          })
        }
      })
    } catch {
      // Outside Wails runtime (browser preview)
    }

    return () => {
      if (quickFlushTimer !== null) {
        window.clearTimeout(quickFlushTimer)
        quickFlushTimer = null
      }
      pendingQuickBatch = []
      offPartial()
      offComplete()
      offCancelled()
      set({ eventsBound: false })
    }
  },

  sync: async () => {
    try {
      const [profiles, subs, settings, activeProfileId, device, probes, probeSettings, autoCfg] = await Promise.all([
        GetProfiles(),
        GetSubscriptions().catch(() => [] as Subscription[]),
        GetSettings().catch(() => null),
        GetActiveProfileID(),
        GetDeviceInfo(),
        GetAllProbeResults().catch(() => ({} as Record<string, ProbeResult | undefined>)),
        GetProbeSettings().catch(() => null),
        GetAutomationConfig().catch(() => null),
      ])
      const list = Array.isArray(profiles) ? profiles : []
      const subList = Array.isArray(subs) ? subs : []
      const firstRun = !get().autoQuickRan
      set({
        profiles: list,
        subscriptions: subList,
        manualPinned: Boolean(settings?.manualPinned),
        manualCollapsed: Boolean(settings?.manualCollapsed),
        activeProfileId: activeProfileId || '',
        device: device || null,
        probeResults: toProbeMap(probes),
        probeSettings: probeSettings || get().probeSettings,
        autoQuickRan: get().autoQuickRan || list.length > 0 || subList.length > 0,
        initialLoading: false,
        error: '',
      })
      if (firstRun) {
        const wantRefresh = Boolean(autoCfg?.autoRefreshOnOpen) && subList.length > 0
        const wantPing = autoCfg ? Boolean(autoCfg.autoPingOnOpen) : true
        if (wantRefresh) {
          // Use background single-flight refresher that strictly honors per-subscription LockAutoRefresh!
          void TriggerBackgroundSubRefreshNow()
            .then(async () => {
              const [freshProfs, freshSubs] = await Promise.all([
                GetProfiles().catch(() => list),
                GetSubscriptions().catch(() => subList),
              ])
              set({
                profiles: Array.isArray(freshProfs) ? freshProfs : list,
                subscriptions: Array.isArray(freshSubs) ? freshSubs : subList,
              })
              if ((wantPing || Boolean(autoCfg?.autoPingAfterRefresh)) && (freshProfs?.length || list.length) > 0) {
                void get().startQuickPingAll(false)
              }
            })
            .catch(() => {
              if (wantPing && list.length > 0) void get().startQuickPingAll(false)
            })
        } else if (wantPing && list.length > 0) {
          void get().startQuickPingAll(false)
        }
      }
    } catch (e: unknown) {
      set({ initialLoading: false, error: e instanceof Error ? e.message : String(e) })
    }
  },

  syncProbes: async () => {
    try {
      const [probes, probeSettings] = await Promise.all([
        GetAllProbeResults(),
        GetProbeSettings(),
      ])
      set({
        probeResults: toProbeMap(probes),
        probeSettings,
      })
    } catch {
      // Ignore outside Wails runtime
    }
  },

  importRaw: async (raw: string) => {
    set({ busyImport: true, error: '', notice: '' })
    try {
      const profiles = await ImportProfiles(raw)
      const [subs, activeProfileId] = await Promise.all([
        GetSubscriptions().catch(() => [] as Subscription[]),
        GetActiveProfileID(),
      ])
      const list = Array.isArray(profiles) ? profiles : []
      set({
        profiles: list,
        subscriptions: Array.isArray(subs) ? subs : [],
        activeProfileId: activeProfileId || '',
        busyImport: false,
        notice: `Загружено локаций: ${list.length}`,
      })
      if (list.length > 0) {
        void get().startQuickPingAll(true)
      }
      return true
    } catch (e: unknown) {
      set({ busyImport: false, error: e instanceof Error ? e.message : String(e) })
      return false
    }
  },

  refreshSubscription: async () => {
    set({ busyImport: true, error: '', notice: '' })
    try {
      const profiles = await RefreshSubscriptions()
      const [subs, activeProfileId, autoCfg] = await Promise.all([
        GetSubscriptions().catch(() => [] as Subscription[]),
        GetActiveProfileID(),
        GetAutomationConfig().catch(() => null),
      ])
      const list = Array.isArray(profiles) ? profiles : []
      set({
        profiles: list,
        subscriptions: Array.isArray(subs) ? subs : [],
        activeProfileId: activeProfileId || '',
        busyImport: false,
        notice: `Подписки обновлены (${list.length} локаций)`,
      })
      if (list.length > 0 && (autoCfg ? Boolean(autoCfg.autoPingAfterRefresh) : true)) {
        void get().startQuickPingAll(true)
      }
    } catch (e: unknown) {
      set({ busyImport: false, error: e instanceof Error ? e.message : String(e) })
    }
  },

  refreshSingleSub: async (subId: string) => {
    set({ busySubId: subId, error: '', notice: '' })
    try {
      const profiles = await RefreshSingleSubscription(subId)
      const [subs, activeProfileId] = await Promise.all([
        GetSubscriptions().catch(() => [] as Subscription[]),
        GetActiveProfileID(),
      ])
      const list = Array.isArray(profiles) ? profiles : []
      set({
        profiles: list,
        subscriptions: Array.isArray(subs) ? subs : [],
        activeProfileId: activeProfileId || '',
        busySubId: '',
        notice: `Подписка обновлена (${list.length} локаций всего)`,
      })
      if (list.length > 0) {
        void get().startQuickPingAll(true)
      }
    } catch (e: unknown) {
      set({ busySubId: '', error: e instanceof Error ? e.message : String(e) })
    }
  },

  deleteSubscription: async (subId: string) => {
    set({ busySubId: subId, error: '', notice: '' })
    try {
      const profiles = await DeleteSubscription(subId)
      const [subs, activeProfileId] = await Promise.all([
        GetSubscriptions().catch(() => [] as Subscription[]),
        GetActiveProfileID(),
      ])
      set({
        profiles: Array.isArray(profiles) ? profiles : [],
        subscriptions: Array.isArray(subs) ? subs : [],
        activeProfileId: activeProfileId || '',
        busySubId: '',
        notice: 'Подписка удалена (локации сохранены в архив на 7 дней)',
      })
    } catch (e: unknown) {
      set({ busySubId: '', error: e instanceof Error ? e.message : String(e) })
    }
  },

  toggleSubPin: async (subId: string) => {
    try {
      const subs = await ToggleSubscriptionPin(subId)
      const settings = await GetSettings().catch(() => null)
      set({
        subscriptions: Array.isArray(subs) ? subs : get().subscriptions,
        manualPinned: settings ? Boolean(settings.manualPinned) : get().manualPinned,
      })
    } catch (e: unknown) {
      set({ error: e instanceof Error ? e.message : String(e) })
    }
  },

  toggleSubCollapse: async (subId: string) => {
    try {
      const subs = await ToggleSubscriptionCollapse(subId)
      const settings = await GetSettings().catch(() => null)
      set({
        subscriptions: Array.isArray(subs) ? subs : get().subscriptions,
        manualCollapsed: settings ? Boolean(settings.manualCollapsed) : get().manualCollapsed,
      })
    } catch (e: unknown) {
      set({ error: e instanceof Error ? e.message : String(e) })
    }
  },

  setAllSubsCollapsed: async (collapsed: boolean) => {
    try {
      const subs = await SetAllSubscriptionsCollapsed(collapsed)
      set({
        subscriptions: Array.isArray(subs) ? subs : get().subscriptions,
        manualCollapsed: collapsed,
      })
    } catch (e: unknown) {
      set({ error: e instanceof Error ? e.message : String(e) })
    }
  },

  setSubscriptionOrder: async (orderedSubIds: string[]) => {
    try {
      const subs = await SetSubscriptionOrder(orderedSubIds)
      set({
        subscriptions: Array.isArray(subs) ? subs : get().subscriptions,
      })
    } catch (e: unknown) {
      set({ error: e instanceof Error ? e.message : String(e) })
    }
  },

  setSubscriptionTags: async (subId: string, tags: string[]) => {
    try {
      const subs = await SetSubscriptionTags(subId, tags)
      set({
        subscriptions: Array.isArray(subs) ? subs : get().subscriptions,
      })
    } catch (e: unknown) {
      set({ error: e instanceof Error ? e.message : String(e) })
    }
  },

  startQuickPingAll: async (force = true) => {
    const curMode = get().probeSettings?.quickPingMode || ''
    await get().startQuickPingWithMode(curMode, force)
  },

  startQuickPingWithMode: async (mode: string, force = true) => {
    const profs = get().profiles
    const total = profs.length
    if (total === 0) return
    const refMap: Record<string, boolean> = {}
    if (force) {
      for (const p of profs) {
        refMap[p.id] = true
      }
    }
    const runToken = `run-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
    set({
      busyPing: true,
      refreshingIds: refMap,
      error: '',
      activeRunToken: runToken,
      probeProgress: { running: true, done: 0, total, currentName: '' },
    })
    try {
      const targetMode = (mode || get().probeSettings?.quickPingMode || 'smart_universal').trim()
      const prog = await StartQuickPingWithMode(targetMode, force, runToken)
      if (get().activeRunToken !== runToken) return
      if (!prog.running) {
        set({ busyPing: false, refreshingIds: {}, probeProgress: prog })
      }
    } catch (e: unknown) {
      if (get().activeRunToken !== runToken) return
      set({
        busyPing: false,
        refreshingIds: {},
        probeProgress: null,
        error: e instanceof Error ? e.message : String(e),
      })
    }
  },

  startQuickPingForSubscription: async (subId: string, force = true) => {
    const cleanSub = (subId || '').trim()
    if (!cleanSub) {
      await get().startQuickPingAll(force)
      return
    }
    const allProfs = get().profiles
    const knownSubIds = new Set(get().subscriptions.map((s) => s.id))
    const scoped =
      cleanSub === '__manual__'
        ? allProfs.filter((p) => !p.subId || !knownSubIds.has(p.subId))
        : allProfs.filter((p) => p.subId === cleanSub)
    if (scoped.length === 0) return

    const refMap: Record<string, boolean> = {}
    for (const p of scoped) {
      refMap[p.id] = true
    }
    const runToken = `sub-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
    set({
      busyPing: true,
      refreshingIds: refMap,
      error: '',
      activeRunToken: runToken,
      probeProgress: { running: true, done: 0, total: scoped.length, currentName: '' },
    })
    try {
      const targetMode = (get().probeSettings?.quickPingMode || 'smart_universal').trim()
      const prog = await StartQuickPingForSubscription(cleanSub, targetMode, force, runToken)
      if (get().activeRunToken !== runToken) return
      if (!prog.running) {
        set({ busyPing: false, refreshingIds: {}, probeProgress: prog })
      }
    } catch (e: unknown) {
      if (get().activeRunToken !== runToken) return
      set({
        busyPing: false,
        refreshingIds: {},
        probeProgress: null,
        error: e instanceof Error ? e.message : String(e),
      })
    }
  },

  setPingLoadMode: async (loadMode: string) => {
    const clean = (loadMode || 'default').trim()
    try {
      const cur = get().probeSettings || (await GetProbeSettings())
      if (cur) {
        const updated = await UpdateProbeSettings({
          ...cur,
          pingLoadMode: clean as ProbeSettings['pingLoadMode'],
        })
        if (updated) set({ probeSettings: updated })
      }
    } catch {}
  },

  setQuickPingModeAndRun: async (mode: string) => {
    const clean = (mode || '').trim()
    if (!clean) return
    // Persisting user-selected latency mode keeps toolbar <select> and "Пинг" button 100% consistent
    // (availability_only stays a convenient 1-click check when clicked from the dedicated button).
    if (clean !== 'availability_only') {
      try {
        const cur = get().probeSettings || (await GetProbeSettings())
        if (cur) {
          const updated = await UpdateProbeSettings({ ...cur, quickPingMode: clean as ProbeSettings['quickPingMode'] })
          if (updated) set({ probeSettings: updated })
        }
      } catch {}
    }
    await get().startQuickPingWithMode(clean, true)
  },

  forceRefreshAll: async () => {
    try {
      await InvalidateProbeCache()
    } catch {}
    set({ probeResults: {} })
    await get().startQuickPingAll(true)
  },

  cancelQuickPing: async () => {
    // Immediately release UI state (< 100ms target) and invalidate active runToken so late events are dropped
    set((s) => ({
      busyPing: false,
      refreshingIds: {},
      activeRunToken: `cancelled-${Date.now()}`,
      probeProgress: s.probeProgress ? { ...s.probeProgress, running: false } : null,
    }))
    try {
      await CancelQuickPing()
    } catch {
      // Already cancelled
    }
  },

  pingAll: async () => {
    if (get().busyPing) {
      await get().cancelQuickPing()
      return
    }
    await get().startQuickPingAll(true)
  },

  startFullProbe: async (id: string, force = false) => {
    const totalSteps = (get().probeSettings?.layersMask ?? 15) & 1 ? 4 : 3
    set((s) => ({
      streamingLayers: force ? { ...s.streamingLayers, [id]: {} } : s.streamingLayers,
      fullProbeState: {
        ...s.fullProbeState,
        [id]: { active: true, step: 0, totalSteps, currentLayer: 'TCP' },
      },
    }))
    try {
      await StartFullProbe(id, force)
    } catch (e: unknown) {
      set((s) => {
        const nextFull = { ...s.fullProbeState }
        delete nextFull[id]
        return {
          fullProbeState: nextFull,
          error: e instanceof Error ? e.message : String(e),
        }
      })
    }
  },

  cancelFullProbe: async (id: string) => {
    // Immediate UI idle (< 100ms)
    set((s) => {
      const nextFull = { ...s.fullProbeState }
      delete nextFull[id]
      return { fullProbeState: nextFull }
    })
    try {
      await CancelFullProbe(id)
    } catch {}
  },

  cancelAllProbes: async () => {
    set((s) => ({
      busyPing: false,
      fullProbeState: {},
      probeProgress: s.probeProgress ? { ...s.probeProgress, running: false } : null,
    }))
    try {
      await CancelAllProbes()
    } catch {}
  },

  runSpeedTest: async (id: string) => {
    set((s) => ({ speedTestingIds: { ...s.speedTestingIds, [id]: true } }))
    try {
      const layer = await RunSpeedTest(id)
      const all = await GetAllProbeResults().catch(() => null)
      set((s) => {
        const nextSpeed = { ...s.speedTestingIds }
        delete nextSpeed[id]
        return {
          speedTestingIds: nextSpeed,
          probeResults: all ? toProbeMap(all) : s.probeResults,
          streamingLayers: {
            ...s.streamingLayers,
            [id]: { ...(s.streamingLayers[id] || {}), [LayerName.LayerData]: layer },
          },
        }
      })
      return layer
    } catch (e: unknown) {
      set((s) => {
        const nextSpeed = { ...s.speedTestingIds }
        delete nextSpeed[id]
        return {
          speedTestingIds: nextSpeed,
          error: e instanceof Error ? e.message : String(e),
        }
      })
      return null
    }
  },

  selectProfile: async (id: string) => {
    try {
      await SelectProfile(id)
      set({ activeProfileId: id, error: '' })
      // Smart default: switching server triggers non-blocking streaming Full probe for the new server
      void get().startFullProbe(id, false)
    } catch (e: unknown) {
      set({ error: e instanceof Error ? e.message : String(e) })
    }
  },

  deleteProfile: async (id: string) => {
    try {
      const profiles = await DeleteProfile(id)
      const activeProfileId = await GetActiveProfileID()
      set((s) => {
        const nextProbes = { ...s.probeResults }
        delete nextProbes[id]
        const nextStream = { ...s.streamingLayers }
        delete nextStream[id]
        const nextFull = { ...s.fullProbeState }
        delete nextFull[id]
        return {
          profiles: Array.isArray(profiles) ? profiles : [],
          activeProfileId: activeProfileId || '',
          probeResults: nextProbes,
          streamingLayers: nextStream,
          fullProbeState: nextFull,
        }
      })
    } catch {}
  },

  setCustomIcon: async (profileId: string, icon: string) => {
    const profiles = await SetProfileIcon(profileId, icon)
    set({ profiles: Array.isArray(profiles) ? profiles : [] })
  },

  setSubscriptionIcon: async (subId: string, icon: string) => {
    const subs = await SetSubscriptionIcon(subId, icon)
    set({ subscriptions: Array.isArray(subs) ? subs : get().subscriptions })
  },

  setSubscriptionExpiryDisplay: async (subId: string, format: string, label: string, warnDays: number) => {
    const subs = await SetSubscriptionExpiryDisplay(subId, format, label, warnDays)
    set({ subscriptions: Array.isArray(subs) ? subs : get().subscriptions })
  },

  dismissSubRefreshDiff: async (subId: string) => {
    const subs = await DismissSubscriptionRefreshDiff(subId)
    set({ subscriptions: Array.isArray(subs) ? subs : get().subscriptions })
  },

  setSubUpdatesState: async (subId: string, hidden: boolean, markRead: boolean) => {
    const subs = await SetSubscriptionUpdatesState(subId, hidden, markRead)
    set({ subscriptions: Array.isArray(subs) ? subs : get().subscriptions })
  },

  resetSubCustomizations: async (subId: string) => {
    const profiles = await ResetSubscriptionCustomizations(subId)
    const subs = await GetSubscriptions().catch(() => get().subscriptions)
    set({
      profiles: Array.isArray(profiles) ? profiles : get().profiles,
      subscriptions: Array.isArray(subs) ? subs : get().subscriptions,
      notice: 'Названия, иконки и теги подписки возвращены к оригиналу из ключа.',
    })
  },

  setProfileStyle: async (profileId: string, style: CardStyle) => {
    const profiles = await SetProfileStyle(profileId, style)
    set({ profiles: Array.isArray(profiles) ? profiles : [] })
  },

  setProtocolFilter: (proto: string) => set({ protocolFilter: proto }),
  clearMessages: () => set({ error: '', notice: '' }),
}))
