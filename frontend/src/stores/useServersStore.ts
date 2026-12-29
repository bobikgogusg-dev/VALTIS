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
  StartFullProbeWithToken,
  StartQuickPingForProfile,
  StartQuickPingForSubscription,
  StartQuickPingWithMode,
  ToggleSubscriptionCollapse,
  ToggleSubscriptionPin,
  TriggerAutoRefreshOnOpen,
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
import { pushToast } from './useToastStore'
import { playSoundEffect } from '../utils/sounds'
import { evaluateProfileForMaxAnonymity, getSubscriptionRestrictions } from '../utils/privacyFilter'

export interface FullProbeProgress {
  active: boolean
  step: number
  totalSteps: number
  currentLayer: string
  runToken?: string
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
  probeResult?: ProbeResult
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
    ownVpnActive?: boolean
    externalTunActive?: boolean
    tcpFallbackOk?: boolean
    slow?: boolean
    latencyMs: number
    connectMs?: number
    httpStatus?: number
    connectionReused?: boolean
    responseKind?: string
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
    timestampUnixMs?: number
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
  subShowIPOverrides: Record<string, boolean>
  busySubId: string
  activeProfileId: string
  device: DeviceInfo | null
  protocolFilter: string
  probeResults: Record<string, ProbeResult>
  refreshingIds: Record<string, boolean>
  runningProfileIds: Record<string, boolean>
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
  startQuickPingForProfile: (profileId: string, force?: boolean) => Promise<void>
  runAvailabilityOnce: () => Promise<void>
  selectPingModeOnly: (mode: string) => Promise<boolean>
  setQuickPingModeAndRun: (mode: string) => Promise<void>
  setPingLoadMode: (loadMode: string) => Promise<void>
  patchProbeSettings: (patch: Partial<ProbeSettings>) => Promise<ProbeSettings | null>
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
  setSubShowIPOverride: (subId: string, show: boolean) => void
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

let syncInFlight: Promise<void> | null = null
let activeFlushQuickBatch: (() => void) | null = null
let probeMutationRev = 0
let probeSettingsSaveQueue: Promise<unknown> = Promise.resolve()
let activeBatchFailCount = 0
let activeBatchTotalCount = 0
let activeBatchLastFailName = ''
let activeBatchLastFailId = ''
let activeBatchLastFailReason = ''

function notifyAfterSubFetch(
  prevSubs: Subscription[],
  nextSubs: Subscription[],
  profiles: Profile[],
  privacyMode?: string,
) {
  const prevHashById = new Map(prevSubs.map((s) => [s.id, s.updatesHash || '']))
  const newUnread = nextSubs.filter(
    (s) =>
      s.updates &&
      s.updates.length > 0 &&
      s.updatesHash &&
      s.updatesHash !== s.updatesReadHash &&
      prevHashById.get(s.id) !== s.updatesHash,
  )
  if (newUnread.length > 0) {
    playSoundEffect('announcement')
  }

  const parts: string[] = []
  if ((privacyMode || '').toLowerCase() === 'maximum' && profiles.length > 0) {
    const blocked = profiles.filter((p) => !evaluateProfileForMaxAnonymity(p).allowed).length
    if (blocked > 0) {
      parts.push(
        `Режим Макс. анонимности скрыл ${blocked} из ${profiles.length} локаций (Авто, РФ-выходы/мосты). Снять: Настройки -> Безопасность.`,
      )
    }
  }
  const restrictedSubs = nextSubs
    .map((s) => ({ sub: s, locks: getSubscriptionRestrictions(s) }))
    .filter((x) => x.locks.length > 0)
  if (restrictedSubs.length > 0) {
    const first = restrictedSubs[0]
    const labels = first.locks
      .slice(0, 3)
      .map((l) => l.label)
      .join(', ')
    const extra = first.locks.length > 3 ? ` (+${first.locks.length - 3})` : ''
    parts.push(
      `Ограничения владельца ключа «${first.sub.name}»: ${labels}${extra}. Детали и переключение на другой ключ доступны в Настройках ключа.`,
    )
  }
  if (parts.length > 0) {
    pushToast({
      kind: 'warn',
      title: 'Ограничения после обновления ключа',
      message: parts.join(' '),
      durationMs: 7500,
    })
  }
}

function mergeFreshProbeMaps(
  current: Record<string, ProbeResult>,
  incoming: Record<string, ProbeResult>,
): Record<string, ProbeResult> {
  const out: Record<string, ProbeResult> = { ...incoming }
  for (const [id, cur] of Object.entries(current)) {
    const inc = out[id]
    if (!inc) {
      out[id] = cur
      continue
    }
    const curTs = cur.timestampUnixMs || 0
    const incTs = inc.timestampUnixMs || 0
    if (curTs > incTs) {
      out[id] = cur
    }
  }
  return out
}

function countEnabledFullLayers(layersMask?: number): number {
  const raw = (layersMask ?? 15) & (1 | 2 | 4 | 8)
  const eff = raw === 0 ? (2 | 4 | 8) : raw
  let count = 0
  if (eff & 2) count++
  if (eff & 4) count++
  if (eff & 8) count++
  if (eff & 1) count++
  return count
}

function firstEnabledFullLayerLabel(layersMask?: number): string {
  const raw = (layersMask ?? 15) & (1 | 2 | 4 | 8)
  const eff = raw === 0 ? (2 | 4 | 8) : raw
  if (eff & 2) return 'TCP'
  if (eff & 4) return 'TLS'
  if (eff & 8) return 'Protocol'
  if (eff & 1) return 'ICMP'
  return 'TCP'
}

export const useServersStore = create<ServersStore>((set, get) => ({
  profiles: [],
  subscriptions: [],
  manualPinned: false,
  manualCollapsed: false,
  subShowIPOverrides: {},
  busySubId: '',
  activeProfileId: '',
  device: null,
  protocolFilter: 'ALL',
  probeResults: {},
  refreshingIds: {},
  runningProfileIds: {},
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
      if (!curTok) return
      set((s) => {
        const nextResults = { ...s.probeResults }
        const nextRefreshing = { ...s.refreshingIds }
        const nextRunning = { ...s.runningProfileIds }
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
          delete nextRefreshing[id]
          delete nextRunning[id]

          // Prefer authoritative Go ProbeResult when supplied (eliminates divergent frontend stats & fake timestamps!)
          if (data.probeResult && data.probeResult.locationId) {
            nextResults[id] = data.probeResult
          } else {
            const method = qr.method || LayerName.LayerTCP
            const isAlive =
              (qr.status === QuickStatus.QuickStatusOK || qr.status === QuickStatus.QuickStatusDegraded) &&
              qr.latencyMs >= 0
            const latencyVal = isAlive ? qr.latencyMs : -1
            const prev = nextResults[id]
            const isProtoURLTest = method === LayerName.LayerProtocol
            const methodLabel =
              (qr.methodLabel || '').trim() ||
              (isProtoURLTest ? `URLTest via ${(qr.protocol || 'PROXY').toUpperCase()}` : String(method))
            const tsUnixMs =
              qr.timestampUnixMs && qr.timestampUnixMs > 0
                ? qr.timestampUnixMs
                : qr.timestamp
                  ? Date.parse(qr.timestamp) || Date.now()
                  : Date.now()

            let nextRes: ProbeResult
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
                    timestampUnixMs: tsUnixMs,
                  } as ProbeResult)
            } else {
              const tcpFallback = Boolean(qr.tcpFallbackOk)
              const prevFails = prev?.consecutiveFails || 0
              const nextFails = qr.fromCache ? prevFails : isAlive ? 0 : prevFails + 1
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
                    ? 'TCP порт открыт, но прокси не ответил'
                    : qr.errorCode || '',
              }
              const protoHealth = isProtoURLTest
                ? isAlive
                  ? latencyVal >= 0 && latencyVal < 250
                    ? Health.HealthGreen
                    : Health.HealthYellow
                  : Health.HealthRed
                : ('' as Health)
              nextRes = {
                locationId: id,
                name: qr.name || '',
                protocol: qr.protocol || '',
                target: qr.target || '',
                mode: ProbeMode.ModeQuick,
                quickStatus: qr.status,
                layers: [tcpLayer],
                latencyMs: latencyVal,
                connectMs: qr.connectMs || 0,
                httpStatus: qr.httpStatus || 0,
                connectionReused: Boolean(qr.connectionReused),
                responseKind: qr.responseKind || '',
                lastGoodLatencyMs:
                  isAlive && latencyVal > 0 && !qr.availabilityOnly && isProtoURLTest
                    ? latencyVal
                    : prev?.lastGoodLatencyMs || (prev && prev.latencyMs > 0 ? prev.latencyMs : 0),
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
                tunActive: Boolean(qr.externalTunActive ?? qr.tunActive),
                ownVpnActive: Boolean(qr.ownVpnActive),
                externalTunActive: Boolean(qr.externalTunActive ?? qr.tunActive),
                tcpFallbackOk: tcpFallback,
                slow: Boolean(qr.slow || (isAlive && latencyVal >= 1000)),
                hostKind: qr.hostKind,
                suspicious: Boolean(qr.suspicious),
                cacheSource: qr.cacheSource || CacheSource.CacheSourceLive,
                locationAlive: isAlive,
                protocolWorking: isProtoURLTest && isAlive,
                protocolTested: isProtoURLTest,
                protocolDetail: isProtoURLTest
                  ? isAlive
                    ? `${methodLabel}${qr.endpointLabel ? ` (${qr.endpointLabel})` : ''} OK`
                    : tcpFallback
                      ? 'TCP порт открыт, но прокси не ответил'
                      : qr.errorCode || 'proxy failed'
                  : qr.errorCode || '',
                health: protoHealth,
                healthReason: isProtoURLTest
                  ? isAlive
                    ? 'proxy ok'
                    : qr.errorCode || 'proxy unreachable'
                  : qr.errorCode || '',
                successRatePct: 0,
                consecutiveFails: isProtoURLTest ? nextFails : 0,
                autoDisabled: false,
                fromCache: Boolean(qr.fromCache),
                timestamp: qr.timestamp || '',
                timestampUnixMs: tsUnixMs,
              } as ProbeResult
            }
            nextResults[id] = nextRes
          }

          lastTotal = data.total ?? lastTotal
          lastDone = data.done ?? lastDone + 1
          lastName = data.name || qr.name || lastName
          if (qr.externalTunActive) lastTunActive = true
        }

        if (!changed) return s
        return {
          probeResults: nextResults,
          refreshingIds: nextRefreshing,
          runningProfileIds: nextRunning,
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
    activeFlushQuickBatch = flushQuickBatch

    try {
      offPartial = Events.On('probe:partial', (ev) => {
        const data = unwrapEventData<ProbePartialPayload>(ev)
        if (!data) return

        // 1. Streaming Quick Ping result (micro-batched every 85ms for smooth 60fps UI on 100+ nodes!)
        if (data.mode === ProbeMode.ModeQuick && data.quickResult) {
          const curTok = get().activeRunToken
          if (!curTok || data.runToken !== curTok) return
          const qr = data.quickResult
          const pr = data.probeResult
          activeBatchTotalCount++
          const st = qr.status || pr?.quickStatus
          const lat = qr.latencyMs ?? pr?.latencyMs ?? -1
          const isFail =
            (st === QuickStatus.QuickStatusTimeout || st === QuickStatus.QuickStatusError) && lat < 0
          if (isFail) {
            activeBatchFailCount++
            activeBatchLastFailName = data.name || qr.name || pr?.name || ''
            activeBatchLastFailId = data.locationId || qr.locationId || pr?.locationId || ''
            activeBatchLastFailReason = qr.errorCode || pr?.healthReason || 'timeout'
          }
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
            const curFull = s.fullProbeState[id]
            // Strict runToken match prevents delayed events from Full A hijacking Full B!
            if (curFull?.runToken && data.runToken !== curFull.runToken) {
              return s
            }
            if (!curFull && data.runToken) {
              return s
            }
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
                  runToken: curFull?.runToken || data.runToken,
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
          if (!curTok || data.runToken !== curTok) return
          flushQuickBatch()
          probeMutationRev++
          const fails = activeBatchFailCount
          const tot = data.total ?? activeBatchTotalCount
          const failName = activeBatchLastFailName
          const failId = activeBatchLastFailId
          const failReason = activeBatchLastFailReason
          activeBatchFailCount = 0
          activeBatchTotalCount = 0
          activeBatchLastFailName = ''
          activeBatchLastFailId = ''
          activeBatchLastFailReason = ''
          set((s) => ({
            busyPing: false,
            refreshingIds: {},
            runningProfileIds: {},
            activeRunToken: '',
            lastQuickElapsedMs: data.elapsedMs || s.lastQuickElapsedMs,
            probeProgress: {
              running: false,
              done: data.done ?? s.probeProgress?.done ?? s.profiles.length,
              total: data.total ?? s.probeProgress?.total ?? s.profiles.length,
              currentName: '',
              tunActive: s.probeProgress?.tunActive,
              tunAdapters: s.probeProgress?.tunAdapters,
            },
          }))
          if (fails > 0) {
            const cleanReason =
              failReason === 'blocked_by_ip_policy'
                ? 'владелец ключа запретил прямой пинг'
                : failReason === 'custom_url_missing'
                  ? 'не указан свой HTTPS URL'
                  : failReason === 'dns_fail' || failReason === 'fakeip_dns_detected'
                    ? 'ошибка DNS / FakeIP'
                    : failReason === 'timeout'
                      ? 'таймаут замера'
                      : failReason || 'ошибка замера'
            if (fails === 1 && failName) {
              pushToast({
                kind: 'warn',
                title: 'Локация не проверена на пинг (?)',
                message: `«${failName}»: ${cleanReason}. Нажмите на «?» или на саму локацию, чтобы проверить снова или подключиться.`,
                action: failId
                  ? {
                      label: 'Перепроверить',
                      onClick: () => void get().startQuickPingForProfile(failId, true),
                    }
                  : undefined,
              })
            } else {
              pushToast({
                kind: 'warn',
                title: `Не проверено на пинг: ${fails} из ${Math.max(tot, fails)} (?)`,
                message: `Произошла ошибка замера (${cleanReason}) - эти локации отмечены «?». Это не значит, что они не работают: нажмите на «?» для повторной проверки или выберите локацию сами.`,
              })
            }
          }
          return
        }

        if (data.mode === ProbeMode.ModeFull && data.locationId) {
          const id = data.locationId
          probeMutationRev++
          set((s) => {
            const curFull = s.fullProbeState[id]
            if (curFull?.runToken && data.runToken !== curFull.runToken) {
              return s
            }
            const nextFull = { ...s.fullProbeState }
            delete nextFull[id]
            const nextStream = { ...s.streamingLayers }
            delete nextStream[id]
            let nextResults = s.probeResults
            if (data.result) {
              const prev = s.probeResults[id]
              // Do NOT overwrite a working Quick URLTest result in the server list when Full Probe's direct TLS fails!
              if (prev && prev.mode === ProbeMode.ModeQuick && prev.protocolWorking && prev.latencyMs > 0) {
                nextResults = {
                  ...s.probeResults,
                  [id]: {
                    ...prev,
                    layers: data.result.layers || prev.layers,
                    history: data.result.history || prev.history,
                    successRatePct: data.result.successRatePct ?? prev.successRatePct,
                  },
                }
              } else {
                nextResults = { ...s.probeResults, [id]: data.result }
              }
            }
            return {
              fullProbeState: nextFull,
              streamingLayers: nextStream,
              probeResults: nextResults,
            }
          })
          return
        }

        if (data.mode === ProbeMode.ModeSpeed && data.locationId) {
          const id = data.locationId
          probeMutationRev++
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
          // Require strict token match when a batch is currently running so a delayed cancel from batch A
          // can NEVER abort a newly started batch B!
          if (curTok && (!data.runToken || data.runToken !== curTok)) return
          flushQuickBatch()
          set((s) => ({
            busyPing: false,
            refreshingIds: {},
            runningProfileIds: {},
            activeRunToken: '',
            probeProgress: s.probeProgress ? { ...s.probeProgress, running: false } : null,
          }))
          return
        }
        if (data.mode === ProbeMode.ModeFull && data.locationId) {
          const id = data.locationId
          set((s) => {
            const curFull = s.fullProbeState[id]
            if (curFull?.runToken && (!data.runToken || curFull.runToken !== data.runToken)) {
              return s
            }
            const nextFull = { ...s.fullProbeState }
            delete nextFull[id]
            const nextStream = { ...s.streamingLayers }
            delete nextStream[id]
            return { fullProbeState: nextFull, streamingLayers: nextStream }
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
      activeFlushQuickBatch = null
      offPartial()
      offComplete()
      offCancelled()
      set({ eventsBound: false })
    }
  },

  sync: async () => {
    if (syncInFlight) {
      return syncInFlight
    }
    const run = (async () => {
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
        const incomingProbes = toProbeMap(probes)
        // Sanitize any stale target/exitIp if a profile now hides its IP (hide-server-ip=1 or user hide)
        const hiddenIds = new Set(list.filter((p) => !p.address || p.address.includes('скрыт')).map((p) => p.id))
        const mergedProbes: Record<string, ProbeResult> = get().busyPing
          ? { ...incomingProbes, ...get().probeResults }
          : incomingProbes
        for (const id of hiddenIds) {
          const pr = mergedProbes[id]
          if (pr && (pr.target || pr.exitIp)) {
            mergedProbes[id] = { ...pr, target: '', exitIp: '' }
          }
        }
        set({
          profiles: list,
          subscriptions: subList,
          manualPinned: Boolean(settings?.manualPinned),
          manualCollapsed: Boolean(settings?.manualCollapsed),
          activeProfileId: activeProfileId || '',
          device: device || null,
          probeResults: mergedProbes,
          probeSettings: probeSettings || get().probeSettings,
          autoQuickRan: get().autoQuickRan || list.length > 0 || subList.length > 0,
          initialLoading: false,
          error: '',
        })
        if (firstRun) {
          const wantRefresh = Boolean(autoCfg?.autoRefreshOnOpen) && subList.length > 0
          const wantPing = autoCfg ? Boolean(autoCfg.autoPingOnOpen) : true
          if (wantRefresh) {
            // Strictly honors per-subscription LockAutoRefresh & AutoUpdateEnabled=false!
            void TriggerAutoRefreshOnOpen()
              .then(async () => {
                const [freshProfs, freshSubs, freshActive] = await Promise.all([
                  GetProfiles().catch(() => list),
                  GetSubscriptions().catch(() => subList),
                  GetActiveProfileID().catch(() => activeProfileId || ''),
                ])
                set({
                  profiles: Array.isArray(freshProfs) ? freshProfs : list,
                  subscriptions: Array.isArray(freshSubs) ? freshSubs : subList,
                  activeProfileId: freshActive || '',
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
      } finally {
        syncInFlight = null
      }
    })()
    syncInFlight = run
    return run
  },

  syncProbes: async () => {
    const startRev = probeMutationRev
    try {
      const [probes, probeSettings] = await Promise.all([
        GetAllProbeResults(),
        GetProbeSettings(),
      ])
      const incoming = toProbeMap(probes)
      set((s) => ({
        probeResults:
          probeMutationRev !== startRev || s.busyPing
            ? mergeFreshProbeMaps(s.probeResults, incoming)
            : incoming,
        probeSettings,
      }))
    } catch {
      // Ignore outside Wails runtime
    }
  },

  importRaw: async (raw: string) => {
    const prevSubs = get().subscriptions
    set({ busyImport: true, error: '', notice: '' })
    try {
      const profiles = await ImportProfiles(raw)
      const [subs, activeProfileId, settings] = await Promise.all([
        GetSubscriptions().catch(() => [] as Subscription[]),
        GetActiveProfileID(),
        GetSettings().catch(() => null),
      ])
      const list = Array.isArray(profiles) ? profiles : []
      const nextSubs = Array.isArray(subs) ? subs : []
      set({
        profiles: list,
        subscriptions: nextSubs,
        activeProfileId: activeProfileId || '',
        autoQuickRan: true, // Prevent a follow-up sync() from launching a duplicate startup ping batch!
        busyImport: false,
        notice: `Загружено локаций: ${list.length}`,
      })
      notifyAfterSubFetch(prevSubs, nextSubs, list, settings?.privacyMode)
      if (list.length > 0) {
        // Ping only the newly imported subscription when adding alongside existing keys; otherwise ping all.
        const prevSubIds = new Set(prevSubs.map((s) => s.id))
        const addedSubs = nextSubs.filter((s) => !prevSubIds.has(s.id))
        if (prevSubs.length > 0 && addedSubs.length === 1) {
          void get().startQuickPingForSubscription(addedSubs[0].id, true)
        } else {
          void get().startQuickPingAll(true)
        }
      }
      return true
    } catch (e: unknown) {
      set({ busyImport: false, error: e instanceof Error ? e.message : String(e) })
      return false
    }
  },

  refreshSubscription: async () => {
    const prevSubs = get().subscriptions
    set({ busyImport: true, error: '', notice: '' })
    try {
      const profiles = await RefreshSubscriptions()
      const [subs, activeProfileId, autoCfg, settings] = await Promise.all([
        GetSubscriptions().catch(() => [] as Subscription[]),
        GetActiveProfileID(),
        GetAutomationConfig().catch(() => null),
        GetSettings().catch(() => null),
      ])
      const list = Array.isArray(profiles) ? profiles : []
      const nextSubs = Array.isArray(subs) ? subs : []
      set({
        profiles: list,
        subscriptions: nextSubs,
        activeProfileId: activeProfileId || '',
        busyImport: false,
        notice: `Подписки обновлены (${list.length} локаций)`,
      })
      notifyAfterSubFetch(prevSubs, nextSubs, list, settings?.privacyMode)
      if (list.length > 0 && (autoCfg ? Boolean(autoCfg.autoPingAfterRefresh) : true)) {
        void get().startQuickPingAll(true)
      }
    } catch (e: unknown) {
      set({ busyImport: false, error: e instanceof Error ? e.message : String(e) })
    }
  },

  refreshSingleSub: async (subId: string) => {
    const prevSubs = get().subscriptions
    set({ busySubId: subId, error: '', notice: '' })
    try {
      const profiles = await RefreshSingleSubscription(subId)
      const [subs, activeProfileId, autoCfg, settings] = await Promise.all([
        GetSubscriptions().catch(() => [] as Subscription[]),
        GetActiveProfileID(),
        GetAutomationConfig().catch(() => null),
        GetSettings().catch(() => null),
      ])
      const list = Array.isArray(profiles) ? profiles : []
      const nextSubs = Array.isArray(subs) ? subs : []
      set({
        profiles: list,
        subscriptions: nextSubs,
        activeProfileId: activeProfileId || '',
        busySubId: '',
        notice: `Подписка обновлена (${list.length} локаций всего)`,
      })
      notifyAfterSubFetch(prevSubs, nextSubs, list, settings?.privacyMode)
      if (list.length > 0 && (autoCfg ? Boolean(autoCfg.autoPingAfterRefresh) : true)) {
        void get().startQuickPingForSubscription(subId, true)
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
    const runMap: Record<string, boolean> = {}
    for (const p of profs) {
      runMap[p.id] = true
      if (force) refMap[p.id] = true
    }
    const runToken = `run-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
    set({
      busyPing: true,
      refreshingIds: refMap,
      runningProfileIds: runMap,
      error: '',
      activeRunToken: runToken,
      probeProgress: { running: true, done: 0, total, currentName: '' },
    })
    try {
      const targetMode = (mode || get().probeSettings?.quickPingMode || 'clash_unified').trim()
      const prog = await StartQuickPingWithMode(targetMode, force, runToken)
      if (get().activeRunToken !== runToken) return
      if (!prog.running) {
        set({ busyPing: false, refreshingIds: {}, runningProfileIds: {}, activeRunToken: '', probeProgress: prog })
      } else {
        set((s) => ({
          probeProgress: {
            ...(s.probeProgress || prog),
            running: true,
            tunActive: prog.tunActive,
            tunAdapters: prog.tunAdapters,
          },
        }))
      }
    } catch (e: unknown) {
      if (get().activeRunToken !== runToken) return
      set({
        busyPing: false,
        refreshingIds: {},
        runningProfileIds: {},
        activeRunToken: '',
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
    const runMap: Record<string, boolean> = {}
    for (const p of scoped) {
      refMap[p.id] = true
      runMap[p.id] = true
    }
    const runToken = `sub-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
    set({
      busyPing: true,
      refreshingIds: refMap,
      runningProfileIds: runMap,
      error: '',
      activeRunToken: runToken,
      probeProgress: { running: true, done: 0, total: scoped.length, currentName: '' },
    })
    try {
      const targetMode = (get().probeSettings?.quickPingMode || 'clash_unified').trim()
      const prog = await StartQuickPingForSubscription(cleanSub, targetMode, force, runToken)
      if (get().activeRunToken !== runToken) return
      if (!prog.running) {
        set({ busyPing: false, refreshingIds: {}, runningProfileIds: {}, activeRunToken: '', probeProgress: prog })
      } else {
        set((s) => ({
          probeProgress: {
            ...(s.probeProgress || prog),
            running: true,
            tunActive: prog.tunActive,
            tunAdapters: prog.tunAdapters,
          },
        }))
      }
    } catch (e: unknown) {
      if (get().activeRunToken !== runToken) return
      set({
        busyPing: false,
        refreshingIds: {},
        runningProfileIds: {},
        activeRunToken: '',
        probeProgress: null,
        error: e instanceof Error ? e.message : String(e),
      })
    }
  },

  startQuickPingForProfile: async (profileId: string, force = true) => {
    const cleanId = (profileId || '').trim()
    if (!cleanId) return
    const runToken = `prof-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
    set({
      busyPing: true,
      refreshingIds: { [cleanId]: true },
      runningProfileIds: { [cleanId]: true },
      error: '',
      activeRunToken: runToken,
      probeProgress: { running: true, done: 0, total: 1, currentName: '' },
    })
    try {
      const targetMode = (get().probeSettings?.quickPingMode || 'clash_unified').trim()
      const prog = await StartQuickPingForProfile(cleanId, targetMode, force, runToken)
      if (get().activeRunToken !== runToken) return
      if (!prog.running) {
        set({ busyPing: false, refreshingIds: {}, runningProfileIds: {}, activeRunToken: '', probeProgress: prog })
      }
    } catch (e: unknown) {
      if (get().activeRunToken !== runToken) return
      set({
        busyPing: false,
        refreshingIds: {},
        runningProfileIds: {},
        activeRunToken: '',
        probeProgress: null,
        error: e instanceof Error ? e.message : String(e),
      })
    }
  },

  patchProbeSettings: async (patch: Partial<ProbeSettings>) => {
    const run = async (): Promise<ProbeSettings | null> => {
      const cur = get().probeSettings || (await GetProbeSettings())
      if (!cur) return null
      const merged = { ...cur, ...patch } as ProbeSettings
      const updated = await UpdateProbeSettings(merged)
      if (updated) set({ probeSettings: updated })
      return updated || null
    }
    const chained = probeSettingsSaveQueue.then(run, run)
    probeSettingsSaveQueue = chained.catch(() => {})
    return chained
  },

  setPingLoadMode: async (loadMode: string) => {
    const clean = (loadMode || 'default').trim()
    try {
      await get().patchProbeSettings({
        pingLoadMode: clean as ProbeSettings['pingLoadMode'],
      })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось сохранить режим нагрузки пинга' })
    }
  },

  runAvailabilityOnce: async () => {
    await get().startQuickPingWithMode('availability_only', true)
  },

  selectPingModeOnly: async (mode: string) => {
    const clean = (mode || '').trim()
    if (!clean) return false
    try {
      const saved = await get().patchProbeSettings({ quickPingMode: clean as ProbeSettings['quickPingMode'] })
      if (!saved || saved.quickPingMode !== clean) {
        pushToast({ kind: 'error', message: 'Не удалось сохранить режим пинга' })
        return false
      }
      return true
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось сохранить режим пинга' })
      return false
    }
  },

  setQuickPingModeAndRun: async (mode: string) => {
    const clean = (mode || '').trim()
    if (!clean) return
    const ok = await get().selectPingModeOnly(clean)
    if (!ok) return
    // If user chose Custom URL but has not configured one yet, keep the inline Custom URL bar visible without spamming errors
    if (clean === 'custom_cloudflare' && !(get().probeSettings?.customPingUrl || '').trim()) {
      return
    }
    await get().startQuickPingWithMode(clean, true)
  },

  forceRefreshAll: async () => {
    // force=true inside startQuickPingAll already clears network TTL caches while preserving history & LastGoodLatencyMs!
    await get().startQuickPingAll(true)
  },

  cancelQuickPing: async () => {
    // Flush any already-buffered partial results BEFORE invalidating runToken so completed nodes aren't lost!
    if (activeFlushQuickBatch) {
      activeFlushQuickBatch()
    }
    set((s) => ({
      busyPing: false,
      refreshingIds: {},
      runningProfileIds: {},
      activeRunToken: '',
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
    const mask = get().probeSettings?.layersMask
    const totalSteps = countEnabledFullLayers(mask)
    const firstLayer = firstEnabledFullLayerLabel(mask)
    const runToken = `full-${id}-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
    set((s) => ({
      streamingLayers: force ? { ...s.streamingLayers, [id]: {} } : s.streamingLayers,
      fullProbeState: {
        ...s.fullProbeState,
        [id]: { active: true, step: 0, totalSteps, currentLayer: firstLayer, runToken },
      },
    }))
    try {
      await StartFullProbeWithToken(id, force, runToken)
    } catch (e: unknown) {
      set((s) => {
        if (s.fullProbeState[id]?.runToken !== runToken) return s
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
    if (activeFlushQuickBatch) {
      activeFlushQuickBatch()
    }
    set((s) => ({
      busyPing: false,
      refreshingIds: {},
      runningProfileIds: {},
      activeRunToken: '',
      fullProbeState: {},
      streamingLayers: {},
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
      const updatedOne = all ? all[id] : undefined
      probeMutationRev++
      set((s) => {
        const nextSpeed = { ...s.speedTestingIds }
        delete nextSpeed[id]
        return {
          speedTestingIds: nextSpeed,
          probeResults: updatedOne ? { ...s.probeResults, [id]: updatedOne } : s.probeResults,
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
  setSubShowIPOverride: (subId: string, show: boolean) =>
    set((s) => ({ subShowIPOverrides: { ...s.subShowIPOverrides, [subId]: show } })),
  clearMessages: () => set({ error: '', notice: '' }),
}))
