import React, { useCallback, useEffect, useRef, useState } from 'react'
import {
  Activity,
  AlertTriangle,
  BarChart3,
  Bell,
  Building2,
  ChevronDown,
  ChevronUp,
  Cpu,
  Globe,
  KeyRound,
  Keyboard,
  Lock,
  Network,
  Palette,
  Play,
  RefreshCw,
  Route,
  Save,
  Shield,
  Sliders,
  Sparkles,
  Split,
  Square,
  Terminal,
  type LucideIcon,
} from 'lucide-react'
import {
  CheckForUpdates,
  GetClientIdentityPresets,
  GetCrashReportState,
  GetCustomProtocols,
  GetDeviceInfo,
  GetPacketTuning,
  GetPingConfig,
  GetPingLoadCatalog,
  GetPingModeCatalog,
  GetPingOrderCatalog,
  GetPingStats,
  GetProbeDebugLogs,
  GetProbeEvents,
  GetProbeSettings,
  GetServerPool,
  GetSpikeActionCatalog,
  GetSubscriptionHealth,
  OpenExternalURL,
  PreviewCrashReport,
  RefreshServerPoolHealth,
  ResetWindowSize,
  ResolveProviderSubscription,
  RunPingProbe,
  SaveWindowSize,
  SelfHealRefreshSubscriptions,
  SendCrashReport,
  SetAnimationsEnabled,
  SetClientIdentity,
  SetCloseToTray,
  SetCrashReportOptIn,
  SetHideServerIPs,
  SetProxyGuardEnabled,
  TestCustomPingURL,
  UpdatePacketTuning,
  UpdatePingConfig,
  UpdateProbeSettings,
  ValidateCustomPingURL,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { ClientIdentityPreset, CustomPingTestResult, PacketTuningSnapshot, Profile } from '../../wailsjs/valtis-next/backend/core/models'
import type { DeviceInfo } from '../../wailsjs/valtis-next/backend/hwid/models'
import type { Config as PingConfig, Stats as PingStats } from '../../wailsjs/valtis-next/backend/ping/models'
import type { Node as PoolNode } from '../../wailsjs/valtis-next/backend/pool/models'
import type {
  HealthTransitionEvent,
  PingLoadInfo,
  PingModeInfo,
  PingOrderInfo,
  Settings as ProbeSettings,
  SpikeActionInfo,
} from '../../wailsjs/valtis-next/backend/probe/models'
import type { CustomProtocolSpec } from '../../wailsjs/valtis-next/backend/protocols/registry/models'
import type { Status as SubHealthStatus } from '../../wailsjs/valtis-next/backend/subscription/models'
import type { State as CrashState } from '../../wailsjs/valtis-next/backend/telemetry/models'
import type { CheckResult as UpdateCheckResult } from '../../wailsjs/valtis-next/backend/update/models'
import { version } from '../../package.json'
import valtisLogoPng from '../assets/branding/valtis-logo.png'
import { AegisProtocolTab } from '../components/AegisProtocolTab'
import { AutomationTab } from '../components/AutomationTab'
import { BackupWebDAVSection } from '../components/BackupWebDAVSection'
import { useBranding } from '../components/BrandingProvider'
import { ConnectionsTab } from '../components/ConnectionsTab'
import { CustomizationTab } from '../components/CustomizationTab'
import { DNSTab } from '../components/DNSTab'
import { DiagnosticsTab } from '../components/DiagnosticsTab'
import { NotificationsTab } from '../components/NotificationsTab'
import { PingChart } from '../components/PingChart'
import { PING_DISPLAY_STYLE_OPTIONS, PingTest } from '../components/PingTest'
import { ProbeDetailsModal } from '../components/ProbeDetailsModal'
import { RoutingTab } from '../components/RoutingTab'
import { SecurityTab } from '../components/SecurityTab'
import { stripFlagEmojis } from '../components/ServerIcon'
import { ShortcutsTab } from '../components/ShortcutsTab'
import { SplitTunnelTab } from '../components/SplitTunnelTab'
import { SubscriptionLocationsTab } from '../components/SubscriptionLocationsTab'
import { SubscriptionScopeBar, type ScopedTabId } from '../components/SubscriptionScopeBar'
import { TunnelTab } from '../components/TunnelTab'
import { SegmentControl, TactileButton, ToggleSwitch } from '../components/ui/Controls'
import { InfoButton } from '../components/ui/InfoButton'
import { Tooltip } from '../components/ui/Tooltip'
import { useI18n } from '../i18n'
import { resolveInterface, useAppearanceStore } from '../stores/useAppearanceStore'
import { useConnectionStore } from '../stores/useConnectionStore'
import { useServersStore } from '../stores/useServersStore'
import { useSettingsStore } from '../stores/useSettingsStore'
import { pushToast } from '../stores/useToastStore'

function openAboutLink(url: string) {
  void OpenExternalURL(url).catch(() => {
    pushToast({
      kind: 'error',
      message: 'Не удалось открыть ссылку',
    })
  })
}

interface AdvancedPageProps {
  aboutRef?: React.Ref<HTMLElement>
  initialTab?: string
  initialSubId?: string
  navigationSeq?: number
  onBack: () => void
}

type AdvTab =
  | 'security'
  | 'aegis'
  | 'tunnel'
  | 'keyinfo'
  | 'routing'
  | 'split'
  | 'dns'
  | 'auto'
  | 'connections'
  | 'ping'
  | 'packets'
  | 'custom'
  | 'stats'
  | 'logs'
  | 'notifications'
  | 'shortcuts'
  | 'provider'
  | 'system'

const PING_TYPES = [
  { id: 'tcp', label: 'TCP Handshake (порт 443, по умолчанию)' },
  { id: 'tls', label: 'TLS Handshake (SNI)' },
  { id: 'icmp', label: 'ICMP Echo (требует прав администратора, fallback -> TCP)' },
  { id: 'protocol', label: 'VALTIS-Aegis (Adaptive Protocol)' },
  { id: 'throughput', label: 'Throughput Probe (100 KB)' },
]

const PROBE_LAYERS = [
  { bit: 2, name: 'TCP', desc: 'L1 Handshake (Quick + Full)', adminWarn: false },
  { bit: 4, name: 'TLS', desc: 'L2 SNI Handshake (Full)', adminWarn: false },
  { bit: 8, name: 'Protocol', desc: 'L3 VALTIS-Aegis / AnyTLS / VLESS (Full)', adminWarn: false },
  { bit: 1, name: 'ICMP', desc: 'L4 Echo (опционально)', adminWarn: true },
]

const SIDEBAR_GROUPS: { group: string; items: { id: AdvTab; label: string; icon: LucideIcon }[] }[] = [
  {
    group: 'Основное',
    items: [
      { id: 'security', label: 'Безопасность', icon: Shield },
      { id: 'aegis', label: 'VALTIS-Aegis', icon: Cpu },
      { id: 'tunnel', label: 'Туннель', icon: Network },
      { id: 'keyinfo', label: 'Ключ и локации', icon: KeyRound },
      { id: 'routing', label: 'Маршруты', icon: Route },
      { id: 'split', label: 'Split Tunneling', icon: Split },
      { id: 'dns', label: 'DNS', icon: Globe },
    ],
  },
  {
    group: 'Сеть и пробы',
    items: [
      { id: 'connections', label: 'Соединения', icon: Activity },
      { id: 'auto', label: 'Автоматизация', icon: Sparkles },
      { id: 'ping', label: 'Пинг и пробы', icon: Activity },
      { id: 'packets', label: 'Пакеты', icon: Sliders },
      { id: 'custom', label: 'Кастомизация', icon: Palette },
    ],
  },
  {
    group: 'Система',
    items: [
      { id: 'stats', label: 'Статистика', icon: BarChart3 },
      { id: 'logs', label: 'Логи ядра', icon: Terminal },
      { id: 'notifications', label: 'Уведомления', icon: Bell },
      { id: 'shortcuts', label: 'Горячие клавиши', icon: Keyboard },
      { id: 'provider', label: 'Провайдер', icon: Building2 },
      { id: 'system', label: 'Система', icon: Cpu },
    ],
  },
]

// 4 niche/admin tabs tucked under "Еще (4)" in Minimalist mode; all 14 essential user tabs stay immediately visible.
const EXTRA_TABS = new Set<AdvTab>([
  'connections',
  'packets',
  'shortcuts',
  'provider',
])

const VALID_TABS = new Set<AdvTab>(SIDEBAR_GROUPS.flatMap((g) => g.items.map((i) => i.id)))
const SCOPED_TABS = new Set<AdvTab>(['security', 'tunnel', 'routing', 'dns', 'auto', 'ping'])

export const AdvancedPage: React.FC<AdvancedPageProps> = ({ aboutRef, initialTab, initialSubId, navigationSeq, onBack }) => {
  const normalizedInitial: AdvTab =
    initialTab && VALID_TABS.has(initialTab as AdvTab) ? (initialTab as AdvTab) : 'security'
  const [tab, setTab] = useState<AdvTab>(normalizedInitial)
  const [selectedSubId, setSelectedSubId] = useState<string>(initialSubId || '')
  const [showExtraTabs, setShowExtraTabs] = useState<boolean>(() => EXTRA_TABS.has(normalizedInitial))
  const appearance = useAppearanceStore((s) => s.appearance)
  const { expanded: uiExpanded } = resolveInterface(appearance)
  const extraRevealed = uiExpanded || showExtraTabs || EXTRA_TABS.has(tab)
  const visibleGroups = SIDEBAR_GROUPS.map((group) => ({
    ...group,
    items: group.items.filter((item) => uiExpanded || !EXTRA_TABS.has(item.id)),
  })).filter((group) => group.items.length > 0)
  const extraItems = SIDEBAR_GROUPS.flatMap((group) => group.items).filter((item) => EXTRA_TABS.has(item.id))

  useEffect(() => {
    if (initialTab && VALID_TABS.has(initialTab as AdvTab)) {
      setTab(initialTab as AdvTab)
      if (EXTRA_TABS.has(initialTab as AdvTab)) {
        setShowExtraTabs(true)
      }
    }
  }, [initialTab, navigationSeq])

  useEffect(() => {
    if (initialSubId !== undefined) {
      setSelectedSubId(initialSubId)
    }
  }, [initialSubId])
  const { lang, setLang, t } = useI18n()
  const { settings, saving, patch: patchSettings, sync: syncSettings } = useSettingsStore()
  const { logs, refreshLogs, refreshKillSwitchService } = useConnectionStore()
  const {
    profiles,
    subscriptions,
    probeResults,
    refreshingIds,
    runningProfileIds,
    streamingLayers,
    fullProbeState,
    speedTestingIds,
    probeProgress,
    lastQuickElapsedMs,
    busyPing,
    sync: syncServers,
    syncProbes,
    startQuickPingAll,
    forceRefreshAll,
    cancelQuickPing,
    startFullProbe,
    cancelFullProbe,
    runSpeedTest,
  } = useServersStore()
  const { brand, providerState, loading: providerBusy, error: providerErr, loadFromURL, resetToVanilla } = useBranding()

  // Core protocol & system preferences
  const [protocolMode, setProtocolMode] = useState(settings?.protocolMode || 'native')
  const [preferredProto, setPreferredProto] = useState(settings?.preferredProto || 'valtis-aegis')
  const [killSwitch, setKillSwitch] = useState(settings?.killSwitch ?? false)
  const [batteryMode, setBatteryMode] = useState(settings?.batteryMode ?? false)
  const [closeToTray, setCloseToTray] = useState(settings?.closeToTray ?? true)
  const [proxyGuard, setProxyGuard] = useState(settings?.proxyGuard ?? true)
  const [animationsOn, setAnimationsOn] = useState(settings?.animationsEnabled !== false)
  const [hideServerIPs, setHideServerIPs] = useState(settings?.hideServerIps !== false)
  const [idMode, setIdMode] = useState(settings?.clientIdentityMode || 'valtis')
  const [customClientName, setCustomClientName] = useState(settings?.customClientName || '')
  const [idPresets, setIdPresets] = useState<ClientIdentityPreset[]>([])
  const [deviceInfo, setDeviceInfo] = useState<DeviceInfo | null>(null)
  const [winWidthDraft, setWinWidthDraft] = useState(String(settings?.windowWidth || 1120))
  const [winHeightDraft, setWinHeightDraft] = useState(String(settings?.windowHeight || 740))
  const [sysNotice, setSysNotice] = useState('')
  const [seed, setSeed] = useState(String(settings?.seed ?? 42))

  // Probe & Ping
  const [pingCfg, setPingCfg] = useState<PingConfig | null>(null)
  const [pingStats, setPingStats] = useState<PingStats | null>(null)
  const [pingModes, setPingModes] = useState<PingModeInfo[]>([])
  const [pingOrders, setPingOrders] = useState<PingOrderInfo[]>([])
  const [pingLoads, setPingLoads] = useState<PingLoadInfo[]>([])
  const [spikeActions, setSpikeActions] = useState<SpikeActionInfo[]>([])
  const [probeCfg, setProbeCfg] = useState<ProbeSettings | null>(null)
  const [probeEvents, setProbeEvents] = useState<HealthTransitionEvent[]>([])
  const [probeDebugLogs, setProbeDebugLogs] = useState<string[]>([])
  const [probeModalProfile, setProbeModalProfile] = useState<Profile | null>(null)
  const [nowMs, setNowMs] = useState(() => Date.now())
  const [pingBusy, setPingBusy] = useState(false)
  const [pingMsg, setPingMsg] = useState('')
  const [customUrlTesting, setCustomUrlTesting] = useState(false)
  const [customUrlTestRes, setCustomUrlTestRes] = useState<CustomPingTestResult | null>(null)
  const customUrlTestSeqRef = useRef(0)
  const updateAppearance = useAppearanceStore((s) => s.update)

  // Packet Tuning
  const [pktSnap, setPktSnap] = useState<PacketTuningSnapshot | null>(null)
  const [sniDraft, setSniDraft] = useState('')
  const [alpnDraft, setAlpnDraft] = useState('h2, http/1.1')
  const [pktMsg, setPktMsg] = useState('')
  const [pktSaving, setPktSaving] = useState(false)

  // Provider Mode
  const [provURL, setProvURL] = useState('')
  const [provPubKey, setProvPubKey] = useState('')
  const [provUUID, setProvUUID] = useState('')
  const [provMsg, setProvMsg] = useState('')
  const [customProtos, setCustomProtos] = useState<CustomProtocolSpec[]>([])

  // System
  const [updRes, setUpdRes] = useState<UpdateCheckResult | null>(null)
  const [updMsg, setUpdMsg] = useState('')
  const [crashState, setCrashState] = useState<CrashState | null>(null)
  const [crashPreview, setCrashPreview] = useState('')
  const [crashEndpoint, setCrashEndpoint] = useState('')
  const [crashMsg, setCrashMsg] = useState('')
  const [poolNodes, setPoolNodes] = useState<PoolNode[]>([])
  const [subHealth, setSubHealth] = useState<SubHealthStatus | null>(null)

  const loadAdvancedData = useCallback(async () => {
    try {
      const [pc, ps, prCfg, prEv, prLogs, pk, cp, cs, pn, sh, presets, dev, pmCat, poCat, plCat, spCat] = await Promise.all([
        GetPingConfig(),
        GetPingStats(),
        GetProbeSettings(),
        GetProbeEvents(),
        GetProbeDebugLogs(),
        GetPacketTuning(),
        GetCustomProtocols(),
        GetCrashReportState(),
        GetServerPool(),
        GetSubscriptionHealth(),
        GetClientIdentityPresets().catch(() => []),
        GetDeviceInfo().catch(() => null),
        GetPingModeCatalog().catch(() => []),
        GetPingOrderCatalog().catch(() => []),
        GetPingLoadCatalog().catch(() => []),
        GetSpikeActionCatalog().catch(() => []),
      ])
      setPingCfg(pc)
      setPingStats(ps)
      setPingModes(pmCat || [])
      setPingOrders(poCat || [])
      setPingLoads(plCat || [])
      setSpikeActions(spCat || [])
      setProbeCfg(prCfg)
      setProbeEvents(prEv || [])
      setProbeDebugLogs(prLogs || [])
      setPktSnap(pk)
      setSniDraft((pk.tuning.sniPool || []).join(', '))
      setAlpnDraft((pk.tuning.alpn || []).join(', '))
      setCustomProtos(cp || [])
      setCrashState(cs)
      setPoolNodes(pn || [])
      setSubHealth(sh)
      setIdPresets(presets || [])
      if (dev) setDeviceInfo(dev)
      if (cs?.pendingReport) {
        setCrashPreview(await PreviewCrashReport().catch(() => ''))
      }
    } catch {
      // Ignore in browser preview without Wails runtime
    }
  }, [])

  const settingsHydratedRef = useRef(false)

  useEffect(() => {
    if (selectedSubId && !subscriptions.some((s) => s.id === selectedSubId)) {
      setSelectedSubId('')
    }
  }, [selectedSubId, subscriptions])

  useEffect(() => {
    void syncSettings()
    void refreshLogs()
    void refreshKillSwitchService()
    void loadAdvancedData()
    const id = window.setInterval(() => setNowMs(Date.now()), 10_000)
    return () => window.clearInterval(id)
  }, [syncSettings, refreshLogs, refreshKillSwitchService, loadAdvancedData])

  useEffect(() => {
    if (!settings) return
    setProtocolMode(settings.protocolMode)
    setPreferredProto(settings.preferredProto)
    setKillSwitch(settings.killSwitch)
    setBatteryMode(settings.batteryMode)
    setCloseToTray(settings.closeToTray ?? true)
    setProxyGuard(settings.proxyGuard ?? true)
    setAnimationsOn(settings.animationsEnabled !== false)
    setHideServerIPs(settings.hideServerIps !== false)
    if (!settingsHydratedRef.current) {
      settingsHydratedRef.current = true
      setIdMode(settings.clientIdentityMode || 'valtis')
      setCustomClientName(settings.customClientName || '')
      if (settings.windowWidth && settings.windowWidth >= 640) setWinWidthDraft(String(settings.windowWidth))
      if (settings.windowHeight && settings.windowHeight >= 460) setWinHeightDraft(String(settings.windowHeight))
      setSeed(String(settings.seed))
    }
  }, [settings])

  const saveGeneralPatch = async (overrides: Partial<{ killSwitch: boolean; protocolMode: string; preferredProto: string; batteryMode: boolean; seed: number }>) => {
    const ok = await patchSettings((fresh) => ({
      ...fresh,
      ...(overrides.protocolMode !== undefined ? { protocolMode: overrides.protocolMode } : {}),
      ...(overrides.preferredProto !== undefined ? { preferredProto: overrides.preferredProto } : {}),
      ...(overrides.killSwitch !== undefined ? { killSwitch: overrides.killSwitch } : {}),
      ...(overrides.batteryMode !== undefined ? { batteryMode: overrides.batteryMode } : {}),
      ...(overrides.seed !== undefined ? { seed: overrides.seed } : {}),
    }))
    if (!ok) {
      pushToast({ kind: 'error', message: 'Не удалось сохранить настройки. Попробуйте снова.' })
    }
  }

  const handleTestDraftCustomURL = async () => {
    if (!probeCfg) return
    const seq = ++customUrlTestSeqRef.current
    const draftURL = probeCfg.customPingUrl || ''
    setCustomUrlTestRes(null)
    setCustomUrlTesting(true)
    setPingMsg('')
    try {
      const res = await TestCustomPingURL(draftURL, '')
      if (customUrlTestSeqRef.current !== seq) return
      setCustomUrlTestRes(res)
      if (res.ok) {
        setPingMsg(
          `Custom URL OK: ${res.latencyMs}ms${res.connectMs ? ` (подключение ${res.connectMs}ms)` : ''}${res.httpStatus ? ` · HTTP ${res.httpStatus}` : ''}${res.connectionReused ? ' · keep-alive' : ' · cold'}${res.colo ? ` · POP ${res.colo}` : ''}${res.routeUsed ? ` · ${res.routeUsed}` : ''}`,
        )
      } else {
        setPingMsg(`Ошибка Custom URL: ${res.errorMessage || res.errorCode || 'нет ответа'}`)
      }
    } catch (e: unknown) {
      if (customUrlTestSeqRef.current !== seq) return
      setPingMsg(e instanceof Error ? e.message : String(e))
    } finally {
      if (customUrlTestSeqRef.current === seq) {
        setCustomUrlTesting(false)
      }
    }
  }

  const handleSaveProbeSettings = async (): Promise<boolean> => {
    if (!probeCfg) return false
    setPingMsg('')
    try {
      const draft = { ...probeCfg }
      const requestedCustom = (draft.customPingUrl || '').trim()
      if (requestedCustom) {
        const val = await ValidateCustomPingURL(requestedCustom)
        if (!val.valid) {
          setPingMsg(`Ошибка URL пинга: ${val.error || 'укажите публичный https:// домен (приватные IP и нестандартные порты запрещены)'}. Предыдущий рабочий URL сохранен.`)
          return false
        }
        draft.customPingUrl = val.normalizedUrl
      }
      const requestedProv = (draft.providerEndpoint || '').trim()
      const updated = await UpdateProbeSettings(draft)
      setProbeCfg(updated)
      if (pingCfg) {
        const upPing = await UpdatePingConfig({ ...pingCfg, intervalSec: updated.intervalSec })
        setPingCfg(upPing)
      }
      await syncProbes()
      if (requestedProv && !updated.providerEndpoint) {
        setPingMsg('Предупреждение: URL провайдера отклонен фильтром безопасности (локальные IP и нестандартные порты запрещены).')
      } else {
        setPingMsg('Настройки probe-движка сохранены (интервал с джиттером +/-30%).')
      }
      return true
    } catch (e: unknown) {
      setPingMsg(e instanceof Error ? e.message : String(e))
      return false
    }
  }

  const handleToggleProbeLayer = (bit: number) => {
    if (!probeCfg) return
    const nextMask = (probeCfg.layersMask & bit) !== 0 ? probeCfg.layersMask & ~bit : probeCfg.layersMask | bit
    setProbeCfg({ ...probeCfg, layersMask: nextMask === 0 ? 2 : nextMask })
  }

  const handleTestAllLocations = async () => {
    setPingMsg('')
    // If user changed mode or draft Custom URL on this screen without clicking Save first, apply draft first!
    if (probeCfg) {
      const savedOK = await handleSaveProbeSettings()
      if (!savedOK) return
    }
    await startQuickPingAll(true)
    try {
      const ev = await GetProbeEvents()
      setProbeEvents(ev || [])
    } catch {}
  }

  const handleRunProbe = async (overrideType?: string) => {
    if (!pingCfg) return
    setPingBusy(true)
    setPingMsg('')
    try {
      const type = overrideType || pingCfg.type
      const target = type === 'throughput' ? pingCfg.throughputUrl || pingCfg.endpoint : pingCfg.endpoint
      const sample = await RunPingProbe(type, target, pingCfg.sniDonor)
      const st = await GetPingStats()
      setPingStats(st)
      const fbPrefix = sample.fallbackNotice ? `${sample.fallbackNotice} · ` : ''
      setPingMsg(
        sample.ok
          ? `${fbPrefix}OK: ${sample.latencyMs.toFixed(1)} ms (${sample.type.toUpperCase()})${sample.throughputMbps ? ` · ${sample.throughputMbps.toFixed(1)} Mbps` : ''}`
          : `Ошибка: ${sample.error}`,
      )
    } catch (e: unknown) {
      setPingMsg(e instanceof Error ? e.message : String(e))
    } finally {
      setPingBusy(false)
    }
  }

  const handleSavePackets = async () => {
    if (!pktSnap) return
    setPktSaving(true)
    setPktMsg('')
    try {
      const parsedSni = sniDraft
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean)
      const parsedAlpn = alpnDraft
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean)
      const next = {
        ...pktSnap.tuning,
        sniPool: parsedSni,
        userSniPool: parsedSni,
        alpn: parsedAlpn,
      }
      const updated = await UpdatePacketTuning(next)
      setPktSnap(updated)
      setSniDraft((updated.tuning.sniPool || []).join(', '))
      setAlpnDraft((updated.tuning.alpn || []).join(', '))
      setPktMsg('Пакетные настройки применены (Hot Reload).')
    } catch (e: unknown) {
      setPktMsg(e instanceof Error ? e.message : String(e))
    } finally {
      setPktSaving(false)
    }
  }

  const handleLoadProvider = async () => {
    setProvMsg('')
    const ok = await loadFromURL(provURL, provPubKey)
    if (ok) {
      await loadAdvancedData()
      setProvMsg('Подписанный конфиг провайдера применен.')
    }
  }

  const handleImportProviderSub = async () => {
    setProvMsg('')
    try {
      const list = await ResolveProviderSubscription(provUUID)
      await syncServers()
      setProvMsg(`Подписка провайдера загружена (${list.length} серверов).`)
    } catch (e: unknown) {
      setProvMsg(e instanceof Error ? e.message : String(e))
    }
  }

  const lockedMap = pktSnap?.constraints.locked || {}
  const lockReasons = pktSnap?.constraints.lockReasons || {}
  const isLocked = (k: string) => Boolean(lockedMap[k])

  return (
    <div className="flex-1 min-h-0 flex flex-col md:flex-row overflow-hidden bg-transparent vt-page-enter">
      {/* Compact Horizontal Tab Strip on <768px split-screen */}
      <nav
        aria-label="Разделы настроек"
        className="md:hidden shrink-0 border-b border-white/[0.08] vt-shell px-2.5 py-2 flex items-center gap-1.5 overflow-x-auto"
      >
        {visibleGroups.flatMap((grp) => grp.items).map((item) => {
          const Icon = item.icon
          const active = tab === item.id
          return (
            <button
              key={item.id}
              type="button"
              aria-current={active ? 'page' : undefined}
              onClick={() => setTab(item.id)}
              className={`vt-btn shrink-0 px-2.5 py-1.5 rounded-lg text-[11px] ${
                active
                  ? 'bg-[#171C24] text-[#F8FAFC] font-medium border border-valtis-cyan/35'
                  : 'text-[#B8C6D8] hover:text-[#F8FAFC] bg-transparent border border-white/[0.06]'
              }`}
            >
              <Icon
                className={`w-3.5 h-3.5 shrink-0 ${active ? 'text-valtis-cyan' : 'text-[#94A3B8]'}`}
                strokeWidth={1.6}
              />
              <span>{item.label}</span>
            </button>
          )
        })}
        {!uiExpanded && extraRevealed && extraItems.map((item) => {
          const Icon = item.icon
          const active = tab === item.id
          return (
            <button
              key={item.id}
              type="button"
              aria-current={active ? 'page' : undefined}
              onClick={() => setTab(item.id)}
              className={`vt-btn shrink-0 px-2.5 py-1.5 rounded-lg text-[11px] ${
                active
                  ? 'bg-[#171C24] text-[#F8FAFC] font-medium border border-valtis-cyan/35'
                  : 'text-[#B8C6D8] hover:text-[#F8FAFC] bg-transparent border border-white/[0.06]'
              }`}
            >
              <Icon
                className={`w-3.5 h-3.5 shrink-0 ${active ? 'text-valtis-cyan' : 'text-[#94A3B8]'}`}
                strokeWidth={1.6}
              />
              <span>{item.label}</span>
            </button>
          )
        })}
        {!uiExpanded && (
          <button
            type="button"
            aria-expanded={extraRevealed}
            onClick={() => setShowExtraTabs((v) => !v)}
            className="vt-btn shrink-0 px-2.5 py-1.5 rounded-lg text-[11px] text-[var(--valtis-primary)] border border-[rgb(var(--valtis-primary-rgb)/0.35)] bg-[rgb(var(--valtis-primary-rgb)/0.08)]"
          >
            {extraRevealed ? (
              <>
                <ChevronUp className="w-3.5 h-3.5 shrink-0" strokeWidth={1.7} />
                <span>Скрыть доп. ({extraItems.length})</span>
              </>
            ) : (
              <>
                <ChevronDown className="w-3.5 h-3.5 shrink-0" strokeWidth={1.7} />
                <span>Еще ({extraItems.length})</span>
              </>
            )}
          </button>
        )}
      </nav>

      {/* Left Precision Sidebar (Desktop md+) */}
      <aside
        data-blur="true"
        className="hidden md:flex md:flex-col w-[196px] lg:w-[220px] shrink-0 border-r border-white/[0.08] vt-shell vt-glass overflow-y-auto py-3 px-2.5 space-y-4"
      >
        {visibleGroups.map((grp) => (
          <div key={grp.group} className="space-y-0.5">
            <div className="px-2.5 pb-1 text-[10px] font-mono uppercase tracking-wider text-[#94A3B8]">
              {grp.group}
            </div>
            {grp.items.map((item) => {
              const Icon = item.icon
              const active = tab === item.id
              return (
                <button
                  key={item.id}
                  type="button"
                  aria-current={active ? 'page' : undefined}
                  onClick={() => setTab(item.id)}
                  className={`vt-btn w-full justify-start px-2.5 py-2 rounded-lg text-xs ${
                    active
                      ? 'bg-[#171C24] text-[#F8FAFC] font-medium border border-white/10 shadow-[inset_0_1px_0_rgba(255,255,255,0.08),0_1px_3px_rgba(0,0,0,0.45)]'
                      : 'text-[#B8C6D8] hover:text-[#F8FAFC] hover:bg-white/[0.04] border border-transparent'
                  }`}
                >
                  <Icon
                    className={`w-4 h-4 shrink-0 ${active ? 'text-valtis-cyan' : 'text-[#94A3B8]'}`}
                    strokeWidth={1.6}
                  />
                  <span className="truncate">{item.label}</span>
                </button>
              )
            })}
          </div>
        ))}
        {!uiExpanded && (
          <div className="pt-2 border-t border-white/[0.08] space-y-1">
            <button
              type="button"
              aria-expanded={extraRevealed}
              onClick={() => setShowExtraTabs((v) => !v)}
              className="vt-btn w-full justify-start px-2.5 py-2 rounded-lg text-xs text-[var(--valtis-primary)] hover:bg-[rgb(var(--valtis-primary-rgb)/0.10)] border border-[rgb(var(--valtis-primary-rgb)/0.28)]"
            >
              {extraRevealed ? (
                <>
                  <ChevronUp className="w-4 h-4 shrink-0" strokeWidth={1.7} />
                  <span className="truncate">Скрыть доп. ({extraItems.length})</span>
                </>
              ) : (
                <>
                  <ChevronDown className="w-4 h-4 shrink-0" strokeWidth={1.7} />
                  <span className="truncate">Еще ({extraItems.length})</span>
                </>
              )}
            </button>
            {extraRevealed && (
              <div className="space-y-0.5 pt-1">
                {extraItems.map((item) => {
                  const Icon = item.icon
                  const active = tab === item.id
                  return (
                    <button
                      key={item.id}
                      type="button"
                      aria-current={active ? 'page' : undefined}
                      onClick={() => setTab(item.id)}
                      className={`vt-btn w-full justify-start px-2.5 py-2 rounded-lg text-xs ${
                        active
                          ? 'bg-[#171C24] text-[#F8FAFC] font-medium border border-white/10 shadow-[inset_0_1px_0_rgba(255,255,255,0.08),0_1px_3px_rgba(0,0,0,0.45)]'
                          : 'text-[#B8C6D8] hover:text-[#F8FAFC] hover:bg-white/[0.04] border border-transparent'
                      }`}
                    >
                      <Icon
                        className={`w-4 h-4 shrink-0 ${active ? 'text-valtis-cyan' : 'text-[#94A3B8]'}`}
                        strokeWidth={1.6}
                      />
                      <span className="truncate">{item.label}</span>
                    </button>
                  )
                })}
              </div>
            )}
          </div>
        )}
      </aside>

      {/* Right Scrollable Settings Content Pane */}
      <main className="flex-1 min-w-0 overflow-y-auto vt-server-stage px-4 md:px-6 py-4 md:py-5">
        <div className="max-w-3xl mx-auto">
          {SCOPED_TABS.has(tab) && (
            <SubscriptionScopeBar
              activeTab={tab as ScopedTabId}
              selectedSubId={selectedSubId}
              onSelectSubId={setSelectedSubId}
              onBackToMain={onBack}
            />
          )}
          {tab === 'connections' && <ConnectionsTab />}
          {tab === 'security' && (
            <SecurityTab
              killSwitchEnabled={killSwitch}
              onToggleKillSwitch={(next) => {
                setKillSwitch(next)
                void saveGeneralPatch({ killSwitch: next })
              }}
              initialSubId={selectedSubId || '__global__'}
              onScopeChange={(sub) => setSelectedSubId(sub)}
              onBack={onBack}
            />
          )}

          {tab === 'aegis' && <AegisProtocolTab />}
          {tab === 'tunnel' && selectedSubId === '' && <TunnelTab />}
          {tab === 'keyinfo' && <SubscriptionLocationsTab />}
          {tab === 'routing' && selectedSubId === '' && <RoutingTab />}
          {tab === 'split' && <SplitTunnelTab />}
          {tab === 'dns' && selectedSubId === '' && <DNSTab />}
          {tab === 'auto' && selectedSubId === '' && <AutomationTab />}
          {tab === 'custom' && <CustomizationTab />}
          {tab === 'stats' && <DiagnosticsTab />}
          {tab === 'notifications' && <NotificationsTab />}
          {tab === 'shortcuts' && <ShortcutsTab />}

          {/* LOGS TAB */}
          {tab === 'logs' && (
            <div className="space-y-4 text-xs">
              <div className="flex items-center justify-between gap-3 pb-3 border-b border-[#262626]">
                <div>
                  <h2 className="text-sm font-semibold text-[#EDEDED]">Логи ядра sing-box</h2>
                  <p className="text-[#8A8A8A] mt-0.5">Поток событий встроенного движка, входящих портов и DNS.</p>
                </div>
                <TactileButton
                  variant="secondary"
                  size="sm"
                  onClick={() => void refreshLogs()}
                  icon={<RefreshCw className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />}
                >
                  <span>Обновить</span>
                </TactileButton>
              </div>
              <pre className="p-3.5 rounded-lg bg-[#141414] border border-[#262626] font-mono text-[11px] leading-relaxed text-[#EDEDED] max-h-[65vh] overflow-y-auto whitespace-pre-wrap select-text">
                {logs.length > 0 ? logs.join('\n') : 'Логи появятся после запуска подключения.'}
              </pre>
            </div>
          )}

          {/* PING & PROBE TAB */}
          {tab === 'ping' && selectedSubId === '' && !probeCfg && (
            <div className="rounded-lg border border-[#262626] bg-[#141414] p-6 text-xs text-[#94A3B8] space-y-2">
              <div className="text-sm font-semibold text-[#EDEDED]">Загрузка настроек пинга и проб...</div>
              <p>Если вкладка открыта в предпросмотре без ядра VALTIS, запустите десктопное приложение для управления настройками проб.</p>
            </div>
          )}

          {tab === 'ping' && selectedSubId === '' && probeCfg && (
            <div className="space-y-6 text-xs">
              <div className="flex items-center justify-between gap-3 pb-3 border-b border-[#262626]">
                <div>
                  <h2 className="text-sm font-semibold text-[#EDEDED]">Пинг и 5-уровневый Probe</h2>
                  <p className="text-[#8A8A8A] mt-0.5">
                    Реальный per-protocol URLTest / handshake, медиана из 3 проб, джиттер и мониторинг деградации.
                  </p>
                </div>
                <TactileButton
                  variant="primary"
                  size="sm"
                  onClick={() => void handleSaveProbeSettings()}
                  icon={<Save className="w-3.5 h-3.5" strokeWidth={1.7} />}
                >
                  <span>Сохранить</span>
                </TactileButton>
              </div>

              {/* 8 Ping & Availability Modes (Top-5 Honest + Availability + Handshake + TCP) */}
              <div className="rounded-lg border border-[#262626] bg-[#141414] divide-y divide-[#262626]">
                <div className="px-4 py-3 space-y-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-1.5">
                      <span className="text-[#F8FAFC] font-medium">Режим проверки пинга и доступности (Топ-5 честных методов)</span>
                      <InfoButton
                        tone="accent"
                        heading="Как выбрать честный тест пинга?"
                        body={
                          'Топ-5 честных методов (Clash/Mihomo Unified Delay #2 по умолчанию, VALTIS Smart 2.0 #1, Happ Via Proxy, Karing/CF 204 и v2rayN Google 204) прогоняют реальный HTTP/HTTPS-запрос ВНУТРИ туннеля.\n' +
                          'Режим «Проверка доступности» делает 1 быстрый честный запрос (3.5с, до 4.5с при VPN) с резервом и не затирает рабочий пинг.\n' +
                          'Голый TCP Ping проверяет только открытый порт и может врать о работоспособности VPN.'
                        }
                        side="bottom"
                      />
                    </div>
                    <span className="text-[10px] font-mono text-[#64748B]">Нажмите (i) у любого режима для деталей</span>
                  </div>

                  <div className="grid grid-cols-1 md:grid-cols-2 gap-2">
                    {pingModes.map((m) => {
                      const active = probeCfg.quickPingMode === m.id
                      return (
                        <div
                          key={m.id}
                          onClick={() => setProbeCfg({ ...probeCfg, quickPingMode: m.id })}
                          role="button"
                          tabIndex={0}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter' || e.key === ' ') {
                              e.preventDefault()
                              setProbeCfg({ ...probeCfg, quickPingMode: m.id })
                            }
                          }}
                          className={`p-3 rounded-lg border text-left transition-colors cursor-pointer space-y-1 ${
                            active
                              ? 'bg-[#142024] border-[#00FFFF] text-[#F8FAFC]'
                              : 'bg-[#0A0A0A] border-[#262626] text-[#CBD5E1] hover:border-white/25'
                          }`}
                        >
                          <div className="flex items-start justify-between gap-2">
                            <div className="flex flex-wrap items-center gap-1.5 min-w-0">
                              <span className="font-semibold text-[11px] text-[#F8FAFC]">{m.name}</span>
                              {m.clientOrigin && (
                                <span className="px-1.5 py-0.5 rounded bg-white/[0.06] border border-white/10 text-[9px] font-mono text-[#94A3B8]">
                                  {m.clientOrigin}
                                </span>
                              )}
                              {m.topRank >= 1 && m.topRank <= 5 && (
                                <span className="px-1.5 py-0.5 rounded bg-[#00FFFF]/15 border border-[#00FFFF]/35 text-[9px] font-mono text-[#00FFFF]">
                                  Топ #{m.topRank}
                                </span>
                              )}
                              {m.isAvailabilityOnly && (
                                <span className="px-1.5 py-0.5 rounded bg-[#22C55E]/15 border border-[#22C55E]/35 text-[9px] font-mono text-[#34D399]">
                                  Жив / Мертв
                                </span>
                              )}
                              {!m.honest && (
                                <span className="px-1.5 py-0.5 rounded bg-[#F59E0B]/15 border border-[#F59E0B]/40 text-[9px] font-mono text-[#FBBF24]">
                                  Может врать
                                </span>
                              )}
                            </div>
                            <InfoButton
                              tone={m.honest ? 'accent' : 'warn'}
                              heading={m.name}
                              body={`Что проверяет:\n${m.whatItChecks}\n\nПлюсы:\n${m.pros}\n\nМинусы:\n${m.cons}\n\nEndpoint: ${m.endpoint}`}
                              side="bottom"
                            />
                          </div>
                          <div className="text-[10px] text-[#94A3B8] leading-snug line-clamp-2">{m.whatItChecks}</div>
                          <div className="text-[9px] font-mono text-[#64748B] truncate">{m.endpoint}</div>
                        </div>
                      )
                    })}
                  </div>
                </div>

                {/* Custom Cloudflare Worker URL + Batch Ping Order (default: Top-to-Bottom) */}
                <div className="px-4 py-3 grid grid-cols-1 sm:grid-cols-3 gap-3">
                  <label className="space-y-1">
                    <div className="flex items-center gap-1.5">
                      <span className="text-[11px] text-[#CBD5E1] font-medium">Порядок проверки локаций</span>
                      <InfoButton
                        heading="Порядок проверки списка локаций"
                        body="По умолчанию VALTIS сначала мгновенно проверяет быстрые одиночные локации (сразу появляются на экране без ожидания), а затем по приоритету до самого конца проверяет тяжелые авто-балансировщики и медленные узлы. В настройках можно переключить на строго сверху вниз, снизу вверх, сначала быстрые или чередование."
                        side="bottom"
                      />
                    </div>
                    <select
                      aria-label="Порядок проверки локаций"
                      value={probeCfg.pingOrder || 'fast_priority'}
                      onChange={(e) => setProbeCfg({ ...probeCfg, pingOrder: e.target.value as ProbeSettings['pingOrder'] })}
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] text-[#EDEDED] focus:outline-none focus:border-[#00FFFF]"
                    >
                      {(pingOrders.length > 0
                        ? pingOrders
                        : [
                            { id: 'fast_priority', name: 'Сначала быстрые, затем остальные (по умолчанию)', description: '' },
                            { id: 'top_down', name: 'Сверху вниз', description: '' },
                            { id: 'bottom_up', name: 'Снизу вверх', description: '' },
                            { id: 'fastest_first', name: 'Сначала быстрые', description: '' },
                            { id: 'interleaved', name: 'Чередование серверов', description: '' },
                          ]
                      ).map((ord) => (
                        <option key={ord.id} value={ord.id}>
                          {ord.name}
                        </option>
                      ))}
                    </select>
                  </label>

                  <label className="space-y-1">
                    <div className="flex items-center gap-1.5">
                      <span className="text-[11px] text-[#CBD5E1] font-medium">Режим нагрузки пинга</span>
                      <InfoButton
                        heading="Режим нагрузки (скорость и плавность теста)"
                        body={
                          '• По умолчанию: сбалансированная скорость и стабильность.\n' +
                          '• Поэтапно блоками: по 4-5 серверов пачкой с паузой между блоками (ноль лагов на слабом ПК, старом роутере или мобильном интернете).\n' +
                          '• Средний: ровный поток (до 6 потоков / 4 при VPN) для нестабильного Wi-Fi или LTE.\n' +
                          '• Все сразу: максимальный параллелизм (до 16 потоков) для быстрого интернета и мощных ПК.'
                        }
                        side="bottom"
                      />
                    </div>
                    <select
                      aria-label="Режим нагрузки теста пинга"
                      value={probeCfg.pingLoadMode || 'default'}
                      onChange={(e) => setProbeCfg({ ...probeCfg, pingLoadMode: e.target.value as ProbeSettings['pingLoadMode'] })}
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] text-[#EDEDED] focus:outline-none focus:border-[#00FFFF]"
                    >
                      {(pingLoads.length > 0
                        ? pingLoads
                        : [
                            { id: 'default', name: 'По умолчанию (Сбалансированный)', description: '' },
                            { id: 'blocks', name: 'Поэтапно блоками (Щадящий, без лагов)', description: '' },
                            { id: 'medium', name: 'Средний (Ровный и стабильный)', description: '' },
                            { id: 'all_at_once', name: 'Все сразу (Максимально быстро)', description: '' },
                          ]
                      ).map((lm) => (
                        <option key={lm.id} value={lm.id}>
                          {lm.name}
                        </option>
                      ))}
                    </select>
                  </label>

                  <div className="space-y-1.5">
                    <div className="flex items-center gap-1.5">
                      <span className="text-[11px] text-[#CBD5E1] font-medium">Свой Cloudflare Worker / HTTPS URL</span>
                      <InfoButton
                        heading="Своя реальная проверка через Cloudflare Worker (HTTPS)"
                        body="Задеплойте готовый скрипт server/cloudflare-worker-ping/worker.js в Cloudflare Workers и укажите публичный https:// адрес (например https://ping.example.workers.dev/204). Кнопка «Проверить URL» тестирует введенный адрес до сохранения, а при ошибке прежний рабочий URL не стирается."
                        side="bottom"
                      />
                    </div>
                    <div className="flex items-center gap-1.5">
                      <input
                        value={probeCfg.customPingUrl || ''}
                        onChange={(e) => {
                          customUrlTestSeqRef.current++
                          setCustomUrlTesting(false)
                          setProbeCfg({ ...probeCfg, customPingUrl: e.target.value })
                          setCustomUrlTestRes(null)
                        }}
                        placeholder="https://your-ping.workers.dev/204"
                        className="flex-1 min-w-0 px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED] placeholder-[#5A5A5A] focus:outline-none focus:border-[#00FFFF]"
                      />
                      <button
                        type="button"
                        disabled={customUrlTesting || !(probeCfg.customPingUrl || '').trim()}
                        onClick={() => void handleTestDraftCustomURL()}
                        className="shrink-0 px-2.5 py-1.5 rounded-md bg-[#142024] hover:bg-[#192A30] border border-[#00FFFF]/40 text-[10px] font-mono text-[#00FFFF] disabled:opacity-40 transition-colors"
                      >
                        {customUrlTesting ? 'Тест...' : 'Проверить URL'}
                      </button>
                    </div>
                    {customUrlTestRes && (
                      <div
                        className={`text-[10px] font-mono ${
                          customUrlTestRes.ok ? 'text-[#4ADE80]' : 'text-[#FCA5A5]'
                        }`}
                      >
                        {customUrlTestRes.ok
                          ? `OK · ${customUrlTestRes.latencyMs}ms${customUrlTestRes.connectMs ? ` (подкл. ${customUrlTestRes.connectMs}ms)` : ''}${customUrlTestRes.httpStatus ? ` · HTTP ${customUrlTestRes.httpStatus}` : ''}${customUrlTestRes.connectionReused ? ' · keep-alive' : ' · cold'}${customUrlTestRes.colo ? ` · ${customUrlTestRes.colo}` : ''}${customUrlTestRes.routeUsed ? ` · ${customUrlTestRes.routeUsed}` : ''}`
                          : customUrlTestRes.errorMessage || customUrlTestRes.errorCode}
                      </div>
                    )}
                  </div>
                </div>

                {/* Ping Response Display Styles ("Виды отображения отклика пинга") */}
                <div className="px-4 py-3 space-y-2.5">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-1.5">
                      <span className="text-[#EDEDED] font-medium">Вид отображения отклика пинга в списке</span>
                      <InfoButton
                        heading="Виды отображения отклика пинга"
                        body="Меняет только оформление колонки задержки в списке серверов (мгновенно и без сброса результатов пинга). Доступно 6 вариантов: точный пинг с источником, 4 полоски сигнала, бейдж качества, технический вид (HTTP 204 / warm / jitter / POP), минималистичный и только статус."
                        side="bottom"
                      />
                    </div>
                    <span className="text-[10px] font-mono text-[#64748B]">
                      {PING_DISPLAY_STYLE_OPTIONS.find((o) => o.id === (appearance.pingDisplayStyle || 'exact_source'))?.shortLabel || 'Пинг + источник'}
                    </span>
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 gap-2">
                    {PING_DISPLAY_STYLE_OPTIONS.map((opt) => {
                      const active = (appearance.pingDisplayStyle || 'exact_source') === opt.id
                      return (
                        <button
                          key={opt.id}
                          type="button"
                          onClick={() => void updateAppearance({ pingDisplayStyle: opt.id })}
                          className={`p-2.5 rounded-lg border text-left transition-colors space-y-1 ${
                            active
                              ? 'bg-[#142024] border-[#00FFFF] text-[#F8FAFC]'
                              : 'bg-[#0A0A0A] border-[#262626] text-[#CBD5E1] hover:border-white/25'
                          }`}
                        >
                          <div className="flex items-center justify-between gap-1.5">
                            <span className="font-semibold text-[11px]">{opt.shortLabel}</span>
                            <span className="text-[10px] font-mono text-[#00FFFF] shrink-0">{opt.preview}</span>
                          </div>
                          <div className="text-[10px] text-[#94A3B8] leading-snug">{opt.desc}</div>
                        </button>
                      )
                    })}
                  </div>
                </div>

                {/* Ping Spike Detection & Auto-Recheck Policy */}
                <div className="px-4 py-3 space-y-2.5">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-1.5">
                      <span className="text-[#EDEDED] font-medium">Скачки пинга и автоперепроверка</span>
                      <InfoButton
                        heading="Как работает детектор скачков пинга"
                        body="VALTIS сравнивает свежую задержку с прошлым базовым пингом этой же локации и с разбросом проб (jitter). Если задержка резко прыгнула выше порога (+мс или множитель), срабатывает выбранный вами режим: автоперепроверка (сглаживает разовые выбросы LTE/Wi-Fi), только пометка бейджем или полное отключение."
                        side="bottom"
                      />
                    </div>
                    <span className="text-[10px] font-mono text-[#64748B]">
                      Порог: +{probeCfg.spikeDeltaMs || 80}ms или x{(probeCfg.spikeRatio || 2).toFixed(1)}
                    </span>
                  </div>

                  <div className="grid grid-cols-1 md:grid-cols-3 gap-2">
                    {(spikeActions.length > 0
                      ? spikeActions
                      : [
                          {
                            id: 'recheck',
                            name: 'Перепроверять и помечать',
                            recommended: true,
                            summary: 'Делает 1 быструю перепроверку: сглаживает разовый выброс или подтверждает скачок.',
                            details: 'При резком скачке пинга делает 1 повторный замер по тому же туннелю.',
                          },
                          {
                            id: 'mark_only',
                            name: 'Только помечать',
                            recommended: false,
                            summary: 'Сразу ставит бейдж «Скачок» без дополнительных запросов.',
                            details: 'Не тратит доп. трафик, сразу выделяет нестабильную локацию.',
                          },
                          {
                            id: 'off',
                            name: 'Выключено',
                            recommended: false,
                            summary: 'Не отслеживать и не помечать скачки задержки.',
                            details: 'Показывает только итоговую задержку без меток скачков.',
                          },
                        ]
                    ).map((sa) => {
                      const active = (probeCfg.spikeAction || 'recheck') === sa.id
                      return (
                        <div
                          key={sa.id}
                          className={`p-2.5 rounded-lg border text-left transition-colors flex items-start justify-between gap-2 ${
                            active
                              ? 'bg-[#142024] border-[#00FFFF] text-[#F8FAFC]'
                              : 'bg-[#0A0A0A] border-[#262626] text-[#CBD5E1] hover:border-white/25'
                          }`}
                        >
                          <button
                            type="button"
                            aria-pressed={active}
                            onClick={() => setProbeCfg({ ...probeCfg, spikeAction: sa.id as ProbeSettings['spikeAction'] })}
                            className="flex-1 min-w-0 text-left space-y-1 cursor-pointer focus:outline-none"
                          >
                            <div className="flex flex-wrap items-center gap-1 min-w-0">
                              <span className="font-semibold text-[11px] text-[#F8FAFC]">{sa.name}</span>
                              {sa.recommended && (
                                <span className="px-1.5 py-0.5 rounded bg-[#00FFFF]/15 border border-[#00FFFF]/35 text-[9px] font-mono text-[#00FFFF]">
                                  Реком.
                                </span>
                              )}
                            </div>
                            <div className="text-[10px] text-[#94A3B8] leading-snug">{sa.summary}</div>
                          </button>
                          <InfoButton heading={sa.name} body={sa.details || sa.summary} side="bottom" />
                        </div>
                      )
                    })}
                  </div>

                  {(probeCfg.spikeAction || 'recheck') !== 'off' && (
                    <div className="pt-1 flex flex-wrap items-end justify-between gap-3">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="text-[10px] text-[#8A8A8A]">Пресеты порога:</span>
                        {[
                          { label: 'Чувствительный (+50ms / x1.6)', delta: 50, ratio: 1.6 },
                          { label: 'Обычный (+80ms / x2.0)', delta: 80, ratio: 2.0 },
                          { label: 'Только сильные (+150ms / x3.0)', delta: 150, ratio: 3.0 },
                        ].map((preset) => {
                          const isPresetActive =
                            (probeCfg.spikeDeltaMs || 80) === preset.delta &&
                            Math.abs((probeCfg.spikeRatio || 2.0) - preset.ratio) < 0.05
                          return (
                            <button
                              key={preset.label}
                              type="button"
                              onClick={() =>
                                setProbeCfg({
                                  ...probeCfg,
                                  spikeDeltaMs: preset.delta,
                                  spikeRatio: preset.ratio,
                                })
                              }
                              className={`px-2 py-1 rounded text-[10px] font-mono border transition-colors ${
                                isPresetActive
                                  ? 'bg-[#00FFFF]/15 border-[#00FFFF]/45 text-[#00FFFF]'
                                  : 'bg-[#0A0A0A] border-[#262626] text-[#94A3B8] hover:text-[#EDEDED]'
                              }`}
                            >
                              {preset.label}
                            </button>
                          )
                        })}
                      </div>

                      <div className="flex items-center gap-2">
                        <label className="flex items-center gap-1.5 text-[10px] text-[#94A3B8]">
                          <span>+мс:</span>
                          <input
                            type="number"
                            min={20}
                            max={2000}
                            step={10}
                            aria-label="Порог скачка в миллисекундах"
                            value={probeCfg.spikeDeltaMs || 80}
                            onChange={(e) =>
                              setProbeCfg({
                                ...probeCfg,
                                spikeDeltaMs: Math.max(20, Math.min(2000, Number(e.target.value) || 80)),
                              })
                            }
                            className="w-16 px-2 py-1 rounded bg-[#0A0A0A] border border-[#262626] font-mono text-[11px] text-[#EDEDED] focus:outline-none focus:border-[#00FFFF]"
                          />
                        </label>
                        <label className="flex items-center gap-1.5 text-[10px] text-[#94A3B8]">
                          <span>Множитель x:</span>
                          <input
                            type="number"
                            min={1.2}
                            max={10}
                            step={0.1}
                            aria-label="Множитель скачка относительно базового пинга"
                            value={probeCfg.spikeRatio || 2.0}
                            onChange={(e) =>
                              setProbeCfg({
                                ...probeCfg,
                                spikeRatio: Math.max(1.2, Math.min(10, Number(e.target.value) || 2.0)),
                              })
                            }
                            className="w-16 px-2 py-1 rounded bg-[#0A0A0A] border border-[#262626] font-mono text-[11px] text-[#EDEDED] focus:outline-none focus:border-[#00FFFF]"
                          />
                        </label>
                      </div>
                    </div>
                  )}
                </div>

                {/* Problem / Slow Location Visibility Policy (Default: OFF, never auto-demotes working nodes!) */}
                <div className="px-4 py-3 space-y-2.5">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-1.5">
                      <span className="text-[#EDEDED] font-medium">Медленные и недоступные локации в списке</span>
                      <InfoButton
                        heading="Скрытие или перенос проблемных локаций"
                        body="По умолчанию выключено: все локации (включая рабочие с 500+ мс) остаются строго на своих местах. При желании вы можете включить перенос в самый низ списка или скрытие для выбранных категорий (высокий пинг выше заданного порога, недоступные Н/Д, или не получившие пинг)."
                        side="bottom"
                      />
                    </div>
                    <span className="text-[10px] font-mono text-[#64748B]">
                      {(probeCfg.problemLocationAction || 'off') === 'off'
                        ? 'Выкл (по умолчанию)'
                        : probeCfg.problemLocationAction === 'hide'
                          ? 'Скрывать'
                          : 'В самый низ'}
                    </span>
                  </div>

                  <div className="grid grid-cols-1 md:grid-cols-3 gap-2">
                    {[
                      { id: 'off', title: 'Выключено (по умолчанию)', desc: 'Все локации остаются на своих местах (даже 500+ мс).' },
                      { id: 'move_bottom', title: 'В самый низ списка', desc: 'Переносит отмеченные ниже проблемные узлы в конец.' },
                      { id: 'hide', title: 'Скрывать из списка', desc: 'Прячет отмеченные узлы (можно вернуть кнопкой сверху).' },
                    ].map((opt) => {
                      const active = (probeCfg.problemLocationAction || 'off') === opt.id
                      return (
                        <button
                          key={opt.id}
                          type="button"
                          onClick={() =>
                            setProbeCfg({
                              ...probeCfg,
                              problemLocationAction: opt.id,
                              filterHighPing:
                                opt.id !== 'off' && !probeCfg.filterHighPing && !probeCfg.filterUnavailable && !probeCfg.filterNoPing
                                  ? true
                                  : probeCfg.filterHighPing,
                              filterUnavailable:
                                opt.id !== 'off' && !probeCfg.filterHighPing && !probeCfg.filterUnavailable && !probeCfg.filterNoPing
                                  ? true
                                  : probeCfg.filterUnavailable,
                            })
                          }
                          className={`p-2.5 rounded-lg border text-left transition-colors space-y-0.5 ${
                            active
                              ? 'bg-[#142024] border-[#00FFFF] text-[#F8FAFC]'
                              : 'bg-[#0A0A0A] border-[#262626] text-[#CBD5E1] hover:border-white/25'
                          }`}
                        >
                          <div className="font-semibold text-[11px]">{opt.title}</div>
                          <div className="text-[10px] text-[#94A3B8] leading-snug">{opt.desc}</div>
                        </button>
                      )
                    })}
                  </div>

                  {(probeCfg.problemLocationAction || 'off') !== 'off' && (
                    <div className="pt-1 flex flex-wrap items-center gap-3 text-[11px] text-[#CBD5E1]">
                      <label className="inline-flex items-center gap-1.5 cursor-pointer">
                        <input
                          type="checkbox"
                          checked={Boolean(probeCfg.filterHighPing)}
                          onChange={(e) => setProbeCfg({ ...probeCfg, filterHighPing: e.target.checked })}
                          className="accent-[#00FFFF]"
                        />
                        <span>Пинг выше</span>
                        <input
                          type="number"
                          min={100}
                          max={10000}
                          step={50}
                          aria-label="Порог высокого пинга в мс"
                          value={probeCfg.maxVisibleLatencyMs || 1000}
                          onChange={(e) =>
                            setProbeCfg({
                              ...probeCfg,
                              maxVisibleLatencyMs: Math.max(100, Math.min(10000, Number(e.target.value) || 1000)),
                            })
                          }
                          className="w-20 px-2 py-0.5 rounded bg-[#0A0A0A] border border-[#262626] font-mono text-[11px] text-[#EDEDED] focus:outline-none focus:border-[#00FFFF]"
                        />
                        <span className="text-[#8A8A8A]">мс</span>
                      </label>

                      <label className="inline-flex items-center gap-1.5 cursor-pointer">
                        <input
                          type="checkbox"
                          checked={Boolean(probeCfg.filterUnavailable)}
                          onChange={(e) => setProbeCfg({ ...probeCfg, filterUnavailable: e.target.checked })}
                          className="accent-[#00FFFF]"
                        />
                        <span>Недоступные (Н/Д)</span>
                      </label>

                      <label className="inline-flex items-center gap-1.5 cursor-pointer">
                        <input
                          type="checkbox"
                          checked={Boolean(probeCfg.filterNoPing)}
                          onChange={(e) => setProbeCfg({ ...probeCfg, filterNoPing: e.target.checked })}
                          className="accent-[#00FFFF]"
                        />
                        <span>Не получили пинг (таймаут)</span>
                      </label>
                    </div>
                  )}
                </div>

                <div className="px-4 py-3 space-y-2">
                  <div className="flex justify-between">
                    <span className="text-[#EDEDED] font-medium">Интервал HealthMonitor (джиттер +/-30%)</span>
                    <span className="font-mono text-[#00FFFF]">{probeCfg.intervalSec}s</span>
                  </div>
                  <input
                    type="range"
                    min={5}
                    max={300}
                    value={probeCfg.intervalSec}
                    onChange={(e) => setProbeCfg({ ...probeCfg, intervalSec: Number(e.target.value) })}
                    className="w-full accent-[#00FFFF]"
                  />
                </div>

                <div className="px-4 py-3 space-y-2">
                  <div className="text-[#EDEDED] font-medium">Активные слои Full Probe</div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                    {PROBE_LAYERS.map((layer) => {
                      const checked = (probeCfg.layersMask & layer.bit) !== 0
                      return (
                        <label
                          key={layer.bit}
                          className="flex items-center justify-between gap-2 px-3 py-2 rounded-md bg-[#0A0A0A] border border-[#262626] cursor-pointer hover:bg-[#1E1E1E]"
                        >
                          <span className="flex items-center gap-2 min-w-0">
                            <input
                              type="checkbox"
                              checked={checked}
                              onChange={() => handleToggleProbeLayer(layer.bit)}
                              className="accent-[#00FFFF]"
                            />
                            <span className="font-mono font-medium text-[#EDEDED]">{layer.name}</span>
                            <span className="text-[10px] text-[#8A8A8A] truncate">{layer.desc}</span>
                          </span>
                          {layer.adminWarn && (
                            <Tooltip content="ICMP на Windows требует прав администратора">
                              <span className="shrink-0 text-[10px] font-mono text-[#F59E0B]">admin</span>
                            </Tooltip>
                          )}
                        </label>
                      )
                    })}
                  </div>
                </div>

                <div className="px-4 py-3 grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <label className="space-y-1">
                    <Tooltip content="Объем тестового скачивания при ручном запуске Speed test (не расходует трафик в фоне)">
                      <span className="text-[11px] text-[#8A8A8A] inline-block">Размер Data-пробы (100..1024 KB)</span>
                    </Tooltip>
                    <input
                      type="number"
                      min={100}
                      max={1024}
                      value={probeCfg.dataProbeKb}
                      onChange={(e) => setProbeCfg({ ...probeCfg, dataProbeKb: Number(e.target.value) })}
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED] focus:outline-none focus:border-[#00FFFF]"
                    />
                  </label>
                  <label className="space-y-1">
                    <Tooltip content="Приоритетный HTTP-endpoint для end-to-end URLTest пинга (fallback: Cloudflare -> gstatic -> trace)">
                      <span className="text-[11px] text-[#8A8A8A] inline-block">Provider ping_endpoint / Data URL</span>
                    </Tooltip>
                    <input
                      value={probeCfg.providerEndpoint}
                      onChange={(e) => setProbeCfg({ ...probeCfg, providerEndpoint: e.target.value })}
                      placeholder="http://cp.cloudflare.com/generate_204"
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED] placeholder-[#5A5A5A] focus:outline-none focus:border-[#00FFFF]"
                    />
                  </label>
                </div>

                <div className="px-4 py-3 flex items-center justify-between gap-4">
                  <div>
                    <div className="text-[#F8FAFC] font-medium">Auto-disable мертвых локаций</div>
                    <div className="text-[11px] text-[#94A3B8]">Приглушать и опускать вниз списка после 3 подряд RED</div>
                  </div>
                  <ToggleSwitch
                    checked={probeCfg.autoDisableDead}
                    ariaLabel="Auto-disable мертвых локаций"
                    onChange={(v) => setProbeCfg({ ...probeCfg, autoDisableDead: v })}
                  />
                </div>

                <div className="px-4 py-3 flex flex-wrap items-center gap-2">
                  {busyPing ? (
                    <TactileButton
                      variant="danger"
                      size="sm"
                      onClick={() => void cancelQuickPing()}
                      icon={<Square className="w-3 h-3 fill-current" strokeWidth={1.6} />}
                    >
                      <span>Отменить</span>
                    </TactileButton>
                  ) : (
                    <>
                      <TactileButton
                        variant="accent"
                        size="sm"
                        disabled={profiles.length === 0}
                        onClick={() => void handleTestAllLocations()}
                        icon={<Play className="w-3.5 h-3.5" strokeWidth={1.6} />}
                      >
                        <span>Проверить все локации</span>
                      </TactileButton>
                      <TactileButton
                        variant="secondary"
                        size="sm"
                        disabled={profiles.length === 0}
                        onClick={() => void forceRefreshAll()}
                      >
                        Force refresh
                      </TactileButton>
                    </>
                  )}
                  {pingCfg && (
                    <>
                      <select
                        value={pingCfg.type}
                        onChange={(e) => setPingCfg({ ...pingCfg, type: e.target.value })}
                        className="px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] text-[11px] text-[#EDEDED]"
                      >
                        {PING_TYPES.map((pt) => {
                          const allowed = !pingCfg.allowedTypes?.length || pingCfg.allowedTypes.includes(pt.id)
                          return (
                            <option key={pt.id} value={pt.id} disabled={!allowed}>
                              {pt.label}
                              {!allowed ? ' (запрещено провайдером)' : ''}
                            </option>
                          )
                        })}
                      </select>
                      <button
                        type="button"
                        disabled={pingBusy}
                        onClick={() => void handleRunProbe()}
                        className="px-3 py-1.5 rounded-md bg-[#0A0A0A] hover:bg-[#1E1E1E] border border-[#262626] text-[#EDEDED] disabled:opacity-40"
                      >
                        {pingBusy ? 'Замер...' : 'Замер активного'}
                      </button>
                    </>
                  )}
                </div>
              </div>

              {probeProgress && probeProgress.total > 0 && (busyPing || probeProgress.done > 0) && (
                <div className="rounded-lg border border-[#262626] bg-[#141414] px-4 py-2.5 space-y-1.5">
                  <div className="flex items-center justify-between font-mono text-[11px]">
                    <span className="text-[#EDEDED] truncate">
                      {busyPing
                        ? `Прогресс: ${probeProgress.done}/${probeProgress.total} · ${stripFlagEmojis(probeProgress.currentName || '...')}`
                        : `Готово: ${probeProgress.done}/${probeProgress.total}${lastQuickElapsedMs > 0 ? ` за ${lastQuickElapsedMs} ms` : ''}`}
                    </span>
                    <span className="text-[#00FFFF] shrink-0">
                      {Math.round((probeProgress.done / Math.max(1, probeProgress.total)) * 100)}%
                    </span>
                  </div>
                  <div className="w-full h-1 bg-[#262626] overflow-hidden">
                    <div
                      className="h-full bg-[#00FFFF] transition-all duration-150"
                      style={{
                        width: `${Math.min(100, Math.round((probeProgress.done / Math.max(1, probeProgress.total)) * 100))}%`,
                      }}
                    />
                  </div>
                </div>
              )}

              {pingMsg && (
                <div className="px-3 py-2 rounded-md bg-[#141414] border border-[#262626] font-mono text-[11px] text-[#EDEDED]">
                  {pingMsg}
                </div>
              )}

              {/* Chart & Degradation Events */}
              <div className="rounded-lg border border-[#262626] bg-[#141414] p-4 space-y-3">
                <div className="font-medium text-[#EDEDED]">История задержек</div>
                <PingChart stats={pingStats} />
                {probeEvents.length > 0 && (
                  <div className="pt-2 border-t border-[#262626] space-y-1 font-mono text-[10px]">
                    {probeEvents.slice(-6).reverse().map((ev, idx) => (
                      <div key={idx} className="flex justify-between text-[#F59E0B]">
                        <span className="truncate">
                          {ev.locationId}: {ev.fromHealth} -&gt; {ev.toHealth} ({ev.reason})
                        </span>
                        <span className="text-[#5A5A5A] shrink-0">{ev.timestamp.slice(11, 19)}</span>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              {/* Per-Location Table */}
              {profiles.length > 0 && (
                <div className="rounded-lg border border-[#262626] bg-[#141414] overflow-hidden">
                  <div className="px-4 py-2.5 border-b border-[#262626] flex items-center justify-between">
                    <span className="font-medium text-[#EDEDED]">Статус локаций</span>
                    <span className="text-[10px] font-mono text-[#94A3B8]">Quick кэш 15с · Full кэш 60с</span>
                  </div>
                  <div className="max-h-60 overflow-y-auto divide-y divide-[#262626]">
                    {profiles.map((p) => {
                      const res = probeResults[p.id]
                      const isRed = Boolean(res?.protocolTested && res.health === 'RED')
                      const ownerHidden = Boolean(p.subId && subscriptions.find((s) => s.id === p.subId)?.hideServerIp)
                      const maskedAddr =
                        ownerHidden || hideServerIPs || !p.address || p.address.includes('скрыт')
                          ? ownerHidden
                            ? 'IP скрыт владельцем'
                            : 'IP скрыт'
                          : p.address
                      const safeProfile = ownerHidden || hideServerIPs ? { ...p, address: '' } : p
                      return (
                        <div key={p.id} className={`px-4 py-2 flex items-center justify-between gap-3 ${isRed ? 'opacity-70' : ''}`}>
                          <div className="min-w-0">
                            <div className="text-[#EDEDED] truncate">{stripFlagEmojis(p.name)}</div>
                            <div className="text-[10px] font-mono text-[#94A3B8]">{maskedAddr}</div>
                          </div>
                          <PingTest
                            result={res}
                            protocol={p.protocol}
                            displayStyle={appearance.pingDisplayStyle || 'exact_source'}
                            errorStyle={(appearance.pingErrorStyle as 'question' | 'na') || 'question'}
                            hideIp={ownerHidden || hideServerIPs}
                            disableRefresh={busyPing}
                            quickRunning={Boolean(busyPing && runningProfileIds[p.id])}
                            refreshing={Boolean(refreshingIds[p.id])}
                            nowMs={nowMs}
                            fullProgress={fullProbeState[p.id]}
                            onClick={() => {
                              setProbeModalProfile(safeProfile)
                              void startFullProbe(p.id, false)
                            }}
                            onRefresh={() => void useServersStore.getState().startQuickPingForProfile(p.id, true)}
                          />
                        </div>
                      )
                    })}
                  </div>
                </div>
              )}

              {/* Probe Debug Log */}
              <div className="rounded-lg border border-[#262626] bg-[#141414] p-4 space-y-2">
                <div className="flex items-center justify-between">
                  <span className="font-medium text-[#EDEDED]">Лог проб (%TEMP%/valtis-probe.log)</span>
                  <button
                    type="button"
                    onClick={async () => {
                      try {
                        setProbeDebugLogs((await GetProbeDebugLogs()) || [])
                      } catch {}
                    }}
                    className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-[#1E1E1E] border border-[#262626] text-[#8A8A8A] hover:text-[#EDEDED]"
                  >
                    <RefreshCw className="w-3 h-3" strokeWidth={1.5} />
                    <span>Обновить</span>
                  </button>
                </div>
                <pre className="p-2.5 rounded bg-[#0A0A0A] border border-[#262626] font-mono text-[10px] leading-relaxed text-[#8A8A8A] max-h-36 overflow-y-auto whitespace-pre-wrap">
                  {probeDebugLogs.length > 0 ? probeDebugLogs.slice(-30).join('\n') : 'Лог появится после запуска проверки.'}
                </pre>
              </div>

              <ProbeDetailsModal
                open={Boolean(probeModalProfile)}
                profile={probeModalProfile}
                result={probeModalProfile ? probeResults[probeModalProfile.id] : undefined}
                streamedLayers={probeModalProfile ? streamingLayers[probeModalProfile.id] : undefined}
                fullProgress={probeModalProfile ? fullProbeState[probeModalProfile.id] : undefined}
                speedTesting={Boolean(probeModalProfile && speedTestingIds[probeModalProfile.id])}
                onReprobe={async (id) => {
                  await startFullProbe(id, true)
                }}
                onCancel={async (id) => {
                  await cancelFullProbe(id)
                }}
                onSpeedTest={async (id) => {
                  await runSpeedTest(id)
                }}
                onClose={() => setProbeModalProfile(null)}
              />
            </div>
          )}

          {/* PACKETS TAB */}
          {tab === 'packets' && pktSnap && (
            <div className="space-y-6 text-xs">
              <div className="flex items-center justify-between gap-3 pb-3 border-b border-[#262626]">
                <div>
                  <h2 className="text-sm font-semibold text-[#EDEDED]">Пакетный тюнинг</h2>
                  <p className="text-[#8A8A8A] mt-0.5">{pktSnap.sniSummary}</p>
                </div>
                <TactileButton
                  variant="primary"
                  size="sm"
                  loading={pktSaving}
                  onClick={() => void handleSavePackets()}
                  icon={<Save className="w-3.5 h-3.5" strokeWidth={1.7} />}
                >
                  <span>{pktSaving ? 'Применение...' : 'Применить'}</span>
                </TactileButton>
              </div>

              {(pktSnap.warnings.length > 0 || pktSnap.tuning.mtu < 1000 || pktSnap.tuning.paddingBudget > 0.2) && (
                <div className="px-3.5 py-2.5 rounded-md bg-[#141414] border border-[#F59E0B]/40 text-[#F59E0B] space-y-1">
                  <div className="flex items-center gap-1.5 font-medium">
                    <AlertTriangle className="w-4 h-4" strokeWidth={1.5} />
                    <span>Предупреждение: агрессивные пакетные параметры</span>
                  </div>
                  {pktSnap.tuning.mtu < 1000 && <div className="text-[11px]">MTU ниже 1000 может снизить скорость.</div>}
                  {pktSnap.tuning.paddingBudget > 0.2 && <div className="text-[11px]">Padding выше 20% повышает оверхед.</div>}
                </div>
              )}

              <div className="rounded-lg border border-[#262626] bg-[#141414] divide-y divide-[#262626]">
                <div className="px-4 py-3 grid grid-cols-1 sm:grid-cols-3 gap-3">
                  <label className="space-y-1">
                    <span className="flex items-center justify-between text-[11px] text-[#8A8A8A]">
                      <span>MTU (576..1500)</span>
                      {isLocked('mtu') && (
                        <Tooltip content={lockReasons.mtu || 'Заблокировано политикой провайдера'}>
                          <span>
                            <Lock className="w-3 h-3 text-[#F59E0B]" strokeWidth={1.5} />
                          </span>
                        </Tooltip>
                      )}
                    </span>
                    <input
                      type="number"
                      min={576}
                      max={1500}
                      disabled={isLocked('mtu')}
                      value={pktSnap.tuning.mtu}
                      onChange={(e) => setPktSnap({ ...pktSnap, tuning: { ...pktSnap.tuning, mtu: Number(e.target.value) } })}
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED] disabled:opacity-50 focus:outline-none focus:border-[#00FFFF]"
                    />
                  </label>
                  <label className="space-y-1">
                    <span className="flex items-center justify-between text-[11px] text-[#8A8A8A]">
                      <span>TCP MSS Clamping</span>
                      {isLocked('tcp_mss_clamping') && <Lock className="w-3 h-3 text-[#F59E0B]" strokeWidth={1.5} />}
                    </span>
                    <select
                      disabled={isLocked('tcp_mss_clamping')}
                      value={pktSnap.tuning.tcpMssClamping}
                      onChange={(e) => setPktSnap({ ...pktSnap, tuning: { ...pktSnap.tuning, tcpMssClamping: e.target.value } })}
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] text-[#EDEDED] disabled:opacity-50"
                    >
                      <option value="auto">Auto (MTU - 40)</option>
                      <option value="fixed">Fixed</option>
                      <option value="off">Off</option>
                    </select>
                  </label>
                  <label className="space-y-1">
                    <span className="flex items-center justify-between text-[11px] text-[#8A8A8A]">
                      <span>TLS ClientHello Fragmentation</span>
                      {isLocked('fragmentation') && <Lock className="w-3 h-3 text-[#F59E0B]" strokeWidth={1.5} />}
                    </span>
                    <select
                      disabled={isLocked('fragmentation')}
                      value={pktSnap.tuning.fragmentation}
                      onChange={(e) => setPktSnap({ ...pktSnap, tuning: { ...pktSnap.tuning, fragmentation: e.target.value } })}
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] text-[#EDEDED] disabled:opacity-50"
                    >
                      <option value="off">Off</option>
                      <option value="stealth">Stealth</option>
                      <option value="aggressive">Aggressive</option>
                    </select>
                  </label>
                </div>

                <div className="px-4 py-3 grid grid-cols-1 sm:grid-cols-2 gap-4">
                  <label className="space-y-1">
                    <span className="flex items-center justify-between text-[11px] text-[#8A8A8A]">
                      <span>Padding Budget</span>
                      <span className="font-mono text-[#EDEDED]">{Math.round(pktSnap.tuning.paddingBudget * 100)}%</span>
                    </span>
                    <input
                      type="range"
                      min={0}
                      max={30}
                      disabled={isLocked('padding_budget')}
                      value={Math.round(pktSnap.tuning.paddingBudget * 100)}
                      onChange={(e) => setPktSnap({ ...pktSnap, tuning: { ...pktSnap.tuning, paddingBudget: Number(e.target.value) / 100 } })}
                      className="w-full accent-[#00FFFF] disabled:opacity-50"
                    />
                  </label>
                  <label className="space-y-1">
                    <span className="flex items-center justify-between text-[11px] text-[#8A8A8A]">
                      <span>Jitter Budget</span>
                      <span className="font-mono text-[#EDEDED]">{pktSnap.tuning.jitterBudgetMs} ms</span>
                    </span>
                    <input
                      type="range"
                      min={0}
                      max={100}
                      disabled={isLocked('jitter_budget_ms')}
                      value={pktSnap.tuning.jitterBudgetMs}
                      onChange={(e) => setPktSnap({ ...pktSnap, tuning: { ...pktSnap.tuning, jitterBudgetMs: Number(e.target.value) } })}
                      className="w-full accent-[#00FFFF] disabled:opacity-50"
                    />
                  </label>
                </div>

                <div className="px-4 py-3 grid grid-cols-1 sm:grid-cols-3 gap-3">
                  <label className="space-y-1">
                    <span className="text-[11px] text-[#8A8A8A]">uTLS Fingerprint</span>
                    <select
                      disabled={isLocked('utls_fingerprint')}
                      value={pktSnap.tuning.utlsFingerprint}
                      onChange={(e) => setPktSnap({ ...pktSnap, tuning: { ...pktSnap.tuning, utlsFingerprint: e.target.value } })}
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] text-[#EDEDED] disabled:opacity-50"
                    >
                      <option value="chrome">Chrome</option>
                      <option value="firefox">Firefox</option>
                      <option value="safari">Safari</option>
                      <option value="randomized">Randomized</option>
                    </select>
                  </label>
                  <label className="space-y-1">
                    <span className="text-[11px] text-[#8A8A8A]">Keep-Alive Min (s)</span>
                    <input
                      type="number"
                      min={10}
                      max={90}
                      disabled={isLocked('keep_alive')}
                      value={pktSnap.tuning.keepAliveMinSec}
                      onChange={(e) => setPktSnap({ ...pktSnap, tuning: { ...pktSnap.tuning, keepAliveMinSec: Number(e.target.value) } })}
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED] disabled:opacity-50"
                    />
                  </label>
                  <label className="space-y-1">
                    <span className="text-[11px] text-[#8A8A8A]">Keep-Alive Max (s)</span>
                    <input
                      type="number"
                      min={20}
                      max={180}
                      disabled={isLocked('keep_alive')}
                      value={pktSnap.tuning.keepAliveMaxSec}
                      onChange={(e) => setPktSnap({ ...pktSnap, tuning: { ...pktSnap.tuning, keepAliveMaxSec: Number(e.target.value) } })}
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED] disabled:opacity-50"
                    />
                  </label>
                </div>

                <div className="px-4 py-3 grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <label className="space-y-1">
                    <span className="text-[11px] text-[#8A8A8A]">ALPN (через запятую)</span>
                    <input
                      value={alpnDraft}
                      disabled={isLocked('alpn')}
                      onChange={(e) => setAlpnDraft(e.target.value)}
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED] disabled:opacity-50"
                    />
                  </label>
                  <label className="space-y-1">
                    <span className="text-[11px] text-[#8A8A8A]">SNI Pool (доноры)</span>
                    <input
                      value={sniDraft}
                      disabled={isLocked('sni_pool') || !pktSnap.constraints.allowUserSniExtend}
                      onChange={(e) => setSniDraft(e.target.value)}
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED] disabled:opacity-50"
                    />
                  </label>
                </div>
              </div>

              {pktMsg && (
                <div className="px-3 py-2 rounded-md bg-[#141414] border border-[#22C55E]/40 text-[#22C55E] font-mono text-[11px]">
                  {pktMsg}
                </div>
              )}
            </div>
          )}

          {/* PROVIDER TAB */}
          {tab === 'provider' && (
            <div className="space-y-6 text-xs">
              <div className="flex items-center justify-between gap-3 pb-3 border-b border-[#262626]">
                <div>
                  <h2 className="text-sm font-semibold text-[#EDEDED]">Provider Mode (Whitelabel)</h2>
                  <p className="text-[#8A8A8A] mt-0.5">Подписанная Ed25519 удаленная конфигурация и реестр кастомных протоколов.</p>
                </div>
                <span className="px-2 py-0.5 rounded bg-[#141414] border border-[#262626] font-mono text-[10px] text-[#8A8A8A]">
                  {providerState?.enabled ? `${providerState.source} · Ed25519 OK` : 'vanilla VALTIS'}
                </span>
              </div>

              <div className="rounded-lg border border-[#262626] bg-[#141414] divide-y divide-[#262626]">
                <div className="px-4 py-3 space-y-2.5">
                  <label className="block space-y-1">
                    <span className="text-[11px] text-[#8A8A8A]">Remote Config URL</span>
                    <input
                      value={provURL}
                      onChange={(e) => setProvURL(e.target.value)}
                      placeholder="https://provider.example.com/valtis-config.json"
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED] placeholder-[#5A5A5A] focus:outline-none focus:border-[#00FFFF]"
                    />
                  </label>
                  <label className="block space-y-1">
                    <span className="text-[11px] text-[#8A8A8A]">Pinned Ed25519 Public Key (опционально)</span>
                    <input
                      value={provPubKey}
                      onChange={(e) => setProvPubKey(e.target.value)}
                      placeholder="Base64 публичный ключ"
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED] placeholder-[#5A5A5A] focus:outline-none focus:border-[#00FFFF]"
                    />
                  </label>
                  <div className="flex flex-wrap gap-2 pt-1">
                    <TactileButton
                      variant="primary"
                      size="sm"
                      loading={providerBusy}
                      disabled={!provURL.trim()}
                      onClick={() => void handleLoadProvider()}
                    >
                      Загрузить конфиг
                    </TactileButton>
                    <TactileButton
                      variant="danger"
                      size="sm"
                      disabled={providerBusy || !providerState?.enabled}
                      onClick={() => void resetToVanilla().then(() => loadAdvancedData())}
                    >
                      Сбросить на VALTIS
                    </TactileButton>
                  </div>
                </div>

                {providerState?.subscriptionUrl && (
                  <div className="px-4 py-3 space-y-2">
                    <div className="text-[11px] text-[#8A8A8A]">Подписка провайдера ({providerState.subscriptionUrl})</div>
                    <div className="flex gap-2">
                      <input
                        value={provUUID}
                        onChange={(e) => setProvUUID(e.target.value)}
                        placeholder="Введите UUID"
                        className="flex-1 px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED]"
                      />
                      <button
                        type="button"
                        onClick={() => void handleImportProviderSub()}
                        className="px-3 py-1.5 rounded-md bg-[#1E1E1E] border border-[#262626] text-[#00FFFF]"
                      >
                        Импорт
                      </button>
                    </div>
                  </div>
                )}

                <div className="px-4 py-3 space-y-1.5">
                  <div className="text-[11px] font-medium text-[#8A8A8A]">Заблокированные настройки (locked_settings)</div>
                  {providerState?.locks && providerState.locks.length > 0 ? (
                    <div className="space-y-1 font-mono text-[11px]">
                      {providerState.locks.map((lk) => (
                        <div key={lk.key} className="flex items-center justify-between text-[#F59E0B]">
                          <span>
                            {lk.key} = {String(lk.value)}
                          </span>
                          <span className="text-[10px] text-[#5A5A5A]">{lk.reason}</span>
                        </div>
                      ))}
                    </div>
                  ) : (
                    <div className="text-[#5A5A5A]">Нет ограничений (ванильный VALTIS).</div>
                  )}
                </div>

                <div className="px-4 py-3 space-y-1.5">
                  <div className="text-[11px] font-medium text-[#8A8A8A]">Плагинные протоколы ({customProtos.length})</div>
                  {customProtos.length > 0 ? (
                    <div className="space-y-1.5">
                      {customProtos.map((cp) => (
                        <div key={cp.name} className="p-2.5 rounded bg-[#0A0A0A] border border-[#262626] font-mono">
                          <div className="flex items-center justify-between">
                            <span className="text-[#00FFFF]">{cp.name}</span>
                            <span className="text-[10px] text-[#8A8A8A]">
                              {cp.uri_prefix} · base: {cp.base}
                            </span>
                          </div>
                          {cp.notes && <div className="text-[11px] text-[#5A5A5A] mt-0.5">{cp.notes}</div>}
                        </div>
                      ))}
                    </div>
                  ) : (
                    <div className="text-[#5A5A5A]">Встроенные протоколы: VALTIS-Aegis, AnyTLS, VLESS, VMess, Trojan, SS, HY2, WireGuard.</div>
                  )}
                </div>
              </div>

              {(providerErr || provMsg) && (
                <div className="px-3 py-2 rounded-md bg-[#141414] border border-[#262626] font-mono text-[11px] text-[#EDEDED]">
                  {providerErr || provMsg}
                </div>
              )}
            </div>
          )}

          {/* SYSTEM TAB */}
          {tab === 'system' && (
            <div className="space-y-6 text-xs">
              <div className="flex items-center justify-between gap-3 pb-3 border-b border-[#262626]">
                <div>
                  <h2 className="text-sm font-semibold text-[#EDEDED]">Система и обновления</h2>
                  <p className="text-[#8A8A8A] mt-0.5">Протокол по умолчанию, язык, пул серверов, обновления и отчеты об ошибках.</p>
                </div>
                <TactileButton
                  variant="primary"
                  size="sm"
                  loading={saving}
                  onClick={() => void saveGeneralPatch({})}
                  icon={<Save className="w-3.5 h-3.5" strokeWidth={1.7} />}
                >
                  <span>{saving ? 'Сохранение...' : 'Сохранить'}</span>
                </TactileButton>
              </div>

              {/* Core Engine & Language Rows */}
              <div className="rounded-lg border border-[#262626] bg-[#141414] divide-y divide-[#262626]">
                <div className="px-4 py-3 grid grid-cols-1 sm:grid-cols-3 gap-3">
                  <label className="space-y-1">
                    <span className="text-[11px] text-[#8A8A8A]">Режим протоколов</span>
                    <select
                      value={protocolMode}
                      onChange={(e) => setProtocolMode(e.target.value)}
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] text-[#EDEDED]"
                    >
                      <option value="native">Native (VALTIS-Aegis)</option>
                      <option value="compat">Compat (VLESS / AnyTLS / SS / HY2)</option>
                    </select>
                  </label>
                  <label className="space-y-1">
                    <span className="text-[11px] text-[#8A8A8A]">Предпочтительный протокол</span>
                    <select
                      value={preferredProto}
                      onChange={(e) => setPreferredProto(e.target.value)}
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] text-[#EDEDED]"
                    >
                      <option value="valtis-aegis">VALTIS-Aegis (5 передач)</option>
                      <option value="vless">VLESS + Reality / XHTTP</option>
                      <option value="anytls">AnyTLS</option>
                      <option value="shadowsocks">Shadowsocks</option>
                      <option value="hysteria2">Hysteria2</option>
                    </select>
                  </label>
                  <label className="space-y-1">
                    <span className="text-[11px] text-[#8A8A8A]">Deterministic Seed</span>
                    <input
                      type="number"
                      value={seed}
                      onChange={(e) => setSeed(e.target.value)}
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED]"
                    />
                  </label>
                </div>

                <div className="px-4 py-3 flex items-center justify-between gap-4">
                  <div>
                    <div className="text-[#F8FAFC] font-medium">Сворачивать в трей при закрытии окна</div>
                    <div className="text-[11px] text-[#94A3B8]">Крестик прячет окно в трей без разрыва VPN (как в Happ и Telegram)</div>
                  </div>
                  <ToggleSwitch
                    checked={closeToTray}
                    onChange={(v) => {
                      setCloseToTray(v)
                      void SetCloseToTray(v)
                        .then(() => syncSettings())
                        .catch((e: unknown) => {
                          setCloseToTray(!v)
                          setSysNotice(`Ошибка: ${e instanceof Error ? e.message : String(e)}`)
                        })
                    }}
                    ariaLabel="Close to Tray"
                  />
                </div>

                <div className="px-4 py-3 flex items-center justify-between gap-4">
                  <div>
                    <div className="text-[#F8FAFC] font-medium">System Proxy Guard</div>
                    <div className="text-[11px] text-[#94A3B8]">Автовосстановление системного прокси, если его сбило другое приложение</div>
                  </div>
                  <ToggleSwitch
                    checked={proxyGuard}
                    onChange={(v) => {
                      setProxyGuard(v)
                      void SetProxyGuardEnabled(v)
                        .then(() => syncSettings())
                        .catch((e: unknown) => {
                          setProxyGuard(!v)
                          setSysNotice(`Ошибка: ${e instanceof Error ? e.message : String(e)}`)
                        })
                    }}
                    ariaLabel="System Proxy Guard"
                  />
                </div>

                <div className="px-4 py-3 flex items-center justify-between gap-4">
                  <div>
                    <div className="text-[#F8FAFC] font-medium">Battery Mode (VALTIS-Aegis 0% shaping)</div>
                    <div className="text-[11px] text-[#94A3B8]">Минимизирует расход батареи и трафика</div>
                  </div>
                  <ToggleSwitch
                    checked={batteryMode}
                    onChange={(v) => {
                      setBatteryMode(v)
                      void saveGeneralPatch({ batteryMode: v })
                    }}
                    ariaLabel="Battery Mode"
                  />
                </div>

                <div className="px-4 py-3 flex items-center justify-between gap-4">
                  <div className="flex items-center gap-2">
                    <div>
                      <div className="text-[#F8FAFC] font-medium">Анимации интерфейса</div>
                      <div className="text-[11px] text-[#94A3B8]">Плавные переходы, пульс кнопки и 3D-эффекты (выкл для экономии ресурсов)</div>
                    </div>
                    <InfoButton
                      heading="Анимации интерфейса"
                      body="Мгновенно включает или полностью отключает CSS-анимации и переходы во всем клиенте. Настройка сохраняется между запусками."
                      side="bottom"
                    />
                  </div>
                  <ToggleSwitch
                    checked={animationsOn}
                    onChange={(v) => {
                      setAnimationsOn(v)
                      void SetAnimationsEnabled(v)
                        .then(() => syncSettings())
                        .catch((e: unknown) => {
                          setAnimationsOn(!v)
                          setSysNotice(`Ошибка: ${e instanceof Error ? e.message : String(e)}`)
                        })
                    }}
                    ariaLabel="Анимации интерфейса"
                  />
                </div>

                <div className="px-4 py-3 flex items-center justify-between gap-4">
                  <div className="flex items-center gap-2">
                    <div>
                      <div className="text-[#F8FAFC] font-medium">Скрывать IP-адреса локаций по умолчанию</div>
                      <div className="text-[11px] text-[#94A3B8]">Маскирует IP в списке серверов для разрешенных ключей (запрет владельца ключа имеет приоритет)</div>
                    </div>
                    <InfoButton
                      heading="Политика скрытия IP"
                      body="Для ключей без запрета вы можете свободно открывать и скрывать IP. Если владелец подписки передал hide-server-ip: 1, показ IP для этой подписки заблокирован и честно помечен замком."
                      side="bottom"
                    />
                  </div>
                  <ToggleSwitch
                    checked={hideServerIPs}
                    onChange={(v) => {
                      setHideServerIPs(v)
                      void SetHideServerIPs(v)
                        .then(async () => {
                          await syncSettings()
                          await syncServers()
                        })
                        .catch((e: unknown) => {
                          setHideServerIPs(!v)
                          setSysNotice(`Ошибка: ${e instanceof Error ? e.message : String(e)}`)
                        })
                    }}
                    ariaLabel="Скрывать IP-адреса локаций"
                  />
                </div>

                {/* Mandatory HWID Binding (Cannot be disabled) */}
                <div className="px-4 py-3 flex flex-wrap items-center justify-between gap-3">
                  <div className="flex items-start gap-2 min-w-0">
                    <Lock className="w-4 h-4 text-[#00FFFF] shrink-0 mt-0.5" strokeWidth={1.7} />
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5">
                        <span className="text-[#F8FAFC] font-medium">HWID отслеживание устройства</span>
                        <span className="px-1.5 py-0.5 rounded bg-[#00FFFF]/10 border border-[#00FFFF]/30 text-[10px] font-mono text-[#00FFFF]">
                          Обязательно
                        </span>
                        <InfoButton
                          tone="accent"
                          heading="Обязательная привязка HWID"
                          body="В VALTIS передача хешированного идентификатора устройства (x-hwid) всегда включена и не может быть отключена. Это защищает подписки провайдеров от сливов и несанкционированного шаринга ключей."
                          side="bottom"
                        />
                      </div>
                      <div className="text-[11px] font-mono text-[#64748B] truncate mt-0.5">
                        HWID: {deviceInfo?.hwid || 'загрузка...'} · {deviceInfo?.deviceOs || 'Windows'}
                      </div>
                    </div>
                  </div>
                  <ToggleSwitch checked={true} disabled={true} onChange={() => {}} ariaLabel="HWID отслеживание (обязательно)" />
                </div>

                {/* Client Identity / User-Agent Spoofing */}
                <div className="px-4 py-3 space-y-2.5">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-1.5">
                      <span className="text-[#F8FAFC] font-medium">Имя клиента и User-Agent (маскировка под другие прокси-клиенты)</span>
                      <InfoButton
                        heading="Подмена названия клиента и User-Agent"
                        body="Позволяет маскировать VALTIS под Happ, Hiddify Next, v2rayN, Clash Meta, sing-box или задать полностью свое название. Меняет User-Agent при загрузке подписок и заголовок окна."
                        side="bottom"
                      />
                    </div>
                    <TactileButton
                      variant="accent"
                      size="xs"
                      onClick={() =>
                        void SetClientIdentity(idMode, customClientName).then(async () => {
                          await syncSettings()
                          setSysNotice('Идентификация клиента и User-Agent применены.')
                        })
                      }
                    >
                      Применить
                    </TactileButton>
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                    <select
                      aria-label="Выбор профиля клиента / User-Agent"
                      value={idMode}
                      onChange={(e) => setIdMode(e.target.value)}
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] text-[#EDEDED]"
                    >
                      {(idPresets.length > 0
                        ? idPresets
                        : [
                            { id: 'valtis', label: 'VALTIS (по умолчанию · Valtis/1.5.1)', userAgent: '', description: '' },
                            { id: 'valtis_compat', label: 'VALTIS + Совместимость (Happ/sing-box)', userAgent: '', description: '' },
                            { id: 'happ', label: 'Happ', userAgent: '', description: '' },
                            { id: 'hiddify', label: 'Hiddify Next', userAgent: '', description: '' },
                            { id: 'v2rayn', label: 'v2rayN', userAgent: '', description: '' },
                            { id: 'clash', label: 'Clash Meta / Mihomo', userAgent: '', description: '' },
                            { id: 'singbox', label: 'sing-box', userAgent: '', description: '' },
                            { id: 'custom', label: 'Свое название (Custom)', userAgent: '', description: '' },
                          ]
                      ).map((p) => (
                        <option key={p.id} value={p.id}>
                          {p.label}
                        </option>
                      ))}
                    </select>
                    <input
                      value={customClientName}
                      disabled={idMode !== 'custom'}
                      maxLength={96}
                      onChange={(e) => setCustomClientName(e.target.value)}
                      placeholder="Напр.: MyVPN/2.0 (Windows)"
                      aria-label="Свое название клиента / User-Agent"
                      className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED] placeholder-[#5A5A5A] disabled:opacity-40"
                    />
                  </div>
                </div>

                {/* Window Width / Height Customization */}
                <div className="px-4 py-3 space-y-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-1.5">
                      <span className="text-[#F8FAFC] font-medium">Размер окна (ширина и высота)</span>
                      <InfoButton
                        heading="Настройка размеров окна"
                        body="Вы можете тянуть края окна мышкой или задать точную ширину и высоту здесь. Размер автоматически подгоняется под ваш экран и DPI и сохраняется между запусками."
                        side="bottom"
                      />
                    </div>
                    <div className="flex flex-wrap items-center gap-1.5">
                      {[
                        { label: 'Компакт', w: 860, h: 580 },
                        { label: 'Стандарт', w: 1120, h: 740 },
                        { label: 'Широкий', w: 1380, h: 840 },
                      ].map((pr) => (
                        <button
                          key={pr.label}
                          type="button"
                          onClick={() => {
                            setWinWidthDraft(String(pr.w))
                            setWinHeightDraft(String(pr.h))
                            void SaveWindowSize(pr.w, pr.h).then(() => {
                              void syncSettings()
                              setSysNotice(`Размер окна: ${pr.w}x${pr.h}`)
                            })
                          }}
                          className="px-2 py-0.5 rounded bg-[#1E1E1E] border border-[#262626] text-[10px] font-mono text-[#CBD5E1] hover:border-[#00FFFF]/40"
                        >
                          {pr.label}
                        </button>
                      ))}
                      <button
                        type="button"
                        onClick={() =>
                          void ResetWindowSize().then(() => {
                            setWinWidthDraft('1120')
                            setWinHeightDraft('740')
                            void syncSettings()
                            setSysNotice('Размер окна сброшен на Авто (DPI).')
                          })
                        }
                        className="px-2 py-0.5 rounded bg-[#1E1E1E] border border-[#262626] text-[10px] font-mono text-[#94A3B8] hover:text-white"
                      >
                        Авто
                      </button>
                    </div>
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    <label className="flex items-center gap-1.5 font-mono text-[11px] text-[#94A3B8]">
                      <span>Ш:</span>
                      <input
                        type="number"
                        min={640}
                        max={3840}
                        value={winWidthDraft}
                        onChange={(e) => setWinWidthDraft(e.target.value)}
                        className="w-24 px-2 py-1 rounded bg-[#0A0A0A] border border-[#262626] text-[#EDEDED]"
                      />
                    </label>
                    <label className="flex items-center gap-1.5 font-mono text-[11px] text-[#94A3B8]">
                      <span>В:</span>
                      <input
                        type="number"
                        min={460}
                        max={2160}
                        value={winHeightDraft}
                        onChange={(e) => setWinHeightDraft(e.target.value)}
                        className="w-24 px-2 py-1 rounded bg-[#0A0A0A] border border-[#262626] text-[#EDEDED]"
                      />
                    </label>
                    <TactileButton
                      variant="secondary"
                      size="xs"
                      onClick={() => {
                        const w = Math.max(640, Math.min(3840, Number(winWidthDraft) || 1120))
                        const h = Math.max(460, Math.min(2160, Number(winHeightDraft) || 740))
                        setWinWidthDraft(String(w))
                        setWinHeightDraft(String(h))
                        void SaveWindowSize(w, h).then(() => {
                          void syncSettings()
                          setSysNotice(`Размер окна применен: ${w}x${h}`)
                        })
                      }}
                    >
                      Применить размер
                    </TactileButton>
                    {sysNotice && <span className="font-mono text-[10px] text-[#34D399]">{sysNotice}</span>}
                  </div>
                </div>

                <div className="px-4 py-3 flex items-center justify-between gap-4">
                  <span className="text-[#F8FAFC] font-medium">{t('general.language')}</span>
                  <SegmentControl
                    value={lang}
                    options={[
                      { id: 'ru', label: 'RU' },
                      { id: 'en', label: 'EN' },
                    ]}
                    onChange={(code) => setLang(code)}
                  />
                </div>
              </div>

              {/* Backup (.valtis-backup) & WebDAV Cloud Sync */}
              <BackupWebDAVSection />

              {/* Updates & Subscription Health & Pool */}
              <div className="rounded-lg border border-[#262626] bg-[#141414] divide-y divide-[#262626]">
                <div className="px-4 py-3 flex items-center justify-between gap-3">
                  <div className="min-w-0">
                    <div className="text-[#EDEDED] font-medium">{t('system.updateTitle')}</div>
                    <div className="text-[11px] font-mono text-[#5A5A5A] truncate">
                      {updMsg || updRes?.message || `Channel: ${providerState?.updateChannel || 'не задан'}`}
                    </div>
                  </div>
                  <button
                    type="button"
                    onClick={() =>
                      void (async () => {
                        setUpdMsg('')
                        try {
                          const res = await CheckForUpdates()
                          setUpdRes(res)
                          setUpdMsg(res.message)
                        } catch (e: unknown) {
                          setUpdMsg(e instanceof Error ? e.message : String(e))
                        }
                      })()
                    }
                    className="px-3 py-1.5 rounded-md bg-[#1E1E1E] border border-[#262626] text-[#00FFFF] shrink-0"
                  >
                    Проверить
                  </button>
                </div>

                <div className="px-4 py-3 flex items-center justify-between gap-3">
                  <div className="min-w-0">
                    <div className="text-[#EDEDED] font-medium">{t('system.subHealth')}</div>
                    <div className="text-[11px] font-mono text-[#8A8A8A] truncate">
                      {subHealth ? (lang === 'en' ? subHealth.summaryEn : subHealth.summaryRu) : 'idle'}
                    </div>
                  </div>
                  <button
                    type="button"
                    onClick={() =>
                      void (async () => {
                        try {
                          const st = await SelfHealRefreshSubscriptions(true)
                          setSubHealth(st)
                        } catch {
                          setSubHealth(await GetSubscriptionHealth())
                        }
                      })()
                    }
                    className="px-3 py-1.5 rounded-md bg-[#1E1E1E] border border-[#262626] text-[#EDEDED] shrink-0"
                  >
                    Обновить
                  </button>
                </div>

                <div className="px-4 py-3 space-y-2">
                  <div className="flex items-center justify-between">
                    <span className="text-[#EDEDED] font-medium">Server Pool &amp; Aegis Failover ({poolNodes.length})</span>
                    <button
                      type="button"
                      onClick={() =>
                        void RefreshServerPoolHealth()
                          .then(setPoolNodes)
                          .catch((e: unknown) => setSysNotice(`Pool error: ${e instanceof Error ? e.message : String(e)}`))
                      }
                      className="px-2.5 py-1 rounded bg-[#1E1E1E] border border-[#262626] text-[#00FFFF]"
                    >
                      Health-check
                    </button>
                  </div>
                  {poolNodes.length > 0 && (
                    <div className="max-h-28 overflow-y-auto divide-y divide-[#262626] font-mono text-[11px]">
                      {poolNodes.slice(0, 6).map((n) => (
                        <div key={n.id} className="py-1 flex items-center justify-between">
                          <span className="truncate text-[#EDEDED]">{stripFlagEmojis(n.name)}</span>
                          <span className={n.bestNow ? 'text-[#22C55E]' : 'text-[#8A8A8A]'}>
                            {n.bestNow ? 'best · ' : ''}
                            {n.latencyMs > 0 ? `${n.latencyMs}ms` : '--'}
                          </span>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              </div>

              {/* Privacy-First Crash Reports */}
              <div className="rounded-lg border border-[#262626] bg-[#141414] divide-y divide-[#262626]">
                <div className="px-4 py-3 flex items-center justify-between gap-4">
                  <div>
                    <div className="text-[#F8FAFC] font-medium">{t('system.crashTitle')}</div>
                    <div className="text-[11px] text-[#94A3B8]">
                      По умолчанию выключено. Без IP, UUID и URL серверов. Отправка только вручную.
                    </div>
                  </div>
                  <ToggleSwitch
                    checked={Boolean(crashState?.optInEnabled)}
                    ariaLabel="Crash reports opt-in"
                    onChange={(checked) =>
                      void SetCrashReportOptIn(checked)
                        .then(setCrashState)
                        .catch((e: unknown) => setCrashMsg(e instanceof Error ? e.message : String(e)))
                    }
                  />
                </div>

                <div className="px-4 py-3 space-y-2">
                  <input
                    value={crashEndpoint}
                    onChange={(e) => setCrashEndpoint(e.target.value)}
                    placeholder="https://provider.example/crash-reports"
                    className="w-full px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED] placeholder-[#5A5A5A]"
                  />
                  <pre className="p-2.5 rounded bg-[#0A0A0A] border border-[#262626] font-mono text-[10px] text-[#8A8A8A] max-h-28 overflow-y-auto whitespace-pre-wrap">
                    {crashPreview || 'Сбоев не зафиксировано.'}
                  </pre>
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-mono text-[11px] text-[#8A8A8A]">{crashMsg}</span>
                    <button
                      type="button"
                      disabled={!crashState?.optInEnabled || !crashState?.pendingReport || !crashEndpoint.trim()}
                      onClick={() =>
                        void (async () => {
                          setCrashMsg('')
                          try {
                            await SendCrashReport(crashEndpoint)
                            setCrashState(await GetCrashReportState())
                            setCrashPreview('')
                            setCrashMsg('Отчет отправлен.')
                          } catch (e: unknown) {
                            setCrashMsg(e instanceof Error ? e.message : String(e))
                          }
                        })()
                      }
                      className="px-3 py-1.5 rounded-md bg-[#1E1E1E] border border-[#262626] text-[#00FFFF] disabled:opacity-40"
                    >
                      {t('system.sendReport')}
                    </button>
                  </div>
                </div>
              </div>

              {/* About Footer */}
              <section
                ref={aboutRef}
                tabIndex={-1}
                aria-labelledby="vt-about-heading"
                className="vt-about flex items-start gap-3 rounded-lg border border-white/10 bg-[#11151B] px-4 py-3"
              >
                <img
                  src={brand.logo_url || valtisLogoPng}
                  alt=""
                  className="h-8 w-8 shrink-0 rounded-lg object-contain"
                />
                <div className="min-w-0">
                  <h3 id="vt-about-heading" className="text-xs font-semibold text-[#F1F5F9] break-words">
                    О программе · {brand.name && brand.name !== 'VALTIS_NEXT' ? brand.name : 'VALTIS'} {version} · BETA
                  </h3>
                  <p className="mt-1 font-mono text-[11px] leading-4 text-[#B8C6D8]">
                    GPL-3.0 · sing-box 1.14.9 + Xray 26.11.9 · Windows / Linux / macOS
                  </p>
                  <div className="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-[#94A3B8]">
                    <button
                      type="button"
                      className="vt-about-link"
                      onClick={() => openAboutLink('https://github.com/bobikgogusg-dev/VALTIS')}
                    >
                      GitHub
                    </button>
                    <span>
                      Официальный канал в Telegram{' '}
                      <button
                        type="button"
                        className="vt-about-link"
                        onClick={() => openAboutLink('https://t.me/valtis_proxy')}
                      >
                        @valtis_proxy
                      </button>
                    </span>
                  </div>
                  {providerState?.enabled && brand.show_powered_by && (
                    <p className="mt-1 text-[11px] text-[#94A3B8]">Powered by VALTIS</p>
                  )}
                </div>
              </section>
            </div>
          )}
        </div>
      </main>
    </div>
  )
}
