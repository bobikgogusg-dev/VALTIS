import React, { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import {
  Activity,
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  Bell,
  CalendarClock,
  Check,
  ChevronDown,
  ChevronRight,
  ChevronUp,
  ChevronsDownUp,
  ChevronsUpDown,
  ClipboardPaste,
  Code2,
  Copy,
  CreditCard,
  Edit3,
  ExternalLink,
  Eye,
  EyeOff,
  Gauge,
  Globe,
  GripVertical,
  History,
  ImagePlus,
  KeyRound,
  Layers,
  Lock,
  Megaphone,
  MessageCircle,
  MoreHorizontal,
  Palette,
  Pin,
  PinOff,
  Play,
  Plus,
  QrCode,
  RefreshCw,
  RotateCcw,
  Search,
  Send,
  Shield,
  ShieldAlert,
  SlidersHorizontal,
  Sparkles,
  Square,
  Tag,
  Trash2,
  X,
  Zap,
} from 'lucide-react'
import {
  OpenExternalURL,
  TestCustomPingURL,
  ValidateCustomPingURL,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type {
  CustomPingTestResult,
  LocationCustomizationSnapshot,
  ProbeProgress,
  Profile,
  ProtocolFilterChip,
  QuickLink,
  Subscription,
  SubscriptionQuotaBar,
  SubscriptionUpdateCard,
} from '../../wailsjs/valtis-next/backend/core/models'
import type { ProbeResult } from '../../wailsjs/valtis-next/backend/probe/models'
import { QuickStatus } from '../../wailsjs/valtis-next/backend/probe/models'
import type { FullProbeProgress } from '../stores/useServersStore'
import { useAppearanceStore } from '../stores/useAppearanceStore'
import { useServersStore } from '../stores/useServersStore'
import { pushToast } from '../stores/useToastStore'
import { copyWithToast } from '../utils/clipboard'
import { buildHashtagChips, classifyProbeOutcome, tagToneClasses } from '../utils/hashtags'
import { evaluateProfileForMaxAnonymity, getSubOwnerLabel, getSubscriptionRestrictions } from '../utils/privacyFilter'
import { detectAegisGear, formatProtocolLabel, isAegisProfile } from '../utils/protocolLabel'
import { cardFontClass, LocationDivider } from './CardStyleModal'
import { ConfirmModal } from './ConfirmModal'
import { PING_DISPLAY_STYLE_OPTIONS, PingTest } from './PingTest'
import { QRModal } from './QRModal'
import { RawJSONModal } from './RawJSONModal'
import { COUNTRIES, ServerIcon, stripFlagEmojis } from './ServerIcon'
import {
  SubscriptionQuotaBars,
  readTrafficDisplayStyle,
  saveTrafficDisplayStyle,
  type TrafficDisplayStyle,
} from './SubscriptionQuotaBars'
import { TrafficCounterBar } from './TrafficCounterBar'
import { ContextMenu, type ContextMenuItem } from './ui/ContextMenu'
import { TactileButton } from './ui/Controls'
import { InfoButton } from './ui/InfoButton'
import { Tooltip } from './ui/Tooltip'

interface ServerListProps {
  expanded?: boolean
  connected?: boolean
  showTrafficBar?: boolean
  hideServerIps?: boolean
  onToggleHideServerIps?: (nextHidden: boolean) => Promise<void>
  profiles: Profile[]
  subscriptions?: Subscription[]
  manualPinned?: boolean
  manualCollapsed?: boolean
  busySubId?: string
  activeProfileId: string
  autoMode?: boolean
  bestServerId?: string
  subHealthText?: string
  protocolFilter: string
  probeResults: Record<string, ProbeResult>
  refreshingIds?: Record<string, boolean>
  runningProfileIds?: Record<string, boolean>
  fullProbeState?: Record<string, FullProbeProgress>
  probeProgress?: ProbeProgress | null
  autoDisableDead?: boolean
  problemLocationAction?: string
  maxVisibleLatencyMs?: number
  filterHighPing?: boolean
  filterUnavailable?: boolean
  filterNoPing?: boolean
  customSnap?: LocationCustomizationSnapshot | null
  busyImport: boolean
  busyPing: boolean
  initialLoading?: boolean
  hwidText?: string
  error?: string
  notice?: string
  onSelect: (id: string) => void
  onHighlightOnly?: (id: string) => void
  onConnectProfile?: (id: string) => void
  onQuickRename?: (profile: Profile, nextName: string) => Promise<void>
  onSelectAuto?: () => void
  onDelete: (id: string) => void
  onToggleSubPin?: (subId: string) => Promise<void>
  onToggleSubCollapse?: (subId: string) => Promise<void>
  onSetAllSubsCollapsed?: (collapsed: boolean) => Promise<void>
  onReorderSubscriptions?: (orderedSubIds: string[]) => Promise<void>
  onUpdateSubscriptionTags?: (subId: string, tags: string[]) => Promise<void>
  onOpenSecurityTab?: (subId: string) => void
  onRefreshSingleSub?: (subId: string) => Promise<void>
  onPingSingleSub?: (subId: string) => Promise<void>
  onDeleteSubscription?: (subId: string) => Promise<void>
  onFilterChange: (proto: string) => void
  onOpenIconPicker: (profile: Profile) => void
  onOpenSubIconPicker?: (sub: Subscription) => void
  onUpdateSubExpiryDisplay?: (subId: string, format: string, label: string, warnDays: number) => Promise<void>
  onSetSubUpdatesState?: (subId: string, hidden: boolean, markRead: boolean) => Promise<void>
  onResetSubCustomizations?: (subId: string) => Promise<void>
  onOpenStylePicker: (profile: Profile) => void
  onOpenMetaEditor?: (profile: Profile) => void
  onReorder?: (orderedIds: string[]) => Promise<void>
  onRestoreDeleted?: (ids: string[]) => Promise<void>
  onOpenProbeDetails: (profile: Profile) => void
  onImport: (raw: string) => Promise<boolean>
  onImportAndConnect?: (raw: string) => Promise<boolean>
  onRefresh: () => Promise<void>
  activePingMode?: string
  activePingLoadMode?: string
  pingDisplayStyle?: string
  customPingUrl?: string
  onPingAll: () => Promise<void>
  onRunAvailabilityOnce?: () => Promise<void>
  onSelectPingModeOnly?: (mode: string) => Promise<boolean>
  onPingWithMode?: (mode: string) => Promise<void>
  onPingLoadModeChange?: (loadMode: string) => Promise<void>
  onPingDisplayStyleChange?: (style: string) => void
  onPingSingleProfile?: (profileId: string) => Promise<void>
  onForceRefreshPing: () => Promise<void>
  onCancelPing: () => Promise<void>
  privacyMode?: 'standard' | 'maximum'
  locationClickAction?: 'always_connect' | 'switch_when_connected' | 'select_only'
  pingErrorStyle?: 'question' | 'na'
  announcementBadgeStyle?: 'exclamation' | 'count' | 'dot'
  showProtocolColumn?: boolean
  showFlags?: boolean
  onDisableMaxAnonymity?: () => Promise<void>
  onOpenSettingsTab?: (tab: string, subId?: string) => void
  onOpenAnnouncements?: (sub: Subscription) => void
}

const DEFAULT_PROTOCOL_FILTERS: ProtocolFilterChip[] = [
  { id: 'ALL', label: 'Все', matchType: 'all', matchValue: 'all', hidden: false, custom: false },
  { id: 'proto:vless', label: 'VLESS', matchType: 'protocol', matchValue: 'vless', hidden: false, custom: false },
  { id: 'tr:xhttp', label: 'XHTTP', matchType: 'transport', matchValue: 'xhttp', hidden: false, custom: false },
  { id: 'tr:vision', label: 'Vision', matchType: 'transport', matchValue: 'vision', hidden: false, custom: false },
  { id: 'tr:grpc', label: 'gRPC', matchType: 'transport', matchValue: 'grpc', hidden: false, custom: false },
  { id: 'tr:ws', label: 'WS', matchType: 'transport', matchValue: 'ws', hidden: false, custom: false },
  { id: 'tr:httpupgrade', label: 'HTTPUpgrade', matchType: 'transport', matchValue: 'httpupgrade', hidden: false, custom: false },
  { id: 'feat:mlkem', label: 'ML-KEM', matchType: 'feature', matchValue: 'mlkem', hidden: false, custom: false },
  { id: 'feat:json', label: 'JSON / Auto', matchType: 'feature', matchValue: 'json', hidden: false, custom: false },
  { id: 'proto:valtis-aegis', label: 'VALTIS-Aegis', matchType: 'protocol', matchValue: 'valtis-aegis', hidden: false, custom: false },
  { id: 'proto:anytls', label: 'AnyTLS', matchType: 'protocol', matchValue: 'anytls', hidden: false, custom: false },
  { id: 'proto:trojan', label: 'Trojan', matchType: 'protocol', matchValue: 'trojan', hidden: false, custom: false },
  { id: 'proto:vmess', label: 'VMess', matchType: 'protocol', matchValue: 'vmess', hidden: false, custom: false },
  { id: 'proto:shadowsocks', label: 'SS', matchType: 'protocol', matchValue: 'shadowsocks', hidden: false, custom: false },
  { id: 'proto:hysteria2', label: 'HY2', matchType: 'protocol', matchValue: 'hysteria2', hidden: false, custom: false },
  { id: 'proto:tuic', label: 'TUIC', matchType: 'protocol', matchValue: 'tuic', hidden: false, custom: false },
  { id: 'proto:wireguard', label: 'WG', matchType: 'protocol', matchValue: 'wireguard', hidden: false, custom: false },
  { id: 'proto:amneziawg', label: 'AWG', matchType: 'protocol', matchValue: 'amneziawg', hidden: false, custom: false },
]

function matchesProtocolFilterChip(p: Profile, chip: ProtocolFilterChip): boolean {
  if (chip.matchType === 'all' || chip.id === 'ALL') return true
  const val = (chip.matchValue || '').toLowerCase()
  const ob = (p.outbound || {}) as Record<string, unknown>
  const tr = (ob.transport || {}) as Record<string, unknown>
  const trType = typeof tr.type === 'string' ? tr.type.toLowerCase() : ''
  const obFlow = typeof ob.flow === 'string' ? ob.flow.toLowerCase() : ''
  const rawLow = (p.rawUri || '').toLowerCase()
  const labelLow = formatProtocolLabel(p).toLowerCase()

  if (chip.matchType === 'protocol') {
    if (val === 'valtis-aegis') return isAegisProfile(p)
    return (p.protocol || '').toLowerCase() === val
  }
  if (chip.matchType === 'transport') {
    if (val === 'xhttp') return trType === 'xhttp' || trType === 'splithttp' || rawLow.includes('type=xhttp') || rawLow.includes('type=splithttp') || labelLow.includes('xhttp')
    if (val === 'vision') return obFlow.includes('vision') || rawLow.includes('vision') || labelLow.includes('vision')
    if (val === 'grpc') return trType === 'grpc' || rawLow.includes('type=grpc') || labelLow.includes('grpc')
    if (val === 'ws') return trType === 'ws' || rawLow.includes('type=ws') || labelLow.includes('· ws')
    if (val === 'httpupgrade') return trType === 'httpupgrade' || rawLow.includes('type=httpupgrade')
    return trType === val || labelLow.includes(val)
  }
  if (chip.matchType === 'feature') {
    if (val === 'mlkem') return rawLow.includes('mlkem') || labelLow.includes('ml-kem')
    if (val === 'json') return Boolean(p.rawXrayJson) || p.name.toLowerCase().includes('авто') || p.name.toLowerCase().includes('auto')
    return labelLow.includes(val) || p.name.toLowerCase().includes(val)
  }
  return true
}

function protocolDescription(p: Profile): string {
  const aegisGear = detectAegisGear(p)
  if (aegisGear) {
    switch (aegisGear) {
      case 'xhttp-reality':
      case 'xhttp':
        return 'VALTIS-Aegis · XHTTP + REALITY + ML-KEM (анти-16 КБ ТСПУ + xmux ротация)'
      case 'vision-reality':
      case 'vision':
        return 'VALTIS-Aegis · Vision + REALITY (максимальная скорость, без TLS-in-TLS)'
      case 'anytls-pad':
      case 'anytls':
        return 'VALTIS-Aegis · AnyTLS (динамический паддинг против GFW и ИИ-анализа)'
      case 'xhttp-cdn':
      case 'cdn':
        return 'VALTIS-Aegis · CDN XHTTP (скрытый IP VPS за доменом / CDN)'
      case 'ru-bridge':
      case 'bridge':
        return 'VALTIS-Aegis · RU-Мост (российский белый SNI -> выход через ЕС)'
      default:
        return 'VALTIS-Aegis · единый адаптивный 5-ступенчатый анти-ТСПУ/GFW/ИИ протокол'
    }
  }
  switch ((p.protocol || '').toLowerCase()) {
    case 'anytls':
      return 'AnyTLS · маскировка TLS с динамическим паддингом'
    case 'vless':
      return `${formatProtocolLabel(p)} · легковесный прокси-транспорт`
    case 'hysteria2':
    case 'hy2':
      return 'Hysteria2 · QUIC-транспорт для сетей с потерями'
    default:
      return `${formatProtocolLabel(p)} · совместимый протокол`
  }
}

function countryNameRu(code?: string): string {
  const c = (code || '').toUpperCase()
  const hit = COUNTRIES.find((x) => x.code === c)
  return hit ? hit.ru : c || 'Локация'
}

export const ServerList: React.FC<ServerListProps> = ({
  connected = false,
  hideServerIps = true,
  onToggleHideServerIps,
  profiles,
  subscriptions = [],
  manualPinned = false,
  manualCollapsed = false,
  busySubId = '',
  activeProfileId,
  autoMode,
  bestServerId,
  subHealthText,
  protocolFilter,
  probeResults,
  refreshingIds,
  runningProfileIds,
  fullProbeState,
  probeProgress,
  autoDisableDead = false,
  problemLocationAction = 'off',
  maxVisibleLatencyMs = 1000,
  filterHighPing = false,
  filterUnavailable = false,
  filterNoPing = false,
  customSnap,
  busyImport,
  busyPing,
  initialLoading = false,
  hwidText,
  error,
  notice,
  onSelect,
  onHighlightOnly,
  onConnectProfile,
  onQuickRename,
  onSelectAuto,
  onDelete,
  onToggleSubPin,
  onToggleSubCollapse,
  onSetAllSubsCollapsed,
  onReorderSubscriptions,
  onUpdateSubscriptionTags,
  onOpenSecurityTab,
  onRefreshSingleSub,
  onPingSingleSub,
  onDeleteSubscription,
  onFilterChange,
  onOpenIconPicker,
  onOpenSubIconPicker,
  onUpdateSubExpiryDisplay,
  onSetSubUpdatesState,
  onResetSubCustomizations,
  onOpenStylePicker,
  onOpenMetaEditor,
  onReorder,
  onRestoreDeleted,
  onOpenProbeDetails,
  onImport,
  onImportAndConnect,
  onRefresh,
  expanded = true,
  showTrafficBar = true,
  activePingMode = 'clash_unified',
  activePingLoadMode = 'default',
  pingDisplayStyle = 'exact_source',
  customPingUrl = '',
  onPingAll,
  onRunAvailabilityOnce,
  onSelectPingModeOnly,
  onPingWithMode,
  onPingLoadModeChange,
  onPingDisplayStyleChange,
  onPingSingleProfile,
  onForceRefreshPing,
  onCancelPing,
  privacyMode = 'standard',
  locationClickAction = 'switch_when_connected',
  pingErrorStyle = 'question',
  announcementBadgeStyle = 'exclamation',
  showProtocolColumn = true,
  showFlags = true,
  onDisableMaxAnonymity,
  onOpenSettingsTab,
  onOpenAnnouncements,
}) => {
  const [customUrlDraft, setCustomUrlDraft] = useState(customPingUrl || '')
  const [customUrlTesting, setCustomUrlTesting] = useState(false)
  const [customUrlResult, setCustomUrlResult] = useState<CustomPingTestResult | null>(null)
  const [customUrlErr, setCustomUrlErr] = useState('')
  const [pingMenuOpen, setPingMenuOpen] = useState(false)
  const [pingMenuPos, setPingMenuPos] = useState<{ top: number; left: number; width: number; maxHeight: number }>({
    top: 56,
    left: 16,
    width: 344,
    maxHeight: 460,
  })
  const pingMenuRef = useRef<HTMLDivElement | null>(null)
  const pingPopoverRef = useRef<HTMLDivElement | null>(null)
  const customUrlTestSeqRef = useRef(0)

  useEffect(() => {
    if (!pingMenuOpen) return
    const updatePosition = () => {
      const anchor = pingMenuRef.current
      if (!anchor) return
      const rect = anchor.getBoundingClientRect()
      const pad = 10
      const vw = window.innerWidth
      const vh = window.innerHeight
      const width = Math.min(344, Math.max(260, vw - pad * 2))
      const left = Math.max(pad, Math.min(rect.right - width, vw - width - pad))
      const spaceBelow = vh - rect.bottom - pad
      const spaceAbove = rect.top - pad
      const openAbove = spaceBelow < 280 && spaceAbove > spaceBelow
      const avail = openAbove ? spaceAbove - 6 : spaceBelow - 6
      const maxHeight = Math.max(220, Math.min(520, avail))
      const top = openAbove ? Math.max(pad, rect.top - maxHeight - 6) : Math.min(vh - maxHeight - pad, rect.bottom + 6)
      setPingMenuPos({ top, left, width, maxHeight })
    }
    updatePosition()
    const onDocDown = (e: PointerEvent) => {
      const target = e.target as Node | null
      if (
        target &&
        (pingMenuRef.current?.contains(target) || pingPopoverRef.current?.contains(target))
      ) {
        return
      }
      setPingMenuOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setPingMenuOpen(false)
    }
    document.addEventListener('pointerdown', onDocDown)
    document.addEventListener('keydown', onKey)
    window.addEventListener('resize', updatePosition)
    window.addEventListener('scroll', updatePosition, true)
    return () => {
      document.removeEventListener('pointerdown', onDocDown)
      document.removeEventListener('keydown', onKey)
      window.removeEventListener('resize', updatePosition)
      window.removeEventListener('scroll', updatePosition, true)
    }
  }, [pingMenuOpen])

  const PING_MODE_ITEMS = [
    { id: 'clash_unified', short: 'Clash #2', label: 'Топ #2 · Clash Unified (по умолч.)', hint: '2-й keep-alive HTTP запрос + резерв Google' },
    { id: 'smart_universal', short: 'Smart 2.0', label: 'Топ #1 · VALTIS Smart 2.0', hint: '2-фазный прогретый замер + цепочка резервов' },
    { id: 'happ_proxy', short: 'Happ', label: 'Топ #3 · Happ Via Proxy (cold)', hint: 'Холодный HTTP 204 через прокси + Google' },
    { id: 'cloudflare_204', short: 'CF 204', label: 'Топ #4 · Karing / CF 204', hint: 'Строгий URLTest до Cloudflare 204' },
    { id: 'gstatic_204', short: 'Google 204', label: 'Топ #5 · v2rayN / Google 204', hint: 'Строгий Real Delay до gstatic 204' },
    { id: 'cloudflare_trace', short: 'CF Trace', label: 'Hiddify · CF Trace + IP', hint: 'Замер + определение выходного IP' },
    { id: 'dual_real', short: 'Dual 204', label: 'Incy / Throne · Dual 204', hint: 'Двойной проход CF + Google' },
    { id: 'custom_cloudflare', short: 'Свой URL', label: 'Свой URL / Worker', hint: 'Строгий тест вашего HTTPS-эндпоинта' },
    { id: 'availability_only', short: 'Доступн.', label: 'Доступность (3.5с)', hint: 'Быстрая проверка работает / нет' },
    { id: 'protocol_handshake', short: 'Handshake', label: 'Handshake (TLS / QUIC)', hint: 'Прямое рукопожатие до сервера' },
    { id: 'tcp_only', short: 'TCP', label: 'Happ / v2rayN · TCP (порт)', hint: 'Прямой TCP connect до порта VPS' },
  ] as const
  const activePingShort = PING_MODE_ITEMS.find((m) => m.id === activePingMode)?.short || 'Clash #2'
  useEffect(() => {
    setCustomUrlDraft(customPingUrl || '')
    setCustomUrlResult(null)
    setCustomUrlErr('')
  }, [customPingUrl])

  const safeURLForToast = (raw: string): string => {
    try {
      const u = new URL(raw)
      return u.host + (u.pathname && u.pathname !== '/' ? u.pathname : '')
    } catch {
      return raw.split('?')[0]
    }
  }

  const handleTestInlineCustomURL = async () => {
    const seq = ++customUrlTestSeqRef.current
    const draftSnapshot = customUrlDraft
    setCustomUrlErr('')
    setCustomUrlResult(null)
    setCustomUrlTesting(true)
    try {
      const res = await TestCustomPingURL(draftSnapshot, activeProfileId)
      if (customUrlTestSeqRef.current !== seq) return
      setCustomUrlResult(res)
      if (!res.ok) {
        setCustomUrlErr(res.errorMessage || res.errorCode || 'URL не ответил')
      }
    } catch (e: unknown) {
      if (customUrlTestSeqRef.current !== seq) return
      setCustomUrlErr(e instanceof Error ? e.message : String(e))
    } finally {
      if (customUrlTestSeqRef.current === seq) {
        setCustomUrlTesting(false)
      }
    }
  }

  const handleSaveInlineCustomURL = async () => {
    setCustomUrlErr('')
    try {
      const val = await ValidateCustomPingURL(customUrlDraft)
      if (!val.valid) {
        setCustomUrlErr(val.error || 'Некорректный HTTPS URL')
        return
      }
      const updated = await useServersStore.getState().patchProbeSettings({
        quickPingMode: 'custom_cloudflare' as never,
        customPingUrl: val.normalizedUrl,
      })
      if (!updated) return
      setCustomUrlDraft(updated.customPingUrl || '')
      pushToast({
        kind: 'info',
        message: updated.customPingUrl
          ? `Свой URL сохранен (${safeURLForToast(updated.customPingUrl)})`
          : 'Свой URL очищен',
      })
      if (updated.customPingUrl) {
        await useServersStore.getState().startQuickPingWithMode('custom_cloudflare', true)
      }
    } catch (e: unknown) {
      setCustomUrlErr(e instanceof Error ? e.message : String(e))
    }
  }
  const [showAdd, setShowAdd] = useState(false)
  const [showRestore, setShowRestore] = useState(false)
  const [searchQuery, setSearchQuery] = useState('')
  const [tagFilter, setTagFilter] = useState('ALL')
  const [subFilter, setSubFilter] = useState('ALL')
  const [confirmDeleteSub, setConfirmDeleteSub] = useState<{ id: string; title: string } | null>(null)
  const [confirmResetSub, setConfirmResetSub] = useState<{ id: string; title: string } | null>(null)
  const [activeUpdateTabBySub, setActiveUpdateTabBySub] = useState<Record<string, number>>({})
  const [revealHiddenByPing, setRevealHiddenByPing] = useState(false)
  const [showFilterEditor, setShowFilterEditor] = useState(false)
  const [newFilterLabel, setNewFilterLabel] = useState('')
  const [newFilterType, setNewFilterType] = useState<'protocol' | 'transport' | 'feature'>('transport')
  const [newFilterValue, setNewFilterValue] = useState('')
  const [qrState, setQrState] = useState<{ open: boolean; mode: 'scan' | 'show'; profile: Profile | null }>({
    open: false,
    mode: 'scan',
    profile: null,
  })
  const [rawJsonTarget, setRawJsonTarget] = useState<Profile | null>(null)
  const [dragId, setDragId] = useState<string | null>(null)
  const [dragOverId, setDragOverId] = useState<string | null>(null)
  const [draft, setDraft] = useState('')
  const [clipErr, setClipErr] = useState('')
  const [nowMs, setNowMs] = useState(() => Date.now())
  const [expandedDescIds, setExpandedDescIds] = useState<Record<string, boolean>>({})
  const [archiveSearch, setArchiveSearch] = useState('')
  const subShowIPOverrides = useServersStore((s) => s.subShowIPOverrides)
  const setSubShowIPOverride = useServersStore((s) => s.setSubShowIPOverride)

  // Inline rename state (triggered from right-click ContextMenu -> Переименовать)
  const [renamingId, setRenamingId] = useState<string | null>(null)
  const [renameDraft, setRenameDraft] = useState('')
  const [editingSubTagsId, setEditingSubTagsId] = useState<string | null>(null)
  const [subTagDraft, setSubTagDraft] = useState('')
  const [trafficStyle, setTrafficStyle] = useState<TrafficDisplayStyle>(() => readTrafficDisplayStyle())

  const handleCycleTrafficStyle = () => {
    const order: TrafficDisplayStyle[] = ['happ', 'cards', 'compact', 'minimal']
    const next = order[(order.indexOf(trafficStyle) + 1) % order.length]
    setTrafficStyle(next)
    saveTrafficDisplayStyle(next)
  }

  // Unified right-click context menu state (V4.3)
  const [ctxMenu, setCtxMenu] = useState<{ open: boolean; x: number; y: number; items: ContextMenuItem[] }>({
    open: false,
    x: 0,
    y: 0,
    items: [],
  })

  const listRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    let id: number | null = null
    const start = () => {
      if (id === null) {
        id = window.setInterval(() => setNowMs(Date.now()), 10_000)
      }
    }
    const stop = () => {
      if (id !== null) {
        window.clearInterval(id)
        id = null
      }
    }
    const onVis = () => {
      if (document.hidden) {
        stop()
      } else {
        setNowMs(Date.now())
        start()
      }
    }
    if (!document.hidden) start()
    document.addEventListener('visibilitychange', onVis)
    return () => {
      stop()
      document.removeEventListener('visibilitychange', onVis)
    }
  }, [])

  const overrides = customSnap?.overrides || {}
  const deletedList = customSnap?.deleted || []

  const { chips: tagChips, tagsByProfileId } = useMemo(
    () => buildHashtagChips(profiles, subscriptions, overrides, probeResults),
    [profiles, subscriptions, overrides, probeResults],
  )

  const appearance = useAppearanceStore((s) => s.appearance)
  const updateAppearance = useAppearanceStore((s) => s.update)

  const protocolFilterChips = useMemo<ProtocolFilterChip[]>(() => {
    const saved = appearance.protocolFilters
    return Array.isArray(saved) && saved.length > 0 ? saved : DEFAULT_PROTOCOL_FILTERS
  }, [appearance.protocolFilters])

  const effectiveProtocol = expanded ? protocolFilter : 'ALL'
  const effectiveTag = expanded ? tagFilter : 'ALL'
  const effectiveSub = expanded ? subFilter : 'ALL'

  const { filtered, hiddenByPingFilterCount } = useMemo(() => {
    const activeChip = protocolFilterChips.find((c) => c.id === effectiveProtocol)
    let base =
      effectiveProtocol === 'ALL' || !activeChip
        ? profiles
        : profiles.filter((p) => matchesProtocolFilterChip(p, activeChip))
    if (effectiveTag !== 'ALL') {
      base = base.filter((p) => tagsByProfileId.get(p.id)?.has(effectiveTag))
    }
    const q = searchQuery.trim().toLowerCase()
    if (q) {
      const lockedSubSet = new Set(subscriptions.filter((s) => s.hideServerIp).map((s) => s.id))
      const qTag = q.startsWith('#') ? q.slice(1) : q
      base = base.filter((p) => {
        const ov = overrides[p.id]
        const displayName = (ov?.customName || p.name).toLowerCase()
        const effTags = Array.from(tagsByProfileId.get(p.id) || []).join(' ').toLowerCase()
        const grpStr = (ov?.group || '').toLowerCase()
        const protoStr = formatProtocolLabel(p).toLowerCase()
        const allowIPSearch = !(p.subId && lockedSubSet.has(p.subId))
        return (
          displayName.includes(q) ||
          (allowIPSearch && p.address.toLowerCase().includes(q)) ||
          effTags.includes(qTag) ||
          grpStr.includes(q) ||
          protoStr.includes(q)
        )
      })
    }

    // By default (`problemLocationAction === 'off'`), NEVER hide or move any location (including 500ms+ working nodes)!
    const action = (problemLocationAction || 'off').toLowerCase()
    if (action === 'off' || (!filterHighPing && !filterUnavailable && !filterNoPing)) {
      return { filtered: base, hiddenByPingFilterCount: 0 }
    }

    const thresholdMs = Math.max(100, maxVisibleLatencyMs || 1000)
    const matchesProblemFilter = (p: Profile): boolean => {
      const pr = probeResults[p.id]
      if (!pr || pr.quickStatus === QuickStatus.QuickStatusUnknown) return false
      const isOK = Boolean(
        pr.latencyMs >= 0 &&
          (pr.protocolTested
            ? pr.protocolWorking
            : pr.quickStatus === QuickStatus.QuickStatusOK || pr.quickStatus === QuickStatus.QuickStatusDegraded),
      )
      if (isOK) {
        return Boolean(filterHighPing && !pr.availabilityOnly && pr.latencyMs > thresholdMs)
      }
      const reason = (pr.healthReason || '').toLowerCase()
      const isHardDead = Boolean(
        !pr.tcpFallbackOk &&
          (reason.includes('refused') ||
            reason.includes('tls_handshake_fail') ||
            reason.includes('config_invalid') ||
            reason.includes('unsupported_transport') ||
            reason.includes('xray_missing')),
      )
      if (isHardDead) {
        return Boolean(filterUnavailable)
      }
      return Boolean(filterNoPing)
    }

    if (action === 'hide') {
      let hiddenCnt = 0
      const visible: Profile[] = []
      for (const p of base) {
        if (matchesProblemFilter(p)) {
          hiddenCnt++
          if (revealHiddenByPing) visible.push(p)
        } else {
          visible.push(p)
        }
      }
      return { filtered: visible, hiddenByPingFilterCount: hiddenCnt }
    }

    // action === 'move_bottom': stably demote ONLY user-selected problem locations to the bottom
    const normal: Profile[] = []
    const demoted: Profile[] = []
    for (const p of base) {
      if (matchesProblemFilter(p)) {
        demoted.push(p)
      } else {
        normal.push(p)
      }
    }
    return { filtered: [...normal, ...demoted], hiddenByPingFilterCount: 0 }
  }, [
    profiles,
    subscriptions,
    effectiveProtocol,
    protocolFilterChips,
    effectiveTag,
    searchQuery,
    overrides,
    probeResults,
    tagsByProfileId,
    problemLocationAction,
    maxVisibleLatencyMs,
    filterHighPing,
    filterUnavailable,
    filterNoPing,
    revealHiddenByPing,
  ])

  const handleDropOn = async (targetId: string) => {
    setDragOverId(null)
    if (!dragId || dragId === targetId || !onReorder) return
    const dragProf = profiles.find((p) => p.id === dragId)
    const targetProf = profiles.find((p) => p.id === targetId)
    if (!dragProf || !targetProf || (dragProf.subId || '') !== (targetProf.subId || '')) {
      setDragId(null)
      return
    }
    const ids = profiles.map((p) => p.id)
    const fromIdx = ids.indexOf(dragId)
    const toIdx = ids.indexOf(targetId)
    if (fromIdx < 0 || toIdx < 0) return
    ids.splice(fromIdx, 1)
    ids.splice(toIdx, 0, dragId)
    setDragId(null)
    await onReorder(ids)
  }

  const protoCounts = useMemo(() => {
    const counts: Record<string, number> = { ALL: profiles.length }
    for (const chip of protocolFilterChips) {
      if (chip.id === 'ALL') continue
      let c = 0
      for (const p of profiles) {
        if (matchesProtocolFilterChip(p, chip)) c++
      }
      counts[chip.id] = c
    }
    return counts
  }, [profiles, protocolFilterChips])

  interface SubSection {
    id: string
    rawSub?: Subscription
    title: string
    subtitle: string
    expire: number
    expireText: string
    customIcon: string
    expiryFormat: string
    expiryLabel: string
    expiryWarnDays: number
    updates: SubscriptionUpdateCard[]
    updatesHash: string
    updatesReadHash: string
    updatesHidden: boolean
    updatedAt: number
    description: string
    quickLinks: QuickLink[]
    quotaBars: SubscriptionQuotaBar[]
    pinned: boolean
    collapsed: boolean
    orderIndex: number
    tags: string[]
    lockTspu: boolean
    lockTspuReason: string
    isManual: boolean
    hideServerIp: boolean
    hideServerIpReason: string
    totalCount: number
    workingCount: number
    inconclusiveCount: number
    deadCount: number
    checkedCount: number
    items: Profile[]
    hasActive: boolean
  }

  const renderQuickLinkIcon = (kind: string) => {
    switch (kind) {
      case 'support':
        return <MessageCircle className="w-3 h-3 shrink-0" strokeWidth={1.5} />
      case 'telegram':
        return <Send className="w-3 h-3 shrink-0" strokeWidth={1.5} />
      case 'announce':
        return <Megaphone className="w-3 h-3 shrink-0" strokeWidth={1.5} />
      case 'renew':
        return <CreditCard className="w-3 h-3 shrink-0" strokeWidth={1.5} />
      case 'web':
        return <Globe className="w-3 h-3 shrink-0" strokeWidth={1.5} />
      default:
        return <ExternalLink className="w-3 h-3 shrink-0" strokeWidth={1.5} />
    }
  }

  const sections = useMemo<SubSection[]>(() => {
    const knownSubIds = new Set(subscriptions.map((s) => s.id))
    const totalBySub: Record<string, number> = {}
    const workingBySub: Record<string, number> = {}
    const inconclusiveBySub: Record<string, number> = {}
    const deadBySub: Record<string, number> = {}
    const activeBySub: Record<string, boolean> = {}

    for (const p of profiles) {
      const key = p.subId && knownSubIds.has(p.subId) ? p.subId : '__manual__'
      totalBySub[key] = (totalBySub[key] || 0) + 1
      if (p.id === activeProfileId) activeBySub[key] = true

      const pr = probeResults[p.id]
      const outcome = classifyProbeOutcome(p, pr)
      if (outcome === 'working') {
        workingBySub[key] = (workingBySub[key] || 0) + 1
      } else if (outcome === 'dead') {
        deadBySub[key] = (deadBySub[key] || 0) + 1
      } else if (outcome === 'timeout' || outcome === 'config_error') {
        inconclusiveBySub[key] = (inconclusiveBySub[key] || 0) + 1
      }
    }

    const filteredBySub: Record<string, Profile[]> = {}
    for (const p of filtered) {
      const key = p.subId && knownSubIds.has(p.subId) ? p.subId : '__manual__'
      if (!filteredBySub[key]) filteredBySub[key] = []
      filteredBySub[key].push(p)
    }

    const list: SubSection[] = subscriptions.map((s) => {
      const metaParts: string[] = []
      let expireText = ''
      if (s.expire && s.expire > 0) {
        const dt = new Date(s.expire * 1000)
        expireText = `до ${dt.toLocaleDateString('ru-RU')}`
      }
      if (s.updatedAt && s.updatedAt > 0) {
        try {
          const udt = new Date(s.updatedAt * 1000)
          metaParts.push(
            udt.toLocaleString('ru-RU', {
              day: '2-digit',
              month: '2-digit',
              year: 'numeric',
              hour: '2-digit',
              minute: '2-digit',
            }),
          )
        } catch {}
      }
      if (metaParts.length === 0 && s.url) {
        try {
          metaParts.push(new URL(s.url).host)
        } catch {}
      }
      let quotaBars: SubscriptionQuotaBar[] = Array.isArray(s.quotaBars) ? s.quotaBars.slice(0, 3) : []
      if (quotaBars.length === 0 && ((s.upload || 0) > 0 || (s.download || 0) > 0 || (s.total || 0) > 0)) {
        quotaBars = [
          {
            id: 'main',
            label: '',
            usedBytes: (s.upload || 0) + (s.download || 0),
            totalBytes: s.total || 0,
            unlimited: !s.total || s.total <= 0,
            kind: 'main',
          },
        ]
      }
      const working = workingBySub[s.id] || 0
      const inconclusive = inconclusiveBySub[s.id] || 0
      const dead = deadBySub[s.id] || 0
      return {
        id: s.id,
        rawSub: s,
        title: s.name || metaParts[0] || 'Подписка',
        subtitle: metaParts.join(' · '),
        expire: s.expire || 0,
        expireText,
        customIcon: s.customIcon || '',
        expiryFormat: s.expiryFormat || '',
        expiryLabel: s.expiryLabel || '',
        expiryWarnDays: s.expiryWarnDays || 0,
        updates: Array.isArray(s.updates) ? s.updates : [],
        updatesHash: s.updatesHash || '',
        updatesReadHash: s.updatesReadHash || '',
        updatesHidden: Boolean(s.updatesHidden),
        updatedAt: s.updatedAt || 0,
        description: (s.description || '').trim(),
        quickLinks: Array.isArray(s.quickLinks) ? s.quickLinks : [],
        quotaBars,
        pinned: Boolean(s.pinned),
        collapsed: Boolean(s.collapsed),
        orderIndex: s.orderIndex || 0,
        tags: Array.isArray(s.tags) ? s.tags : [],
        lockTspu: Boolean(s.lockTspu),
        lockTspuReason: (s.lockTspuReason || '').trim(),
        isManual: false,
        hideServerIp: Boolean(s.hideServerIp),
        hideServerIpReason: (s.hideServerIpReason || '').trim(),
        totalCount: totalBySub[s.id] || 0,
        workingCount: working,
        inconclusiveCount: inconclusive,
        deadCount: dead,
        checkedCount: working + inconclusive + dead,
        items: filteredBySub[s.id] || [],
        hasActive: Boolean(activeBySub[s.id]),
      }
    })

    if ((totalBySub['__manual__'] || 0) > 0) {
      const working = workingBySub['__manual__'] || 0
      const inconclusive = inconclusiveBySub['__manual__'] || 0
      const dead = deadBySub['__manual__'] || 0
      list.push({
        id: '__manual__',
        title: 'Отдельные ключи',
        subtitle: 'Добавлены вручную',
        expire: 0,
        expireText: '',
        customIcon: '',
        expiryFormat: 'hidden',
        expiryLabel: '',
        expiryWarnDays: 0,
        updates: [],
        updatesHash: '',
        updatesReadHash: '',
        updatesHidden: false,
        updatedAt: 0,
        description: '',
        quickLinks: [],
        quotaBars: [],
        pinned: Boolean(manualPinned),
        collapsed: Boolean(manualCollapsed),
        orderIndex: 99999,
        tags: [],
        lockTspu: false,
        lockTspuReason: '',
        isManual: true,
        hideServerIp: false,
        hideServerIpReason: '',
        totalCount: totalBySub['__manual__'] || 0,
        workingCount: working,
        inconclusiveCount: inconclusive,
        deadCount: dead,
        checkedCount: working + inconclusive + dead,
        items: filteredBySub['__manual__'] || [],
        hasActive: Boolean(activeBySub['__manual__']),
      })
    }

    list.sort((a, b) => {
      const pinDiff = Number(b.pinned) - Number(a.pinned)
      if (pinDiff !== 0) return pinDiff
      return (a.orderIndex || 0) - (b.orderIndex || 0)
    })
    return list
  }, [subscriptions, profiles, filtered, probeResults, activeProfileId, manualPinned, manualCollapsed])

  const visibleSections = useMemo(() => {
    if (effectiveSub === 'ALL') return sections
    const match = sections.filter((s) => s.id === effectiveSub)
    return match.length > 0 ? match : sections
  }, [sections, effectiveSub])

  const flatVisibleProfiles = useMemo(() => {
    const out: Profile[] = []
    for (const sec of visibleSections) {
      const forceOpenBySearch = searchQuery.trim().length > 0 && sec.items.length > 0
      if (!sec.collapsed || forceOpenBySearch) {
        out.push(...sec.items)
      }
    }
    return out
  }, [visibleSections, searchQuery])

  const allCollapsed = useMemo(
    () => sections.length > 0 && sections.every((s) => s.collapsed),
    [sections],
  )

  const hasActiveFilter = Boolean(searchQuery.trim() || effectiveProtocol !== 'ALL' || effectiveTag !== 'ALL' || effectiveSub !== 'ALL')

  const resetAllFilters = () => {
    setSearchQuery('')
    onFilterChange('ALL')
    setTagFilter('ALL')
    setSubFilter('ALL')
  }

  const handlePasteClipboard = async () => {
    setClipErr('')
    try {
      const text = await navigator.clipboard.readText()
      if (!text || !text.trim()) {
        setClipErr('Буфер обмена пуст. Скопируйте ссылку подписки или ключ VPN.')
        return
      }
      const ok = await onImport(text)
      if (ok) {
        setShowAdd(false)
        setDraft('')
      }
    } catch {
      setShowAdd(true)
      setClipErr('Нажмите Ctrl+V в поле ниже и нажмите «Импорт».')
    }
  }

  const handlePasteAndConnect = async () => {
    setClipErr('')
    const runner = onImportAndConnect || onImport
    if (draft.trim()) {
      const ok = await runner(draft.trim())
      if (ok) {
        setDraft('')
        setShowAdd(false)
      }
      return
    }
    try {
      const text = await navigator.clipboard.readText()
      if (!text || !text.trim()) {
        setClipErr('Буфер обмена пуст. Вставьте ссылку подписки или ключ VPN в поле ниже.')
        return
      }
      const ok = await runner(text)
      if (ok) {
        setDraft('')
        setShowAdd(false)
      }
    } catch {
      setShowAdd(true)
      setClipErr('Нажмите Ctrl+V в поле ниже и нажмите «Подключить».')
    }
  }

  const handleAdd = async () => {
    if (!draft.trim()) return
    setClipErr('')
    const ok = await onImport(draft)
    if (ok) {
      setDraft('')
      setShowAdd(false)
    }
  }

  const isMaxAnon = privacyMode === 'maximum'

  const maxAnonChecks = useMemo(() => {
    const out: Record<string, ReturnType<typeof evaluateProfileForMaxAnonymity>> = {}
    for (const p of profiles) {
      out[p.id] = evaluateProfileForMaxAnonymity(p)
    }
    return out
  }, [profiles])

  const blockedAnonCount = useMemo(() => {
    if (!isMaxAnon) return 0
    let count = 0
    for (const p of profiles) {
      if (maxAnonChecks[p.id] && !maxAnonChecks[p.id].allowed) count++
    }
    return count
  }, [isMaxAnon, profiles, maxAnonChecks])

  const getProfileSub = (p: Profile): Subscription | undefined => {
    if (!p.subId) return undefined
    return subscriptions.find((s) => s.id === p.subId)
  }

  const isProfileIPLockedByOwner = (p: Profile): boolean => {
    const sub = getProfileSub(p)
    return Boolean(sub?.hideServerIp)
  }

  const isProfileExportLockedByOwner = (p: Profile): boolean => {
    const sub = getProfileSub(p)
    return Boolean(sub?.hideServerIp || sub?.ownerPolicy?.lockExport)
  }

  const isProfileCustomizationLockedByOwner = (p: Profile): boolean => {
    const sub = getProfileSub(p)
    return Boolean(sub?.ownerPolicy?.lockCustomization)
  }

  const getProfileProtocolBlockReason = (p: Profile): string => {
    const sub = getProfileSub(p)
    const allowed = sub?.ownerPolicy?.allowedProtocols
    if (!allowed || allowed.length === 0) return ''
    const proto = (p.protocol || '').toLowerCase()
    if (allowed.some((x) => x.toLowerCase() === proto)) return ''
    const owner = getSubOwnerLabel(sub)
    return (
      sub?.ownerPolicy?.allowedProtocolsReason ||
      `Владелец ключа «${owner}» разрешил только протоколы: ${allowed.map((x) => x.toUpperCase()).join(', ')}`
    )
  }

  // Build ContextMenu items for a Server Row (V4.3)
  const openServerContextMenu = (x: number, y: number, p: Profile, displayName: string) => {
    const sub = getProfileSub(p)
    const ownerLabel = getSubOwnerLabel(sub)
    const ownerLockedExport = isProfileExportLockedByOwner(p)
    const ownerLockedCustom = isProfileCustomizationLockedByOwner(p)
    const anonCheck = isMaxAnon ? maxAnonChecks[p.id] : undefined
    const protoBlock = getProfileProtocolBlockReason(p)
    const connectBlocked = Boolean((anonCheck && !anonCheck.allowed) || protoBlock)
    const items: ContextMenuItem[] = [
      {
        id: 'connect',
        label: connectBlocked
          ? anonCheck && !anonCheck.allowed
            ? 'Недоступно (Макс. анонимность)'
            : `Запрещено владельцем «${ownerLabel}»`
          : 'Подключиться',
        icon: connectBlocked ? (
          <Lock className="w-3.5 h-3.5 text-[#F59E0B]" strokeWidth={1.6} />
        ) : (
          <Play className="w-3.5 h-3.5 text-[#22C55E]" strokeWidth={1.6} />
        ),
        shortcut: connectBlocked ? undefined : 'Enter',
        disabled: connectBlocked,
        onSelect: () => {
          if (onConnectProfile) onConnectProfile(p.id)
          else onSelect(p.id)
        },
      },
      {
        id: 'probe',
        label: 'Пинговать (Full probe)',
        icon: <Activity className="w-3.5 h-3.5 text-[#00FFFF]" strokeWidth={1.6} />,
        onSelect: () => onOpenProbeDetails(p),
      },
      { id: 'sep-1', separator: true },
      {
        id: 'copy-uri',
        label: ownerLockedExport ? `Копировать конфиг (запрет «${ownerLabel}»)` : 'Копировать конфиг',
        icon: ownerLockedExport ? <Lock className="w-3.5 h-3.5 text-[#F59E0B]" strokeWidth={1.6} /> : <Copy className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        shortcut: ownerLockedExport ? undefined : 'Ctrl+C',
        disabled: ownerLockedExport || !p.rawUri,
        onSelect: () => void copyWithToast(p.rawUri || `${p.protocol}://${p.address}:${p.port}`, 'конфиг'),
      },
      {
        id: 'show-qr',
        label: ownerLockedExport ? `QR-код (запрет «${ownerLabel}»)` : 'Показать QR-код',
        icon: ownerLockedExport ? <Lock className="w-3.5 h-3.5 text-[#F59E0B]" strokeWidth={1.6} /> : <QrCode className="w-3.5 h-3.5 text-[#00FFFF]" strokeWidth={1.6} />,
        disabled: ownerLockedExport || !p.rawUri,
        onSelect: () => setQrState({ open: true, mode: 'show', profile: p }),
      },
      {
        id: 'edit-raw-json',
        label: ownerLockedExport ? `JSON (запрет «${ownerLabel}»)` : 'Редактировать JSON',
        icon: ownerLockedExport ? <Lock className="w-3.5 h-3.5 text-[#F59E0B]" strokeWidth={1.6} /> : <Code2 className="w-3.5 h-3.5 text-[#00FFAA]" strokeWidth={1.6} />,
        disabled: ownerLockedExport,
        onSelect: () => setRawJsonTarget(p),
      },
      {
        id: 'copy-name',
        label: 'Копировать имя',
        icon: <Copy className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onSelect: () => void copyWithToast(displayName, 'имя'),
      },
      { id: 'sep-2', separator: true },
      {
        id: 'icon',
        label: ownerLockedCustom ? `Иконка (запрет «${ownerLabel}»)` : 'Установить иконку',
        icon: ownerLockedCustom ? <Lock className="w-3.5 h-3.5 text-[#F59E0B]" strokeWidth={1.6} /> : <ImagePlus className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        disabled: ownerLockedCustom,
        onSelect: () => onOpenIconPicker(p),
      },
      {
        id: 'rename',
        label: ownerLockedCustom ? `Переименовать (запрет «${ownerLabel}»)` : 'Переименовать',
        icon: ownerLockedCustom ? <Lock className="w-3.5 h-3.5 text-[#F59E0B]" strokeWidth={1.6} /> : <Edit3 className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        disabled: ownerLockedCustom,
        onSelect: () => {
          setRenamingId(p.id)
          setRenameDraft(displayName)
        },
      },
      ...(onOpenMetaEditor
        ? [
            {
              id: 'tag',
              label: ownerLockedCustom ? `Тег / группа (запрет «${ownerLabel}»)` : 'Добавить тег / группу',
              icon: ownerLockedCustom ? <Lock className="w-3.5 h-3.5 text-[#F59E0B]" strokeWidth={1.6} /> : <Tag className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
              disabled: ownerLockedCustom,
              onSelect: () => onOpenMetaEditor(p),
            },
          ]
        : []),
      {
        id: 'style',
        label: ownerLockedCustom ? `Оформление (запрет «${ownerLabel}»)` : 'Шрифт и разделитель',
        icon: ownerLockedCustom ? <Lock className="w-3.5 h-3.5 text-[#F59E0B]" strokeWidth={1.6} /> : <Palette className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        disabled: ownerLockedCustom,
        onSelect: () => onOpenStylePicker(p),
      },
      { id: 'sep-3', separator: true },
      {
        id: 'archive',
        label: 'В архив (7 дней)',
        icon: <Trash2 className="w-3.5 h-3.5" strokeWidth={1.6} />,
        danger: true,
        onSelect: () => onDelete(p.id),
      },
    ]
    setCtxMenu({ open: true, x, y, items })
  }

  // Build ContextMenu items for Subscription Group Header (V4.3)
  const openSubContextMenu = (x: number, y: number, sec: SubSection, isCollapsed: boolean) => {
    const items: ContextMenuItem[] = [
      ...(!sec.isManual && onRefreshSingleSub
        ? [
            {
              id: 'sub-refresh',
              label: 'Обновить подписку',
              icon: <RefreshCw className="w-3.5 h-3.5 text-[#00FFFF]" strokeWidth={1.6} />,
              onSelect: () => void onRefreshSingleSub(sec.id),
            },
          ]
        : []),
      ...(!sec.isManual && sec.rawSub && onOpenSubIconPicker
        ? [
            {
              id: 'sub-icon',
              label: 'Сменить иконку (PNG/SVG/флаг)',
              icon: <ImagePlus className="w-3.5 h-3.5 text-[#00FFFF]" strokeWidth={1.6} />,
              onSelect: () => onOpenSubIconPicker(sec.rawSub!),
            },
          ]
        : []),
      ...(!sec.isManual && onUpdateSubExpiryDisplay
        ? [
            {
              id: 'sub-expiry-cycle',
              label: 'Сменить вид срока действия',
              icon: <CalendarClock className="w-3.5 h-3.5 text-[#34D399]" strokeWidth={1.6} />,
              onSelect: () => {
                const cycle = ['date_days', 'days_only', 'countdown', 'date_only', 'hidden']
                const cur = sec.expiryFormat || appearance.expiryFormat || 'date_days'
                const nextFmt = cycle[(cycle.indexOf(cur) + 1) % cycle.length]
                void onUpdateSubExpiryDisplay(sec.id, nextFmt, sec.expiryLabel, sec.expiryWarnDays)
              },
            },
          ]
        : []),
      ...(!sec.isManual && onResetSubCustomizations
        ? [
            {
              id: 'sub-reset-custom',
              label: 'Вернуть всё как в ключе (сбросить имена/иконки)',
              icon: <RotateCcw className="w-3.5 h-3.5 text-[#F59E0B]" strokeWidth={1.6} />,
              onSelect: () => setConfirmResetSub({ id: sec.id, title: sec.title }),
            },
          ]
        : []),
      ...(onToggleSubPin
        ? [
            {
              id: 'sub-pin',
              label: sec.pinned ? 'Открепить' : 'Закрепить вверху',
              icon: sec.pinned ? <PinOff className="w-3.5 h-3.5" strokeWidth={1.6} /> : <Pin className="w-3.5 h-3.5" strokeWidth={1.6} />,
              onSelect: () => void onToggleSubPin(sec.id),
            },
          ]
        : []),
      ...(onToggleSubCollapse
        ? [
            {
              id: 'sub-collapse',
              label: isCollapsed ? 'Развернуть' : 'Свернуть',
              icon: isCollapsed ? <ChevronDown className="w-3.5 h-3.5" strokeWidth={1.6} /> : <ChevronUp className="w-3.5 h-3.5" strokeWidth={1.6} />,
              onSelect: () => void onToggleSubCollapse(sec.id),
            },
          ]
        : []),
      ...(onSetAllSubsCollapsed
        ? [
            {
              id: 'sub-collapse-all',
              label: allCollapsed ? 'Развернуть все' : 'Свернуть все',
              icon: <ChevronsDownUp className="w-3.5 h-3.5" strokeWidth={1.6} />,
              onSelect: () => void onSetAllSubsCollapsed(!allCollapsed),
            },
          ]
        : []),
      ...(!sec.isManual && onDeleteSubscription
        ? [
            { id: 'sep-sub', separator: true },
            {
              id: 'sub-delete',
              label: 'Удалить подписку',
              icon: <Trash2 className="w-3.5 h-3.5" strokeWidth={1.6} />,
              danger: true,
              onSelect: () => setConfirmDeleteSub({ id: sec.id, title: sec.title }),
            },
          ]
        : []),
    ]
    setCtxMenu({ open: true, x, y, items })
  }

  // Build ContextMenu for Empty List Area (V4.3)
  const openEmptyContextMenu = (x: number, y: number) => {
    setCtxMenu({
      open: true,
      x,
      y,
      items: [
        {
          id: 'add-sub',
          label: 'Добавить подписку / ключ',
          icon: <Plus className="w-3.5 h-3.5 text-[#00FFFF]" strokeWidth={1.6} />,
          onSelect: () => setShowAdd(true),
        },
        {
          id: 'paste-clip',
          label: 'Вставить из буфера',
          icon: <ClipboardPaste className="w-3.5 h-3.5 text-[#34D399]" strokeWidth={1.6} />,
          onSelect: () => void handlePasteClipboard(),
        },
      ],
    })
  }

  // Keyboard list navigation (V4.4: ArrowUp/ArrowDown, Enter to connect, Ctrl+C to copy URI)
  const handleListKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (e.defaultPrevented) return
    const targetEl = e.target as HTMLElement | null
    const tag = (targetEl?.tagName || '').toLowerCase()
    if (tag === 'input' || tag === 'textarea' || tag === 'select' || tag === 'button' || tag === 'a') return
    if (targetEl?.closest('button, a, select, input, textarea')) return
    if (flatVisibleProfiles.length === 0) return

    const curIdx = flatVisibleProfiles.findIndex((p) => p.id === activeProfileId)

    if (e.key === 'ArrowDown') {
      e.preventDefault()
      const next = flatVisibleProfiles[(curIdx + 1) % flatVisibleProfiles.length]
      if (next) {
        if (onHighlightOnly) onHighlightOnly(next.id)
        else onSelect(next.id)
      }
      return
    }
    if (e.key === 'ArrowUp') {
      e.preventDefault()
      const prev = flatVisibleProfiles[(curIdx - 1 + flatVisibleProfiles.length) % flatVisibleProfiles.length]
      if (prev) {
        if (onHighlightOnly) onHighlightOnly(prev.id)
        else onSelect(prev.id)
      }
      return
    }
    if (e.key === 'Enter' && curIdx >= 0) {
      e.preventDefault()
      const cur = flatVisibleProfiles[curIdx]
      if (onConnectProfile) onConnectProfile(cur.id)
      else onSelect(cur.id)
      return
    }
    if ((e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === 'c' && curIdx >= 0) {
      const selText = window.getSelection()?.toString()
      if (!selText) {
        e.preventDefault()
        const cur = flatVisibleProfiles[curIdx]
        if (isProfileIPLockedByOwner(cur) || isProfileExportLockedByOwner(cur)) {
          const ownerLabel = getSubOwnerLabel(getProfileSub(cur))
          pushToast({
            kind: 'warn',
            message: `Владелец ключа «${ownerLabel}» запретил копирование и экспорт конфига.`,
          })
          return
        }
        if (!cur.rawUri) {
          pushToast({ kind: 'info', message: 'Это JSON-профиль: используйте «Редактировать JSON» в меню (ПКМ).' })
          return
        }
        void copyWithToast(cur.rawUri, stripFlagEmojis(cur.name))
      }
    }
  }

  const commitInlineRename = async (p: Profile) => {
    setRenamingId(null)
    if (onQuickRename) {
      await onQuickRename(p, renameDraft)
    }
  }

  return (
    <section className="vt-srv-stage flex flex-col min-h-0 overflow-hidden vt-server-stage">
      {/* Happ/Incy-style Live + Cumulative Traffic Counter Strip (Pro mode) */}
      {showTrafficBar && <TrafficCounterBar connected={connected} />}

      {/* Top Toolbar Row 1: Primary Actions (clean single-line on desktop, graceful wrap on narrow windows) */}
      <div className="shrink-0 px-4 py-2 border-b border-white/[0.06] flex flex-wrap items-center justify-between gap-2 vt-shell min-h-[46px]">
        <div className="flex items-center gap-2 min-w-0 flex-nowrap shrink-0">
          <h2 className="text-[13px] font-semibold text-[#F8FAFC] whitespace-nowrap">Серверы</h2>
          <span className="px-1.5 py-0.5 rounded bg-[#151A22] border border-white/[0.08] text-[11px] font-mono text-[#B8C6D8] tabular-nums shrink-0">
            {filtered.length}
          </span>
          {expanded && onToggleHideServerIps && (
            <div className="inline-flex items-center gap-1 shrink-0">
              <Tooltip content={hideServerIps ? 'Показать IP локаций (для разрешенных ключей)' : 'Скрыть IP локаций'} side="bottom">
                <button
                  type="button"
                  aria-label={hideServerIps ? 'Показать IP локаций' : 'Скрыть IP локаций'}
                  onClick={() => void onToggleHideServerIps(!hideServerIps)}
                  className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-md border text-[10px] font-mono whitespace-nowrap transition-colors ${
                    hideServerIps
                      ? 'bg-[#141A24] border-[#00FFFF]/30 text-[#00FFFF]'
                      : 'bg-[#151A22] border-white/10 text-[#B8C6D8] hover:text-[#F8FAFC]'
                  }`}
                >
                  {hideServerIps ? <EyeOff className="w-3 h-3 shrink-0" strokeWidth={1.7} /> : <Eye className="w-3 h-3 shrink-0" strokeWidth={1.7} />}
                  <span className="hidden sm:inline">{hideServerIps ? 'IP скрыты' : 'IP видны'}</span>
                </button>
              </Tooltip>
              <InfoButton
                heading="Скрытие IP-адресов локаций"
                body={
                  'Защищает IP-адреса серверов на экране и скриншотах.\n' +
                  'Если владелец подписки запретил просмотр IP (заголовок hide-server-ip: 1), адреса этой подписки остаются скрыты всегда, и об этом честно сообщает значок замка.\n' +
                  'Для остальных ключей и подписок вы можете свободно включать и выключать показ IP.'
                }
                side="bottom"
              />
            </div>
          )}
          {expanded && subHealthText && (
            <Tooltip content={subHealthText} side="bottom">
              <span className="text-[11px] font-mono text-[#B8C6D8] truncate max-w-[180px]">· {subHealthText}</span>
            </Tooltip>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <Tooltip content="Вставить подписку или ключ VPN из буфера обмена" side="bottom">
            <TactileButton
              variant="accent"
              size="sm"
              loading={busyImport}
              className="whitespace-nowrap shrink-0"
              aria-label="Вставить подписку или ключ из буфера обмена"
              onClick={() => void handlePasteClipboard()}
              icon={<ClipboardPaste className="w-3.5 h-3.5 shrink-0" strokeWidth={1.6} />}
            >
              <span className="vt-srv-paste-lbl">{busyImport ? 'Загрузка...' : 'Из буфера'}</span>
            </TactileButton>
          </Tooltip>

          {expanded && (
            <Tooltip content="Сканировать QR-код с экрана или файла / зашифровать ссылку" side="bottom">
              <TactileButton
                variant="secondary"
                size="sm"
                aria-label="QR-код: сканирование и экспорт"
                onClick={() => setQrState({ open: true, mode: 'scan', profile: null })}
                className="px-2 shrink-0"
                icon={<QrCode className="w-3.5 h-3.5 text-[#00FFFF]" strokeWidth={1.6} />}
              />
            </Tooltip>
          )}

          {busyPing ? (
            <Tooltip content="Остановить текущую проверку задержек" side="bottom">
              <TactileButton
                variant="danger"
                size="sm"
                className="whitespace-nowrap shrink-0"
                aria-label="Отменить проверку пинга"
                onClick={() => void onCancelPing()}
                icon={<Square className="w-3 h-3 fill-current shrink-0" strokeWidth={1.6} />}
              >
                <span>Отмена</span>
              </TactileButton>
            </Tooltip>
          ) : (
            <>
              <div ref={pingMenuRef} className="relative inline-flex items-stretch shrink-0">
                <Tooltip
                  content={
                    profiles.length === 0
                      ? 'Недоступно: сначала добавьте хотя бы один сервер'
                      : `Запустить тест пинга всех локаций (режим: ${activePingShort})`
                  }
                  side="bottom"
                >
                  <span className="shrink-0">
                    <TactileButton
                      variant="secondary"
                      size="sm"
                      disabled={profiles.length === 0}
                      className={`whitespace-nowrap shrink-0 ${onPingWithMode ? 'rounded-r-none border-r-0' : ''}`}
                      aria-label="Тест пинга всех локаций"
                      onClick={() => void onPingAll()}
                      icon={<Gauge className="w-3.5 h-3.5 text-[#F59E0B] shrink-0" strokeWidth={1.8} />}
                    >
                      <span>Тест пинга</span>
                    </TactileButton>
                  </span>
                </Tooltip>
                {onPingWithMode && (
                  <Tooltip content="Быстрая смена типа проверки пинга (11 режимов клиентов)" side="bottom">
                    <button
                      type="button"
                      disabled={profiles.length === 0 || busyPing}
                      aria-label="Быстрый выбор типа проверки пинга"
                      aria-expanded={pingMenuOpen}
                      onClick={() => setPingMenuOpen((v) => !v)}
                      className="vt-btn vt-btn-secondary h-7 px-2 rounded-l-none rounded-r-lg border-l border-white/15 text-[10px] font-mono text-[var(--valtis-primary)] hover:text-white gap-1 shrink-0"
                    >
                      <span className="vt-srv-ping-short max-w-[78px] truncate">{activePingShort}</span>
                      <ChevronDown className={`w-3 h-3 transition-transform ${pingMenuOpen ? 'rotate-180' : ''}`} strokeWidth={1.9} />
                    </button>
                  </Tooltip>
                )}

                {pingMenuOpen &&
                  onPingWithMode &&
                  createPortal(
                    <div
                      ref={pingPopoverRef}
                      role="dialog"
                      aria-label="Выбор типа проверки пинга"
                      style={{
                        position: 'fixed',
                        top: pingMenuPos.top,
                        left: pingMenuPos.left,
                        width: pingMenuPos.width,
                        maxHeight: pingMenuPos.maxHeight,
                        zIndex: 9990,
                      }}
                      className="rounded-xl bg-[#0D1118]/98 border border-white/15 shadow-[0_20px_54px_rgba(0,0,0,0.88)] backdrop-blur-md flex flex-col overflow-hidden"
                    >
                      <div className="shrink-0 px-3 py-2 border-b border-white/[0.08] flex items-center justify-between gap-2">
                        <span className="text-[10px] font-mono uppercase tracking-wider text-[#B8C6D8]">
                          Режим теста пинга (11)
                        </span>
                        <span className="text-[10px] font-mono text-[#7C8BA1]">Клик выбирает · ▶ тест</span>
                      </div>

                      <div className="flex-1 min-h-0 overflow-y-auto p-1.5 space-y-0.5">
                        {PING_MODE_ITEMS.map((item) => {
                          const isSel = activePingMode === item.id
                          return (
                            <div
                              key={item.id}
                              className={`rounded-lg transition-colors flex items-center gap-1 pr-1 ${
                                isSel
                                  ? 'bg-[rgb(var(--valtis-primary-rgb)/0.15)] border border-[rgb(var(--valtis-primary-rgb)/0.45)]'
                                  : 'hover:bg-white/[0.06] border border-transparent'
                              }`}
                            >
                              <button
                                type="button"
                                onClick={() => {
                                  if (onSelectPingModeOnly) {
                                    void onSelectPingModeOnly(item.id)
                                  } else {
                                    setPingMenuOpen(false)
                                    void onPingWithMode(item.id)
                                  }
                                }}
                                className="flex-1 min-w-0 text-left px-2.5 py-1.5 flex items-start justify-between gap-2"
                              >
                                <div className="min-w-0">
                                  <div className={`text-[11px] font-mono truncate ${isSel ? 'text-[var(--valtis-primary)] font-semibold' : 'text-[#F1F5F9]'}`}>
                                    {item.label}
                                  </div>
                                  <div className="text-[10px] text-[#94A3B8] truncate">{item.hint}</div>
                                </div>
                                {isSel && <Check className="w-3.5 h-3.5 text-[var(--valtis-primary)] shrink-0 mt-0.5" strokeWidth={2.2} />}
                              </button>
                              <button
                                type="button"
                                disabled={profiles.length === 0 || busyPing}
                                aria-label={`Запустить тест: ${item.short}`}
                                onClick={() => {
                                  setPingMenuOpen(false)
                                  void onPingWithMode(item.id)
                                }}
                                className="w-6 h-6 rounded-md flex items-center justify-center text-[#94A3B8] hover:text-[var(--valtis-primary)] hover:bg-white/[0.08] disabled:opacity-35 shrink-0 transition-colors"
                              >
                                <Play className="w-3 h-3 fill-current" strokeWidth={1.8} />
                              </button>
                            </div>
                          )
                        })}
                      </div>

                      {(onPingDisplayStyleChange || onPingLoadModeChange || onRunAvailabilityOnce || onOpenSettingsTab) && (
                        <div className="shrink-0 p-2.5 border-t border-white/[0.08] bg-[#0A0D13] space-y-2">
                          {(onPingDisplayStyleChange || onPingLoadModeChange) && (
                            <div className="grid grid-cols-2 gap-1.5">
                              {onPingDisplayStyleChange && (
                                <label className="space-y-0.5 min-w-0">
                                  <span className="block text-[9px] font-mono uppercase tracking-wider text-[#7C8BA1]">Вид отклика</span>
                                  <select
                                    aria-label="Вид отображения отклика пинга"
                                    value={pingDisplayStyle}
                                    onChange={(e) => onPingDisplayStyleChange(e.target.value)}
                                    className="w-full h-7 px-1.5 rounded-md bg-[#141922] border border-white/10 text-[10px] font-mono text-[#CBD5E1] focus:outline-none focus:border-[#00FFFF]"
                                  >
                                    {PING_DISPLAY_STYLE_OPTIONS.map((opt) => (
                                      <option key={opt.id} value={opt.id}>
                                        {opt.shortLabel}
                                      </option>
                                    ))}
                                  </select>
                                </label>
                              )}
                              {onPingLoadModeChange && (
                                <label className="space-y-0.5 min-w-0">
                                  <span className="block text-[9px] font-mono uppercase tracking-wider text-[#7C8BA1]">Нагрузка</span>
                                  <select
                                    aria-label="Режим нагрузки теста пинга"
                                    value={activePingLoadMode}
                                    onChange={(e) => void onPingLoadModeChange(e.target.value)}
                                    className="w-full h-7 px-1.5 rounded-md bg-[#141922] border border-white/10 text-[10px] font-mono text-[#CBD5E1] focus:outline-none focus:border-[#00FFFF]"
                                  >
                                    <option value="default">По умолчанию</option>
                                    <option value="blocks">Блоками (мягко)</option>
                                    <option value="medium">Средний</option>
                                    <option value="all_at_once">Все сразу</option>
                                  </select>
                                </label>
                              )}
                            </div>
                          )}

                          <div className="flex items-center justify-between gap-1.5 pt-0.5">
                            {onRunAvailabilityOnce && (
                              <button
                                type="button"
                                disabled={profiles.length === 0 || busyPing}
                                onClick={() => {
                                  setPingMenuOpen(false)
                                  void onRunAvailabilityOnce()
                                }}
                                className="inline-flex items-center gap-1 px-2 py-1 rounded-md bg-[#22C55E]/12 hover:bg-[#22C55E]/20 border border-[#22C55E]/35 text-[10px] font-mono text-[#4ADE80] disabled:opacity-40 transition-colors"
                              >
                                <Check className="w-3 h-3 shrink-0" strokeWidth={2} />
                                <span>Доступность (3.5с)</span>
                              </button>
                            )}
                            {onOpenSettingsTab && (
                              <button
                                type="button"
                                onClick={() => {
                                  setPingMenuOpen(false)
                                  onOpenSettingsTab('ping')
                                }}
                                className="inline-flex items-center gap-1 px-2 py-1 rounded-md bg-white/[0.05] hover:bg-white/[0.1] border border-white/10 text-[10px] font-mono text-[#CBD5E1] hover:text-white ml-auto transition-colors"
                              >
                                <span>Настройки пинга</span>
                                <ChevronRight className="w-3 h-3 shrink-0" strokeWidth={1.8} />
                              </button>
                            )}
                          </div>
                        </div>
                      )}
                    </div>,
                    document.body,
                  )}
              </div>

              {expanded && (onRunAvailabilityOnce || onPingWithMode) && (
                <Tooltip
                  content={
                    profiles.length === 0
                      ? 'Недоступно: список серверов пуст'
                      : 'Быстрая проверка доступности (работает / не работает, 3.5с с резервом, не затирает пинг)'
                  }
                  side="bottom"
                >
                  <span className="shrink-0">
                    <TactileButton
                      variant="secondary"
                      size="sm"
                      disabled={profiles.length === 0}
                      className="whitespace-nowrap shrink-0"
                      aria-label="Проверить доступность локаций"
                      onClick={() => void (onRunAvailabilityOnce ? onRunAvailabilityOnce() : onPingWithMode?.('availability_only'))}
                      icon={<Check className="w-3.5 h-3.5 text-[#22C55E] shrink-0" strokeWidth={1.8} />}
                    >
                      <span className="hidden lg:inline">Доступность</span>
                    </TactileButton>
                  </span>
                </Tooltip>
              )}

              {expanded && (
                <Tooltip
                  content={
                    profiles.length === 0
                      ? 'Недоступно: список серверов пуст'
                      : 'Сбросить сетевой кэш пинга и заново проверить все локации (история сохраняется)'
                  }
                  side="bottom"
                >
                  <span className="shrink-0">
                    <TactileButton
                      variant="secondary"
                      size="sm"
                      disabled={profiles.length === 0}
                      aria-label="Force refresh пинга"
                      onClick={() => void onForceRefreshPing()}
                      className="px-2 shrink-0"
                      icon={<RotateCcw className="w-3.5 h-3.5 text-[#B8C6D8]" strokeWidth={1.6} />}
                    />
                  </span>
                </Tooltip>
              )}
            </>
          )}

          <Tooltip content="Обновить все подписки" shortcut="Ctrl+R" side="bottom">
            <TactileButton
              variant="secondary"
              size="sm"
              disabled={busyImport}
              aria-label="Обновить подписки"
              onClick={() => void onRefresh()}
              className="whitespace-nowrap shrink-0"
              icon={
                <RefreshCw
                  className={`w-3.5 h-3.5 shrink-0 ${busyImport ? 'animate-spin text-valtis-cyan' : 'text-[#B8C6D8]'}`}
                  strokeWidth={1.6}
                />
              }
            >
              {!expanded && <span className="vt-srv-refresh-lbl">Обновить</span>}
            </TactileButton>
          </Tooltip>

          <Tooltip content="Добавить подписку или ключ вручную" side="bottom">
            <TactileButton
              variant={showAdd ? 'primary' : 'secondary'}
              size="sm"
              className="whitespace-nowrap shrink-0"
              aria-label="Добавить ключ или подписку"
              onClick={() => setShowAdd((v) => !v)}
              icon={<Plus className="w-3.5 h-3.5 shrink-0" strokeWidth={1.75} />}
            >
              <span>Ключ</span>
            </TactileButton>
          </Tooltip>
        </div>
      </div>

      {/* Top Toolbar Row 2: Dedicated Compact Ping Quick Chips / Display Style / Load Strip (Pro mode only) */}
      {expanded && (onPingWithMode || onPingDisplayStyleChange || onPingLoadModeChange) && (
        <div className="shrink-0 px-4 py-1.5 border-b border-white/[0.08] vt-shell flex flex-wrap items-center gap-x-3 gap-y-1.5">
          {onPingWithMode && (
            <div className="inline-flex items-center gap-1.5 min-w-0 flex-wrap">
              <span className="text-[10px] font-mono text-[#94A3B8] shrink-0">Быстрый пинг:</span>
              <div className="inline-flex items-center gap-1 flex-wrap">
                {[
                  { id: 'clash_unified', label: 'Clash #2' },
                  { id: 'smart_universal', label: 'Smart 2.0' },
                  { id: 'happ_proxy', label: 'Happ' },
                  { id: 'custom_cloudflare', label: 'Свой URL' },
                ].map((q) => (
                  <button
                    key={q.id}
                    type="button"
                    disabled={busyPing || profiles.length === 0}
                    onClick={() => void onPingWithMode(q.id)}
                    className={`px-1.5 py-0.5 rounded font-mono text-[10px] border transition-colors disabled:opacity-40 ${
                      activePingMode === q.id
                        ? 'bg-[rgb(var(--valtis-primary-rgb)/0.16)] border-[rgb(var(--valtis-primary-rgb)/0.55)] text-[var(--valtis-primary)]'
                        : 'bg-white/[0.04] border-white/10 text-[#94A3B8] hover:text-white'
                    }`}
                  >
                    {q.label}
                  </button>
                ))}
              </div>
              <InfoButton
                heading="Методы теста пинга (Clash #2, VALTIS Smart 2.0, Happ, Karing, Custom URL)"
                body={
                  '• Топ #2 Clash Unified (по умолчанию): 2-й keep-alive запрос с проверкой повторного использования сокета (честная рабочая HTTP-задержка без шума 1-го пакета) + резерв Google 204.\n' +
                  '• Топ #1 VALTIS Smart 2.0: переработанный 2-фазный прогретый замер (Warm Keep-Alive) + цепочка Владелец/Свой -> CF 204 -> Google 204.\n' +
                  '• Топ #3 Happ Via Proxy: полный холодный запрос (connect + HTTP 204) с резервом на Google.\n' +
                  '• Топ #4 Karing / CF 204: строгий URLTest до Cloudflare 204.\n' +
                  '• Топ #5 v2rayN Google 204: строгий Real Delay до gstatic 204.\n' +
                  '• Свой URL / Worker: строгая проверка вашего HTTPS URL без тихой подмены на Cloudflare, с кнопкой «Проверить URL» и точным HTTP-кодом.\n' +
                  '• Доступность (3.5с): быстрая проверка «работает / не отвечает» с резервом, не затирает рабочий пинг.\n' +
                  '• Handshake / TCP порт: прямой тест до VPS без проверки выхода в интернет.'
                }
                side="bottom"
              />
            </div>
          )}

          {onPingDisplayStyleChange && (
            <div className="inline-flex items-center gap-1.5 min-w-0">
              <span className="text-[10px] font-mono text-[#64748B] shrink-0">Вид:</span>
              <Tooltip
                content="Вид отображения отклика пинга в списке (меняется мгновенно без перепроверки)"
                side="bottom"
              >
                <select
                  aria-label="Вид отображения отклика пинга"
                  value={pingDisplayStyle}
                  onChange={(e) => onPingDisplayStyleChange(e.target.value)}
                  className="h-7 px-2 rounded-lg bg-[#141922] border border-white/[0.08] text-[11px] font-mono text-[#CBD5E1] hover:text-[#EDEDED] focus:outline-none focus:border-[#00FFFF] max-w-[155px]"
                >
                  {PING_DISPLAY_STYLE_OPTIONS.map((opt) => (
                    <option key={opt.id} value={opt.id}>
                      {opt.shortLabel}
                    </option>
                  ))}
                </select>
              </Tooltip>
            </div>
          )}

          {onPingLoadModeChange && (
            <div className="inline-flex items-center gap-1.5 min-w-0">
              <span className="text-[10px] font-mono text-[#64748B] shrink-0">Нагрузка:</span>
              <Tooltip
                content="Режим нагрузки при пинге: По умолчанию (баланс), Блоками (щадящий без лагов), Средний (ровный), Все сразу (максимум скорости)"
                side="bottom"
              >
                <select
                  aria-label="Режим нагрузки теста пинга"
                  value={activePingLoadMode}
                  onChange={(e) => void onPingLoadModeChange(e.target.value)}
                  className="h-7 px-2 rounded-lg bg-[#141922] border border-white/[0.08] text-[11px] font-mono text-[#94A3B8] hover:text-[#EDEDED] focus:outline-none focus:border-[#00FFFF] max-w-[150px]"
                >
                  <option value="default">По умолчанию</option>
                  <option value="blocks">Блоками (без лагов)</option>
                  <option value="medium">Средний</option>
                  <option value="all_at_once">Все сразу (быстро)</option>
                </select>
              </Tooltip>
            </div>
          )}
        </div>
      )}

      {/* Search + Compact Protocol & Tag Filter Bar */}
      <div className="shrink-0 px-4 py-2 border-b border-white/[0.08] vt-shell space-y-2">
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative flex-1 min-w-[180px]">
            <Search className="w-3.5 h-3.5 text-[#B8C6D8] absolute left-2.5 top-2" strokeWidth={1.6} />
            <input
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder={expanded ? 'Поиск по имени, IP, тегу или группе...' : 'Поиск локаций...'}
              aria-label="Поиск локаций"
              className="vt-input w-full pl-8 pr-3 py-1.5 text-xs placeholder-[#94A3B8]"
            />
          </div>

          {!expanded && hiddenByPingFilterCount > 0 && (
            <button
              type="button"
              onClick={() => setRevealHiddenByPing((v) => !v)}
              className={`inline-flex items-center gap-1 px-2 py-1 rounded-md text-[10px] font-mono border transition-colors shrink-0 ${
                revealHiddenByPing
                  ? 'bg-[#00FFFF]/15 border-[#00FFFF]/40 text-[#00FFFF]'
                  : 'bg-[#F59E0B]/10 border-[#F59E0B]/35 text-[#FBBF24] hover:bg-[#F59E0B]/20'
              }`}
            >
              <span>{revealHiddenByPing ? `Скрыть (${hiddenByPingFilterCount})` : `Скрыто: ${hiddenByPingFilterCount}`}</span>
            </button>
          )}

          {expanded && (
            <div className="flex items-center gap-1 flex-wrap">
              {tagFilter !== 'ALL' && (
                <button
                  type="button"
                  onClick={() => setTagFilter('ALL')}
                  className="inline-flex items-center gap-1 px-2 py-1 text-[11px] font-mono rounded-md border border-white/15 bg-white/[0.06] text-[#CBD5E1] hover:text-white transition-colors"
                >
                  Все теги
                </button>
              )}
              {tagChips.map((chip) => {
                const active = tagFilter === chip.tag
                return (
                  <Tooltip key={chip.tag} content={chip.tooltip}>
                    <button
                      type="button"
                      onClick={() => setTagFilter(active ? 'ALL' : chip.tag)}
                      className={`inline-flex items-center gap-1 px-2 py-1 text-[11px] font-mono rounded-md border transition-colors ${tagToneClasses(chip.tone, active)}`}
                    >
                      <span>#{chip.tag}</span>
                      <span className={`text-[10px] tabular-nums ${active ? 'opacity-90' : 'opacity-60'}`}>
                        {chip.count}
                      </span>
                    </button>
                  </Tooltip>
                )
              })}

              {deletedList.length > 0 && onRestoreDeleted && (
                <Tooltip content="Показать удаленные локации (доступно восстановление в течение 7 дней)">
                  <button
                    type="button"
                    onClick={() => setShowRestore((v) => !v)}
                    className="vt-btn px-2 py-1 rounded-md bg-[#F59E0B]/10 border border-[#F59E0B]/35 text-[#FBBF24] text-[11px] font-mono hover:bg-[#F59E0B]/15"
                  >
                    <History className="w-3 h-3" strokeWidth={1.6} />
                    <span>Архив ({deletedList.length})</span>
                  </button>
                </Tooltip>
              )}
            </div>
          )}
        </div>

        {/* Customizable Protocol & Transport filter chips (Pro mode only) */}
        {expanded && (
          <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-1">
            {protocolFilterChips.map((f) => {
              if (f.hidden && protocolFilter !== f.id) return null
              const cnt = protoCounts[f.id] || 0
              if (f.id !== 'ALL' && cnt === 0 && protocolFilter !== f.id) return null
              return (
                <button
                  key={f.id}
                  type="button"
                  onClick={() => onFilterChange(f.id)}
                  className={`px-2 py-0.5 rounded text-[11px] font-mono transition-colors ${
                    protocolFilter === f.id
                      ? 'bg-[#1E1E1E] text-[#00FFFF] border border-[#00FFFF]/40'
                      : 'text-[#8A8A8A] hover:text-[#EDEDED] border border-transparent hover:bg-[#141414]'
                  }`}
                >
                  {f.label}
                  {cnt > 0 && f.id !== 'ALL' ? ` ${cnt}` : ''}
                </button>
              )
            })}
            <Tooltip content="Настроить фильтры протоколов и транспортов (порядок, скрыть, переименовать, добавить)">
              <button
                type="button"
                aria-label="Настроить фильтры протоколов"
                onClick={() => setShowFilterEditor((v) => !v)}
                className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] font-mono transition-colors ${
                  showFilterEditor
                    ? 'bg-[#00FFFF]/15 text-[#00FFFF] border border-[#00FFFF]/40'
                    : 'text-[#64748B] hover:text-[#EDEDED] border border-transparent hover:bg-[#141414]'
                }`}
              >
                <SlidersHorizontal className="w-3 h-3" strokeWidth={1.6} />
                <span className="hidden sm:inline">Фильтры</span>
              </button>
            </Tooltip>
          </div>

          {sections.length > 0 && (
            <div className="flex items-center gap-1.5">
              {hiddenByPingFilterCount > 0 && (
                <button
                  type="button"
                  onClick={() => setRevealHiddenByPing((v) => !v)}
                  className={`inline-flex items-center gap-1 px-2 py-0.5 rounded text-[10px] font-mono border transition-colors ${
                    revealHiddenByPing
                      ? 'bg-[#00FFFF]/15 border-[#00FFFF]/40 text-[#00FFFF]'
                      : 'bg-[#F59E0B]/10 border-[#F59E0B]/35 text-[#FBBF24] hover:bg-[#F59E0B]/20'
                  }`}
                >
                  <span>
                    {revealHiddenByPing
                      ? `Показаны скрытые (${hiddenByPingFilterCount}) · скрыть`
                      : `Скрыто фильтром: ${hiddenByPingFilterCount} (показать)`}
                  </span>
                </button>
              )}
              {sections.length > 1 && (
                <div className="flex items-center gap-1">
                  <button
                    type="button"
                    onClick={() => setSubFilter('ALL')}
                    className={`px-2 py-0.5 rounded text-[10px] font-mono ${
                      subFilter === 'ALL'
                        ? 'bg-[#1E1E1E] text-[#EDEDED] border border-[#262626]'
                        : 'text-[#5A5A5A] hover:text-[#EDEDED]'
                    }`}
                  >
                    Все ({sections.length})
                  </button>
                  {sections.map((sec) => (
                    <button
                      key={sec.id}
                      type="button"
                      onClick={() => setSubFilter(subFilter === sec.id ? 'ALL' : sec.id)}
                      className={`inline-flex items-center gap-1 px-2 py-0.5 rounded text-[10px] font-mono max-w-[140px] ${
                        subFilter === sec.id
                          ? 'bg-[#1E1E1E] text-[#00FFFF] border border-[#00FFFF]/40'
                          : 'text-[#8A8A8A] hover:text-[#EDEDED]'
                      }`}
                    >
                      {sec.pinned && <Pin className="w-2.5 h-2.5 shrink-0" strokeWidth={1.5} />}
                      <span className="truncate">{sec.title}</span>
                    </button>
                  ))}
                </div>
              )}

              {onSetAllSubsCollapsed && (
                <Tooltip content={allCollapsed ? 'Развернуть все подписки' : 'Свернуть все подписки'} side="bottom">
                  <button
                    type="button"
                    aria-label={allCollapsed ? 'Развернуть все подписки' : 'Свернуть все подписки'}
                    onClick={() => void onSetAllSubsCollapsed(!allCollapsed)}
                    className="inline-flex items-center gap-1 px-2 py-0.5 rounded text-[10px] text-[#8A8A8A] hover:text-[#EDEDED] hover:bg-[#141414] border border-transparent hover:border-[#262626] transition-colors"
                  >
                    {allCollapsed ? (
                      <>
                        <ChevronsUpDown className="w-3 h-3" strokeWidth={1.5} />
                        <span>Развернуть</span>
                      </>
                    ) : (
                      <>
                        <ChevronsDownUp className="w-3 h-3" strokeWidth={1.5} />
                        <span>Свернуть</span>
                      </>
                    )}
                  </button>
                </Tooltip>
              )}
            </div>
          )}
          </div>
        )}
      </div>

      {/* Customizable Protocol & Transport Filter Editor Panel (Pro mode only) */}
      {expanded && showFilterEditor && (
        <div className="shrink-0 px-4 py-2.5 border-b border-[#262626] bg-[#11151E] space-y-2.5 text-xs">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="text-[11px] font-semibold text-[#F8FAFC]">
              Настройка фильтров протоколов и транспортов (порядок, переименование, скрыть/удалить)
            </div>
            <div className="flex items-center gap-1.5">
              <button
                type="button"
                onClick={() => {
                  void updateAppearance({ protocolFilters: DEFAULT_PROTOCOL_FILTERS })
                  onFilterChange('ALL')
                }}
                className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-white/[0.06] hover:bg-white/[0.12] border border-white/10 text-[10px] font-mono text-[#CBD5E1]"
              >
                <RotateCcw className="w-3 h-3" strokeWidth={1.6} />
                <span>По умолчанию</span>
              </button>
              <button
                type="button"
                aria-label="Закрыть редактор фильтров"
                onClick={() => setShowFilterEditor(false)}
                className="p-1 rounded text-[#94A3B8] hover:text-white hover:bg-white/10"
              >
                <X className="w-3.5 h-3.5" strokeWidth={1.7} />
              </button>
            </div>
          </div>

          <div className="flex flex-wrap gap-1.5 max-h-36 overflow-y-auto">
            {protocolFilterChips.map((chip, idx) => {
              const isAll = chip.id === 'ALL'
              const moveChip = (delta: number) => {
                const target = idx + delta
                if (target <= 0 || target >= protocolFilterChips.length) return
                const next = [...protocolFilterChips]
                const [item] = next.splice(idx, 1)
                next.splice(target, 0, item)
                void updateAppearance({ protocolFilters: next })
              }
              return (
                <div
                  key={chip.id}
                  className={`inline-flex items-center gap-1 px-2 py-1 rounded-lg border text-[10px] font-mono ${
                    chip.hidden
                      ? 'bg-[#0A0D12] border-white/[0.05] text-[#64748B] opacity-60'
                      : 'bg-[#161C27] border-white/15 text-[#E2E8F0]'
                  }`}
                >
                  {!isAll && (
                    <button
                      type="button"
                      disabled={idx <= 1}
                      onClick={() => moveChip(-1)}
                      className="text-[#94A3B8] hover:text-white disabled:opacity-25"
                    >
                      <ArrowUp className="w-2.5 h-2.5" />
                    </button>
                  )}
                  {!isAll && (
                    <button
                      type="button"
                      disabled={idx >= protocolFilterChips.length - 1}
                      onClick={() => moveChip(1)}
                      className="text-[#94A3B8] hover:text-white disabled:opacity-25"
                    >
                      <ArrowDown className="w-2.5 h-2.5" />
                    </button>
                  )}
                  <input
                    type="text"
                    maxLength={20}
                    disabled={isAll}
                    defaultValue={chip.label}
                    key={`${chip.id}:${chip.label}`}
                    onBlur={(e) => {
                      const clean = e.target.value.trim()
                      if (!clean || clean === chip.label) {
                        e.target.value = chip.label
                        return
                      }
                      const next = protocolFilterChips.map((c) =>
                        c.id === chip.id ? { ...c, label: clean } : c,
                      )
                      void updateAppearance({ protocolFilters: next })
                    }}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        ;(e.target as HTMLInputElement).blur()
                      }
                    }}
                    className="w-20 bg-transparent border-b border-transparent focus:border-[#00FFFF] focus:outline-none text-[#F8FAFC] disabled:opacity-70"
                  />
                  {!isAll && (
                    <button
                      type="button"
                      onClick={() => {
                        const next = protocolFilterChips.map((c) =>
                          c.id === chip.id ? { ...c, hidden: !c.hidden } : c,
                        )
                        if (!chip.hidden && protocolFilter === chip.id) onFilterChange('ALL')
                        void updateAppearance({ protocolFilters: next })
                      }}
                      className="text-[#94A3B8] hover:text-[#00FFFF]"
                    >
                      {chip.hidden ? <EyeOff className="w-3 h-3" /> : <Eye className="w-3 h-3" />}
                    </button>
                  )}
                  {chip.custom && (
                    <button
                      type="button"
                      onClick={() => {
                        const next = protocolFilterChips.filter((c) => c.id !== chip.id)
                        if (protocolFilter === chip.id) onFilterChange('ALL')
                        void updateAppearance({ protocolFilters: next })
                      }}
                      className="text-[#94A3B8] hover:text-rose-400"
                    >
                      <Trash2 className="w-3 h-3" />
                    </button>
                  )}
                </div>
              )
            })}
          </div>

          <div className="flex flex-wrap items-center gap-1.5 pt-1 border-t border-white/[0.06]">
            <select
              value={newFilterType}
              onChange={(e) => setNewFilterType(e.target.value as 'protocol' | 'transport' | 'feature')}
              className="px-2 py-1 rounded bg-[#0B0E13] border border-white/10 text-[10px] font-mono text-white"
            >
              <option value="transport">Транспорт (xhttp/grpc/ws...)</option>
              <option value="protocol">Протокол (vless/trojan...)</option>
              <option value="feature">Фича / слово (mlkem/json/eu...)</option>
            </select>
            <input
              value={newFilterValue}
              onChange={(e) => setNewFilterValue(e.target.value)}
              placeholder="Значение (напр.: xhttp)"
              className="px-2 py-1 rounded bg-[#0B0E13] border border-white/10 text-[10px] font-mono text-white w-36"
            />
            <input
              value={newFilterLabel}
              onChange={(e) => setNewFilterLabel(e.target.value)}
              placeholder="Название кнопки"
              className="px-2 py-1 rounded bg-[#0B0E13] border border-white/10 text-[10px] font-mono text-white w-32"
            />
            <button
              type="button"
              disabled={!newFilterValue.trim()}
              onClick={() => {
                const mv = newFilterValue.trim().toLowerCase()
                const lbl = (newFilterLabel.trim() || newFilterValue.trim()).slice(0, 20)
                const id = `custom:${newFilterType}:${mv}:${Date.now()}`
                const next: ProtocolFilterChip[] = [
                  ...protocolFilterChips,
                  { id, label: lbl, matchType: newFilterType, matchValue: mv, hidden: false, custom: true },
                ]
                void updateAppearance({ protocolFilters: next })
                setNewFilterLabel('')
                setNewFilterValue('')
              }}
              className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-[#00FFFF]/15 hover:bg-[#00FFFF]/25 border border-[#00FFFF]/35 text-[10px] font-mono text-[#00FFFF] disabled:opacity-40"
            >
              <Plus className="w-3 h-3" />
              <span>Добавить</span>
            </button>
          </div>
        </div>
      )}

      {/* Restore Archived Locations Panel (Pro mode only) */}
      {expanded && showRestore && deletedList.length > 0 && onRestoreDeleted && (
        <div className="shrink-0 px-4 py-2.5 border-b border-[#262626] bg-[#141414] space-y-2 text-xs">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-[#F59E0B] font-medium">Удаленные локации (хранятся 7 дней · {deletedList.length})</span>
            <div className="flex items-center gap-1.5">
              <input
                value={archiveSearch}
                onChange={(e) => setArchiveSearch(e.target.value)}
                placeholder="Поиск в архиве..."
                aria-label="Поиск в архиве удаленных локаций"
                className="px-2 py-0.5 rounded bg-[#0A0A0A] border border-[#262626] text-[11px] text-[#EDEDED] placeholder-[#5A5A5A] w-36 focus:outline-none focus:border-[#00FFFF]"
              />
              <button
                type="button"
                onClick={async () => {
                  await onRestoreDeleted(deletedList.map((d) => d.id))
                  setShowRestore(false)
                  setArchiveSearch('')
                }}
                className="px-2 py-0.5 rounded bg-[#1E1E1E] border border-[#262626] text-[#22C55E] font-mono text-[11px]"
              >
                Восстановить все
              </button>
            </div>
          </div>
          <div className="max-h-32 overflow-y-auto divide-y divide-[#262626] font-mono text-[11px]">
            {deletedList
              .filter((d) => {
                const q = archiveSearch.trim().toLowerCase()
                if (!q) return true
                return (
                  stripFlagEmojis(d.name).toLowerCase().includes(q) ||
                  (!hideServerIps && (d.address || '').toLowerCase().includes(q))
                )
              })
              .map((d) => (
                <div key={d.id} className="py-1 flex items-center justify-between gap-2">
                  <span className="text-[#8A8A8A] truncate">
                    {stripFlagEmojis(d.name)} ({hideServerIps || !d.address || d.address.includes('скрыт') ? 'IP скрыт' : d.address})
                  </span>
                  <button
                    type="button"
                    onClick={() => void onRestoreDeleted([d.id])}
                    className="px-2 py-0.5 rounded bg-[#1E1E1E] hover:border-[#00FFFF]/40 border border-[#262626] text-[#00FFFF] text-[10px] shrink-0"
                  >
                    Вернуть
                  </button>
                </div>
              ))}
          </div>
        </div>
      )}

      {/* Inline Custom URL / Worker quick bar whenever user selects custom_cloudflare */}
      {activePingMode === 'custom_cloudflare' && (
        <div className="shrink-0 px-4 py-2 border-b border-[#00FFFF]/25 bg-[#0B161E] space-y-1.5">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-[11px] font-mono text-[#67E8F9] shrink-0">Свой URL (HTTPS):</span>
            <input
              value={customUrlDraft}
              onChange={(e) => {
                customUrlTestSeqRef.current++
                setCustomUrlTesting(false)
                setCustomUrlDraft(e.target.value)
                setCustomUrlErr('')
                setCustomUrlResult(null)
              }}
              placeholder="https://your-ping.workers.dev/204"
              aria-label="Свой HTTPS URL для теста пинга"
              className="flex-1 min-w-[210px] px-2.5 py-1 rounded-md bg-[#0A0D12] border border-white/15 font-mono text-[11px] text-[#F8FAFC] placeholder-[#5A6779] focus:outline-none focus:border-[#00FFFF]"
            />
            <button
              type="button"
              disabled={customUrlTesting || !customUrlDraft.trim()}
              onClick={() => void handleTestInlineCustomURL()}
              className="px-2.5 py-1 rounded-md bg-white/[0.06] hover:bg-white/[0.12] border border-white/15 text-[11px] font-mono text-[#E2E8F0] disabled:opacity-40 transition-colors"
            >
              {customUrlTesting ? 'Проверка...' : 'Проверить URL'}
            </button>
            <button
              type="button"
              disabled={customUrlTesting}
              onClick={() => void handleSaveInlineCustomURL()}
              className="px-2.5 py-1 rounded-md bg-[#00FFFF]/15 hover:bg-[#00FFFF]/25 border border-[#00FFFF]/45 text-[11px] font-mono text-[#00FFFF] disabled:opacity-40 transition-colors"
            >
              Сохранить и пинг
            </button>
          </div>
          {customUrlErr && (
            <div className="text-[11px] font-mono text-[#FCA5A5]">{customUrlErr}</div>
          )}
          {customUrlResult && customUrlResult.ok && (
            <div className="text-[11px] font-mono text-[#4ADE80]">
              OK: {customUrlResult.latencyMs}ms
              {customUrlResult.connectMs ? ` (подключение ${customUrlResult.connectMs}ms)` : ''}
              {customUrlResult.httpStatus ? ` · HTTP ${customUrlResult.httpStatus}` : ''}
              {customUrlResult.connectionReused ? ' · keep-alive' : ' · cold'}
              {customUrlResult.colo ? ` · POP ${customUrlResult.colo}` : ''}
              {customUrlResult.routeUsed ? ` · ${customUrlResult.routeUsed}` : ''}
            </div>
          )}
        </div>
      )}

      {/* Active External TUN Warning Strip (only when external VPN actively holds routing table!) */}
      {probeProgress?.tunActive && (
        <div className="shrink-0 px-4 py-1.5 border-b border-[#F59E0B]/35 bg-[#F59E0B]/10 text-[11px] font-mono text-[#FBBF24] flex items-center gap-2">
          <AlertTriangle className="w-3.5 h-3.5 shrink-0" strokeWidth={1.6} />
          <span className="truncate">
            Активен внешний TUN ({(probeProgress.tunAdapters || ['external-tun']).join(', ')}): замеры пинга могут быть неточными.
          </span>
        </div>
      )}

      {/* Non-blocking Ping Progress Bar */}
      {busyPing && probeProgress && probeProgress.total > 0 && (
        <div aria-busy="true" className="shrink-0 px-4 py-1.5 border-b border-[#262626] bg-[#141414] space-y-1">
          <div className="flex items-center justify-between text-[11px] font-mono">
            <span className="text-[#00FFFF] truncate">
              Проверка: {probeProgress.done}/{probeProgress.total}
              {probeProgress.currentName ? ` · ${stripFlagEmojis(probeProgress.currentName)}` : ''}
            </span>
            <span className="text-[#8A8A8A] shrink-0 tabular-nums">
              {Math.round((probeProgress.done / Math.max(1, probeProgress.total)) * 100)}%
            </span>
          </div>
          <div className="w-full h-0.5 bg-[#262626] overflow-hidden">
            <div
              className="h-full bg-[#00FFFF] transition-all duration-150"
              style={{
                width: `${Math.min(100, Math.round((probeProgress.done / Math.max(1, probeProgress.total)) * 100))}%`,
              }}
            />
          </div>
        </div>
      )}

      {/* Actionable Error / Notice strip (V4.6) */}
      {(error || clipErr || notice) && (
        <div
          className={`shrink-0 px-4 py-2 border-b border-[#262626] text-xs font-mono flex items-center justify-between gap-2 ${
            error || clipErr ? 'bg-[#141414] text-[#EF4444]' : 'bg-[#141414] text-[#22C55E]'
          }`}
        >
          <span className="break-words min-w-0">{error || clipErr || notice}</span>
          {error && (
            <TactileButton variant="secondary" size="xs" onClick={() => void onRefresh()}>
              Обновить
            </TactileButton>
          )}
        </div>
      )}

      {/* Add Key / Subscription Panel */}
      {showAdd && (
        <div className="shrink-0 px-4 py-3 border-b border-[#262626] bg-[#141414] space-y-2 vt-modal-enter">
          <div className="text-[11px] text-[#8A8A8A]">
            Вставьте ссылку подписки (https://.../sub/..., happ://add/..., v2raytun://...) или прямой ключ (valtis-aegis://, vless://, anytls://, vmess://, trojan://, ss://, hy2://, wg://).
          </div>
          <textarea
            rows={3}
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            placeholder="https://example.com/sub/token  или  vless://..."
            aria-label="Ссылка подписки или ключ VPN"
            className="w-full p-2.5 rounded-md bg-[#0A0A0A] border border-[#262626] text-xs font-mono text-[#EDEDED] placeholder-[#5A5A5A] focus:outline-none focus:border-[#00FFFF] select-text"
          />
          <div className="flex items-center justify-between gap-2">
            <span className="text-[10px] font-mono text-[#5A5A5A] truncate">
              {hwidText ? `HWID: ${hwidText}` : 'HWID: активен'}
            </span>
            <div className="flex gap-2">
              <TactileButton variant="ghost" size="sm" onClick={() => setShowAdd(false)}>
                Отмена
              </TactileButton>
              <TactileButton
                variant="primary"
                size="sm"
                loading={busyImport}
                disabled={!draft.trim()}
                onClick={() => void handleAdd()}
              >
                {busyImport ? 'Загрузка...' : 'Импорт'}
              </TactileButton>
            </div>
          </div>
        </div>
      )}

      {/* Maximum Anonymity Honest Warning & 1-Click Exit Banner */}
      {isMaxAnon && (
        <div className="shrink-0 px-4 py-2.5 border-b border-emerald-500/35 bg-gradient-to-r from-[#071A17] via-[#0B161B] to-[#0D1117] flex flex-wrap items-center justify-between gap-2.5">
          <div className="flex items-start gap-2.5 min-w-0 flex-1">
            <ShieldAlert className="w-4 h-4 text-[#34D399] shrink-0 mt-0.5" strokeWidth={1.8} />
            <div className="min-w-0 space-y-0.5">
              <div className="text-[11px] font-semibold text-[#6EE7B7]">
                Режим максимальной анонимности активен · серые локации ({blockedAnonCount} из {profiles.length}) и все авто-режимы отключены
              </div>
              <div className="text-[10px] text-[#94A3B8] leading-snug">
                Отключены локации, которые не гарантируют скрытие реального IP и региона (выходы в РФ, RU-мосты, белые списки/LTE, прямые прокси, авто-балансировщики).
              </div>
            </div>
          </div>
          <div className="flex items-center gap-1.5 shrink-0">
            {onOpenSettingsTab && (
              <button
                type="button"
                onClick={() => onOpenSettingsTab('security')}
                className="px-2.5 py-1 rounded-md bg-white/[0.06] hover:bg-white/[0.12] border border-white/15 text-[10px] font-mono text-[#E2E8F0] transition-colors"
              >
                Настройки · Безопасность
              </button>
            )}
            {onDisableMaxAnonymity && (
              <button
                type="button"
                onClick={() => void onDisableMaxAnonymity()}
                className="px-2.5 py-1 rounded-md bg-amber-500/15 hover:bg-amber-500/25 border border-amber-400/40 text-[10px] font-mono text-amber-200 transition-colors"
              >
                Вернуть Стандартный режим
              </button>
            )}
          </div>
        </div>
      )}

      {/* Sticky Table Column Header */}
      {filtered.length > 0 && (
        <div
          className={`shrink-0 px-3 lg:px-4 py-1.5 border-b border-white/[0.08] vt-panel-inset grid items-center gap-3 text-[10px] font-mono uppercase tracking-wider text-[#B8C6D8] ${
            showProtocolColumn
              ? 'grid-cols-[minmax(0,1fr)_auto_36px] sm:grid-cols-[minmax(0,1fr)_minmax(130px,185px)_minmax(160px,auto)_48px] xl:grid-cols-[minmax(0,1fr)_minmax(175px,230px)_minmax(180px,auto)_52px]'
              : 'grid-cols-[minmax(0,1fr)_auto_36px] sm:grid-cols-[minmax(0,1fr)_minmax(160px,auto)_48px] xl:grid-cols-[minmax(0,1fr)_minmax(180px,auto)_52px]'
          }`}
        >
          <span className="pl-1 truncate">Сервер</span>
          {showProtocolColumn && <span className="hidden sm:inline truncate">Протокол</span>}
          <span className="text-right pr-2 truncate">Задержка</span>
          <span />
        </div>
      )}

      {/* Scrollable Table Body (supports ArrowUp/ArrowDown, Enter, Ctrl+C, right-click empty area) */}
      <div
        ref={listRef}
        tabIndex={0}
        onKeyDown={handleListKeyDown}
        onContextMenu={(e) => {
          if (e.target === e.currentTarget) {
            e.preventDefault()
            openEmptyContextMenu(e.clientX, e.clientY)
          }
        }}
        className="flex-1 overflow-y-auto focus:outline-none"
      >
        {profiles.length > 0 && onSelectAuto && (
          <button
            type="button"
            onClick={onSelectAuto}
            className={`w-full px-4 py-2 border-b border-[#262626] flex items-center justify-between gap-2 text-left transition-colors duration-150 ${
              isMaxAnon
                ? 'bg-[#0C0F14] opacity-50 grayscale cursor-not-allowed'
                : autoMode
                  ? 'bg-[#141414] border-l-2 border-l-[#00FFFF]'
                  : 'bg-[#0A0A0A] hover:bg-[#1A1A1A]'
            }`}
          >
            <div className="flex items-center gap-2.5 min-w-0">
              {isMaxAnon ? (
                <Lock className="w-4 h-4 text-[#94A3B8] shrink-0" strokeWidth={1.6} />
              ) : (
                <Sparkles className="w-4 h-4 text-[#00FFFF] shrink-0" strokeWidth={1.5} />
              )}
              <div className="min-w-0 flex items-center gap-2 flex-wrap">
                <span className={`text-xs font-medium ${isMaxAnon ? 'text-[#94A3B8]' : 'text-[#EDEDED]'}`}>
                  Автовыбор
                </span>
                {isMaxAnon ? (
                  <span className="text-[10px] font-mono px-1.5 py-0.5 rounded bg-white/[0.06] border border-white/10 text-[#94A3B8]">
                    Отключено (Макс. анонимность)
                  </span>
                ) : (
                  <span className="text-[11px] text-[#94A3B8] truncate">
                    Лучший узел в активной подписке (без чужих ключей и авто-LTE)
                    {locationClickAction === 'always_connect'
                      ? ' · 1 клик подключает'
                      : locationClickAction === 'switch_when_connected'
                        ? ' · при вкл. VPN клик переключает'
                        : ''}
                  </span>
                )}
              </div>
            </div>
            {!isMaxAnon && autoMode && <Check className="w-4 h-4 text-[#00FFFF] shrink-0" strokeWidth={1.5} />}
          </button>
        )}

        {/* V4.6 Skeleton Loading State (5 shimmer rows) */}
        {initialLoading && profiles.length === 0 ? (
          <div aria-busy="true" aria-label="Загрузка списка серверов" className="divide-y divide-[#262626]">
            {[0, 1, 2, 3, 4].map((idx) => (
              <div
                key={idx}
                className={`px-3 lg:px-4 py-3 grid items-center gap-3 ${
                  showProtocolColumn
                    ? 'grid-cols-[minmax(0,1fr)_auto_36px] sm:grid-cols-[minmax(0,1fr)_minmax(110px,160px)_minmax(160px,auto)_48px] xl:grid-cols-[minmax(0,1fr)_minmax(150px,200px)_minmax(180px,auto)_52px]'
                    : 'grid-cols-[minmax(0,1fr)_auto_36px] sm:grid-cols-[minmax(0,1fr)_minmax(160px,auto)_48px] xl:grid-cols-[minmax(0,1fr)_minmax(180px,auto)_52px]'
                }`}
              >
                <div className="flex items-center gap-2.5 min-w-0">
                  <div className="w-6 h-4 rounded vt-skeleton shrink-0" />
                  <div className="space-y-1.5 flex-1 min-w-0">
                    <div className="h-3 w-36 max-w-full rounded vt-skeleton" />
                    <div className="h-2.5 w-24 max-w-full rounded vt-skeleton" />
                  </div>
                </div>
                <div className="hidden sm:block h-3 w-20 rounded vt-skeleton" />
                <div className="h-4 w-24 ml-auto rounded vt-skeleton" />
                <div className="h-4 w-5 ml-auto rounded vt-skeleton" />
              </div>
            ))}
          </div>
        ) : filtered.length === 0 ? (
          /* V4.6 Actionable Empty States (No Subscriptions vs Empty Filter) */
          <div
            onContextMenu={(e) => {
              e.preventDefault()
              openEmptyContextMenu(e.clientX, e.clientY)
            }}
            className="py-14 px-6 text-center space-y-3"
          >
            {profiles.length === 0 ? (
              <div className="max-w-md mx-auto rounded-2xl border border-white/[0.08] bg-[#10141C]/90 p-5 text-left space-y-3.5 shadow-[0_14px_40px_rgba(0,0,0,0.45)]">
                <div className="flex items-start gap-3">
                  <div className="w-9 h-9 rounded-xl bg-[rgb(var(--valtis-primary-rgb)/0.12)] border border-[rgb(var(--valtis-primary-rgb)/0.3)] flex items-center justify-center shrink-0">
                    <KeyRound className="w-4 h-4 text-[var(--valtis-primary)]" strokeWidth={1.75} />
                  </div>
                  <div className="min-w-0 space-y-1">
                    <div className="text-[13px] text-[#F8FAFC] font-semibold">Вставьте ключ или подписку VPN</div>
                    <div className="text-[11px] text-[#94A3B8] leading-relaxed">
                      Подходят ссылки подписок (https://..., happ://...) и прямые ключи (VLESS, VALTIS-Aegis, Trojan, Hysteria2, AnyTLS, WireGuard). Оптимальные настройки TUN, DNS и пинга уже включены.
                    </div>
                  </div>
                </div>
                <input
                  type="text"
                  value={draft}
                  onChange={(e) => setDraft(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && draft.trim()) {
                      e.preventDefault()
                      void handlePasteAndConnect()
                    }
                  }}
                  placeholder="Вставьте ссылку подписки или ключ (можно сразу нажать кнопку ниже)"
                  aria-label="Ссылка подписки или ключ VPN для быстрого старта"
                  className="vt-input w-full px-3 py-2 text-xs font-mono placeholder-[#64748B] select-text"
                />
                <div className="flex flex-wrap items-center gap-2 pt-0.5">
                  <TactileButton
                    variant="accent"
                    size="sm"
                    loading={busyImport}
                    icon={<Zap className="w-3.5 h-3.5 shrink-0" strokeWidth={1.8} />}
                    onClick={() => void handlePasteAndConnect()}
                  >
                    <span>{draft.trim() ? 'Импортировать и подключиться' : 'Вставить и подключиться'}</span>
                  </TactileButton>
                  <TactileButton
                    variant="secondary"
                    size="sm"
                    disabled={busyImport}
                    icon={<ClipboardPaste className="w-3.5 h-3.5 shrink-0" strokeWidth={1.6} />}
                    onClick={() => void (draft.trim() ? handleAdd() : handlePasteClipboard())}
                  >
                    <span>Добавить без подключения</span>
                  </TactileButton>
                </div>
              </div>
            ) : (
              <>
                <div className="text-xs text-[#EDEDED]">
                  Ничего не найдено{searchQuery.trim() ? ` по «${searchQuery.trim()}»` : ' по выбранному фильтру'}.
                </div>
                {hasActiveFilter && (
                  <div className="pt-1">
                    <TactileButton variant="secondary" size="sm" onClick={resetAllFilters}>
                      Сбросить фильтр
                    </TactileButton>
                  </div>
                )}
              </>
            )}
          </div>
        ) : (
          visibleSections.map((sec) => {
            const forceOpenBySearch = searchQuery.trim().length > 0 && sec.items.length > 0
            const isCollapsed = sec.collapsed && !forceOpenBySearch
            const isBusyThisSub = busySubId === sec.id
            const secOverride = subShowIPOverrides[sec.id]
            const secShowIP = !sec.hideServerIp && (secOverride !== undefined ? secOverride : !hideServerIps)
            const descIsLong = sec.description.length > 140 || sec.description.includes('\n')
            const descExpanded = Boolean(expandedDescIds[sec.id])

            return (
              <div key={sec.id} className="border-b border-[#262626]">
                {/* Subscription Group Header Row (supports Right-Click ContextMenu) */}
                <div
                  onContextMenu={(e) => {
                    e.preventDefault()
                    e.stopPropagation()
                    openSubContextMenu(e.clientX, e.clientY, sec, isCollapsed)
                  }}
                  className="px-4 py-2 vt-raised space-y-1.5"
                >
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2 min-w-0 flex-1">
                      <Tooltip content={isCollapsed ? 'Развернуть список локаций' : 'Свернуть список локаций'} side="top">
                        <button
                          type="button"
                          aria-expanded={!isCollapsed}
                          aria-label={isCollapsed ? `Развернуть ${sec.title}` : `Свернуть ${sec.title}`}
                          onClick={() => void onToggleSubCollapse?.(sec.id)}
                          className="text-[#5A5A5A] hover:text-[#EDEDED] shrink-0 p-0.5 rounded"
                        >
                          {isCollapsed ? (
                            <ChevronRight className="w-3.5 h-3.5" strokeWidth={1.5} />
                          ) : (
                            <ChevronDown className="w-3.5 h-3.5" strokeWidth={1.5} />
                          )}
                        </button>
                      </Tooltip>
                      {sec.isManual ? (
                        <KeyRound className="w-3.5 h-3.5 shrink-0 text-[#8A8A8A]" strokeWidth={1.5} />
                      ) : (
                        <Tooltip content="Нажмите, чтобы поставить свою иконку (PNG, WebP, SVG, флаг)">
                          <button
                            type="button"
                            aria-label={`Изменить иконку подписки ${sec.title}`}
                            onClick={(e) => {
                              e.stopPropagation()
                              if (sec.rawSub && onOpenSubIconPicker) {
                                onOpenSubIconPicker(sec.rawSub)
                              }
                            }}
                            className="shrink-0 inline-flex items-center justify-center rounded hover:ring-1 hover:ring-[#00FFFF]/50 transition-all"
                          >
                            {sec.customIcon ? (
                              <ServerIcon country="GL" customIcon={sec.customIcon} size="sm" />
                            ) : sec.pinned ? (
                              <Pin className="w-3.5 h-3.5 text-[#00FFFF]" strokeWidth={1.5} />
                            ) : (
                              <Layers className="w-3.5 h-3.5 text-[#8A8A8A]" strokeWidth={1.5} />
                            )}
                          </button>
                        </Tooltip>
                      )}
                      <button
                        type="button"
                        aria-expanded={!isCollapsed}
                        onClick={() => void onToggleSubCollapse?.(sec.id)}
                        className="text-xs font-semibold text-[#EDEDED] truncate text-left hover:text-white"
                      >
                        {sec.title}
                      </button>
                      {!sec.isManual && sec.rawSub?.ownerPolicy?.planLabel && (
                        <span className="shrink-0 px-1.5 py-0.5 rounded bg-gradient-to-r from-[#00FFFF]/20 to-[#10B981]/20 border border-[#00FFFF]/40 text-[9px] font-mono font-bold uppercase tracking-wider text-[#67E8F9]">
                          {sec.rawSub.ownerPolicy.planLabel}
                        </span>
                      )}
                      {!sec.isManual && sec.rawSub && (() => {
                        const restrictions = getSubscriptionRestrictions(sec.rawSub)
                        if (restrictions.length === 0) return null
                        const ownerName = getSubOwnerLabel(sec.rawSub)
                        return (
                          <InfoButton
                            tone="warn"
                            heading={`Ограничения ключа «${ownerName}» (${restrictions.length})`}
                            body={
                              `Владелец ключа «${ownerName}» задал правила для этой подписки:\n• ` +
                              restrictions.map((r) => `${r.label}: ${r.reason}`).join('\n• ') +
                              '\n\nПодробности и переключение на другой ключ доступны в Настройки -> Безопасность.'
                            }
                            side="bottom"
                          />
                        )
                      })()}
                        {!sec.isManual && (() => {
                          const effFmt = sec.expiryFormat || appearance.expiryFormat || 'date_days'
                          if (effFmt === 'hidden') return null
                          const effStyle = appearance.expiryBadgeStyle || 'badge'
                          const effWarn = sec.expiryWarnDays > 0 ? sec.expiryWarnDays : appearance.expiryWarnDays || 7
                          const effPrefix = (sec.expiryLabel || appearance.expiryLabel || '').trim()

                          let labelText = ''
                          let tooltipText = ''
                          let tone: 'ok' | 'warn' | 'crit' | 'unlim' = 'unlim'

                          if (!sec.expire || sec.expire <= 0) {
                            // Only render "Бессрочный ∞" when subscription actually sent userinfo metadata
                            // (prevents claiming unlimited on raw keys/subs with unknown expiry)
                            const hasQuotaMeta =
                              sec.quotaBars.length > 0 ||
                              Boolean(sec.rawSub && ((sec.rawSub.total || 0) > 0 || (sec.rawSub.upload || 0) > 0 || (sec.rawSub.download || 0) > 0))
                            if (!hasQuotaMeta) return null
                            labelText = 'Бессрочный ∞'
                            tooltipText = 'Срок действия подписки не ограничен (нажмите, чтобы сменить формат)'
                            tone = 'unlim'
                          } else {
                            const expMs = sec.expire * 1000
                            const diffSec = Math.floor((expMs - Date.now()) / 1000)
                            const dt = new Date(expMs)
                            const dateStr = dt.toLocaleDateString('ru-RU')
                            const fullStr = dt.toLocaleString('ru-RU', {
                              day: '2-digit',
                              month: '2-digit',
                              year: 'numeric',
                              hour: '2-digit',
                              minute: '2-digit',
                            })
                            if (diffSec <= 0) {
                              labelText = 'Истёк'
                              tooltipText = `Срок действия истёк ${fullStr} (нажмите, чтобы сменить формат)`
                              tone = 'crit'
                            } else {
                              const days = Math.floor(diffSec / 86400)
                              const hours = Math.floor((diffSec % 86400) / 3600)
                              const ceilDays = Math.max(1, Math.ceil(diffSec / 86400))
                              if (ceilDays <= 2) tone = 'crit'
                              else if (ceilDays <= effWarn) tone = 'warn'
                              else tone = 'ok'

                              if (effFmt === 'days_only') {
                                labelText = days > 0 ? `${days} дн.` : `${Math.max(1, hours)} ч.`
                              } else if (effFmt === 'date_only') {
                                labelText = `до ${dateStr}`
                              } else if (effFmt === 'countdown') {
                                labelText = days > 0 ? `${days} дн. ${hours} ч.` : `${Math.max(1, hours)} ч.`
                              } else {
                                labelText = days > 0 ? `до ${dateStr} · ${days} дн.` : `до ${dateStr} · ${Math.max(1, hours)} ч.`
                              }
                              tooltipText = `Действует до ${fullStr} (осталось ${days} дн. ${hours} ч.) · Клик: сменить формат`
                            }
                          }

                          const fullBadge = effPrefix ? `${effPrefix}: ${labelText}` : labelText
                          const toneCls =
                            tone === 'crit'
                              ? 'text-[#FCA5A5] bg-[#EF4444]/15 border-[#EF4444]/35'
                              : tone === 'warn'
                                ? 'text-[#FDE68A] bg-[#F59E0B]/15 border-[#F59E0B]/35'
                                : tone === 'ok'
                                  ? 'text-[#6EE7B7] bg-[#10B981]/12 border-[#10B981]/30'
                                  : 'text-[#67E8F9] bg-[#06B6D4]/10 border-[#06B6D4]/25'
                          const shapeCls =
                            effStyle === 'pill'
                              ? `inline-flex items-center gap-1 px-2 py-0.5 rounded-full border ${toneCls}`
                              : effStyle === 'text'
                                ? `inline-flex items-center gap-1 ${tone === 'crit' ? 'text-[#FCA5A5]' : tone === 'warn' ? 'text-[#FDE68A]' : tone === 'ok' ? 'text-[#6EE7B7]' : 'text-[#67E8F9]'}`
                                : `inline-flex items-center gap-1 px-1.5 py-0.5 rounded border ${toneCls}`

                          return (
                            <Tooltip content={tooltipText}>
                              <button
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation()
                                  if (!onUpdateSubExpiryDisplay) return
                                  const cycle = ['date_days', 'days_only', 'countdown', 'date_only']
                                  const nextFmt = cycle[(cycle.indexOf(effFmt) + 1) % cycle.length]
                                  void onUpdateSubExpiryDisplay(sec.id, nextFmt, sec.expiryLabel, sec.expiryWarnDays)
                                }}
                                className={`shrink-0 text-[10px] font-mono tabular-nums cursor-pointer hover:brightness-110 transition-all ${shapeCls}`}
                              >
                                <CalendarClock className="w-2.5 h-2.5 shrink-0 opacity-85" strokeWidth={1.7} />
                                <span>{fullBadge}</span>
                              </button>
                            </Tooltip>
                          )
                        })()}
                        <span className="shrink-0 text-[11px] font-mono text-[#8A8A8A] tabular-nums">
                          {sec.items.length === sec.totalCount ? `${sec.totalCount}` : `${sec.items.length}/${sec.totalCount}`}
                        </span>
                        {sec.checkedCount > 0 ? (
                          <Tooltip content={`Работают: ${sec.workingCount} из ${sec.totalCount} · Таймаут замера: ${sec.inconclusiveCount} · Не работают: ${sec.deadCount}`}>
                            <span
                              className={`shrink-0 inline-flex items-center gap-1 text-[10px] font-mono tabular-nums ${
                                sec.workingCount === 0
                                  ? 'text-[#EF4444]'
                                  : sec.workingCount * 2 >= sec.checkedCount
                                    ? 'text-[#22C55E]'
                                    : 'text-[#F59E0B]'
                              }`}
                            >
                              <span
                                className={`w-1.5 h-1.5 rounded-full ${
                                  sec.workingCount === 0
                                    ? 'bg-[#EF4444]'
                                    : sec.workingCount * 2 >= sec.checkedCount
                                      ? 'bg-[#22C55E]'
                                      : 'bg-[#F59E0B]'
                                }`}
                              />
                              <span>
                                {sec.workingCount}/{sec.totalCount} работают
                              </span>
                            </span>
                          </Tooltip>
                        ) : (
                          <span className="shrink-0 text-[10px] font-mono text-[#5A5A5A]">
                            0/{sec.totalCount} проверено
                          </span>
                        )}
                        {sec.subtitle && (
                          <span className="text-[10px] font-mono text-[#5A5A5A] truncate hidden md:inline">
                            · {sec.subtitle}
                          </span>
                        )}
                        {isCollapsed && sec.hasActive && (
                          <Tooltip content="Активный выбранный сервер находится в этой подписке">
                            <span className="shrink-0 w-1.5 h-1.5 rounded-full bg-[#22C55E]" />
                          </Tooltip>
                        )}
                    </div>

                    <div className="flex items-center gap-1 shrink-0">
                      {/* Owner TSPU 16 KB lock badge */}
                      {!sec.isManual && sec.lockTspu && (
                        <Tooltip content={sec.lockTspuReason || 'Администратор ключа заблокировал изменение ТСПУ 16 КБ для этой подписки'}>
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation()
                              onOpenSecurityTab?.(sec.id)
                            }}
                            className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-[#F59E0B]/10 border border-[#F59E0B]/30 text-[10px] font-mono text-[#FBBF24] hover:bg-[#F59E0B]/15"
                          >
                            <Shield className="w-3 h-3 shrink-0" strokeWidth={1.7} />
                            <span className="hidden xl:inline">ТСПУ админа</span>
                          </button>
                        </Tooltip>
                      )}
                      {/* Per-Subscription sequence move up/down strictly within same pin group (using full subscriptions list) */}
                      {!sec.isManual && onReorderSubscriptions && subscriptions.length > 1 && (() => {
                        const sortedFull = [...subscriptions].sort((a, b) => {
                          const pinDiff = Number(Boolean(b.pinned)) - Number(Boolean(a.pinned))
                          if (pinDiff !== 0) return pinDiff
                          return (a.orderIndex || 0) - (b.orderIndex || 0)
                        })
                        const pinnedIds = sortedFull.filter((x) => Boolean(x.pinned)).map((x) => x.id)
                        const unpinnedIds = sortedFull.filter((x) => !Boolean(x.pinned)).map((x) => x.id)
                        const groupIds = sec.pinned ? pinnedIds : unpinnedIds
                        const idx = groupIds.indexOf(sec.id)
                        if (groupIds.length < 2) return null
                        const moveSub = (delta: number) => {
                          const target = idx + delta
                          if (idx < 0 || target < 0 || target >= groupIds.length) return
                          const nextGroup = [...groupIds]
                          const [moved] = nextGroup.splice(idx, 1)
                          nextGroup.splice(target, 0, moved)
                          const fullOrdered = sec.pinned
                            ? [...nextGroup, ...unpinnedIds]
                            : [...pinnedIds, ...nextGroup]
                          void onReorderSubscriptions(fullOrdered)
                        }
                        return (
                          <div className="inline-flex items-center gap-0.5">
                            <Tooltip content="Поднять подписку выше в группе">
                              <button
                                type="button"
                                aria-label="Поднять подписку выше"
                                disabled={idx <= 0}
                                onClick={(e) => {
                                  e.stopPropagation()
                                  moveSub(-1)
                                }}
                                className="p-1 rounded text-[#5A5A5A] hover:text-[#EDEDED] hover:bg-[#1E1E1E] disabled:opacity-25 transition-colors"
                              >
                                <ArrowUp className="w-3 h-3" strokeWidth={1.7} />
                              </button>
                            </Tooltip>
                            <Tooltip content="Опустить подписку ниже в группе">
                              <button
                                type="button"
                                aria-label="Опустить подписку ниже"
                                disabled={idx < 0 || idx >= groupIds.length - 1}
                                onClick={(e) => {
                                  e.stopPropagation()
                                  moveSub(1)
                                }}
                                className="p-1 rounded text-[#5A5A5A] hover:text-[#EDEDED] hover:bg-[#1E1E1E] disabled:opacity-25 transition-colors"
                              >
                                <ArrowDown className="w-3 h-3" strokeWidth={1.7} />
                              </button>
                            </Tooltip>
                          </div>
                        )
                      })()}
                      {/* Per-Subscription IP visibility policy indicator or switch */}
                      {sec.hideServerIp ? (
                        <div className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-[#F59E0B]/10 border border-[#F59E0B]/35 text-[10px] font-mono text-[#FBBF24]">
                          <Lock className="w-3 h-3 shrink-0" strokeWidth={1.7} />
                          <span className="hidden lg:inline">IP скрыт владельцем</span>
                          <InfoButton
                            tone="warn"
                            heading="Просмотр IP запрещен владельцем ключа"
                            body={
                              (sec.hideServerIpReason
                                ? `Причина от владельца: ${sec.hideServerIpReason}\n\n`
                                : '') +
                              'Владелец этой подписки запретил отображение и копирование IP-адресов локаций для защиты серверов от сливов и блокировок. Подключение и проверка пинга работают в обычном режиме.'
                            }
                            side="bottom"
                          />
                        </div>
                      ) : (
                        <Tooltip
                          content={
                            secShowIP
                              ? 'Скрыть IP-адреса в этой подписке'
                              : 'Владелец разрешил просмотр IP: нажмите, чтобы показать адреса'
                          }
                        >
                          <button
                            type="button"
                            aria-label={secShowIP ? `Скрыть IP для ${sec.title}` : `Показать IP для ${sec.title}`}
                            onClick={(e) => {
                              e.stopPropagation()
                              setSubShowIPOverride(sec.id, !secShowIP)
                            }}
                            className={`p-1 rounded transition-colors ${
                              secShowIP
                                ? 'text-[#34D399] bg-[#1E1E1E]'
                                : 'text-[#5A5A5A] hover:text-[#EDEDED] hover:bg-[#1E1E1E]'
                            }`}
                          >
                            {secShowIP ? <Eye className="w-3.5 h-3.5" strokeWidth={1.6} /> : <EyeOff className="w-3.5 h-3.5" strokeWidth={1.6} />}
                          </button>
                        </Tooltip>
                      )}
                      {expanded && !sec.isManual && onUpdateSubscriptionTags && sec.tags.length === 0 && editingSubTagsId !== sec.id && (
                        <Tooltip content="Добавить хештег к подписке (#VIP, #LTE и др.)">
                          <button
                            type="button"
                            aria-label="Добавить хештег к подписке"
                            onClick={(e) => {
                              e.stopPropagation()
                              setEditingSubTagsId(sec.id)
                              setSubTagDraft('')
                            }}
                            className="p-1 rounded text-[#5A5A5A] hover:text-[#EDEDED] hover:bg-[#1E1E1E] transition-colors"
                          >
                            <Tag className="w-3.5 h-3.5" strokeWidth={1.5} />
                          </button>
                        </Tooltip>
                      )}
                      {onToggleSubPin && (
                        <Tooltip content={sec.pinned ? 'Открепить подписку' : 'Закрепить подписку вверху'}>
                          <button
                            type="button"
                            aria-label={sec.pinned ? 'Открепить подписку' : 'Закрепить подписку'}
                            onClick={() => void onToggleSubPin(sec.id)}
                            className={`p-1 rounded transition-colors ${
                              sec.pinned ? 'text-[#00FFFF] bg-[#1E1E1E]' : 'text-[#5A5A5A] hover:text-[#EDEDED] hover:bg-[#1E1E1E]'
                            }`}
                          >
                            {sec.pinned ? <PinOff className="w-3.5 h-3.5" strokeWidth={1.5} /> : <Pin className="w-3.5 h-3.5" strokeWidth={1.5} />}
                          </button>
                        </Tooltip>
                      )}
                      {onToggleSubCollapse && (
                        <Tooltip content={isCollapsed ? 'Развернуть список' : 'Свернуть список'}>
                          <button
                            type="button"
                            aria-label={isCollapsed ? 'Развернуть подписку' : 'Свернуть подписку'}
                            onClick={() => void onToggleSubCollapse(sec.id)}
                            className="p-1 rounded text-[#5A5A5A] hover:text-[#EDEDED] hover:bg-[#1E1E1E] transition-colors"
                          >
                            {isCollapsed ? (
                              <ChevronDown className="w-3.5 h-3.5" strokeWidth={1.5} />
                            ) : (
                              <ChevronUp className="w-3.5 h-3.5" strokeWidth={1.5} />
                            )}
                          </button>
                        </Tooltip>
                      )}
                      {!sec.isManual && sec.updates.length > 0 && (() => {
                        const hasUnread = Boolean(sec.updatesHash && sec.updatesHash !== sec.updatesReadHash)
                        const hasMandatory = sec.updates.some((u) => u.mandatory || u.priority === 'mandatory')
                        const hasProminent = sec.updates.some((u) => u.priority === 'prominent')
                        const customAccent = sec.updates.find((u) => u.accentColor)?.accentColor || ''
                        const badgeColor = hasMandatory
                          ? '#EF4444'
                          : customAccent || (hasProminent ? '#F59E0B' : '#F59E0B')
                        return (
                          <Tooltip
                            content={
                              hasUnread
                                ? hasMandatory
                                  ? 'Обязательное объявление от владельца ключа (нажмите, чтобы открыть)'
                                  : 'Новое объявление от владельца ключа (нажмите, чтобы прочитать)'
                                : `Объявления ключа (${sec.updates.length}) · нажмите, чтобы открыть`
                            }
                          >
                            <button
                              type="button"
                              aria-label={
                                hasUnread
                                  ? `Открыть новое объявление ключа ${sec.title}`
                                  : `Открыть объявления ключа ${sec.title}`
                              }
                              onClick={(e) => {
                                e.stopPropagation()
                                if (sec.rawSub && onOpenAnnouncements) {
                                  onOpenAnnouncements(sec.rawSub)
                                } else if (onSetSubUpdatesState) {
                                  if (hasUnread) {
                                    void onSetSubUpdatesState(sec.id, false, true)
                                  } else {
                                    void onSetSubUpdatesState(sec.id, !sec.updatesHidden, true)
                                  }
                                }
                              }}
                              style={
                                hasUnread && customAccent
                                  ? {
                                      color: customAccent,
                                      borderColor: `${customAccent}66`,
                                      backgroundColor: `${customAccent}18`,
                                    }
                                  : undefined
                              }
                              className={`relative inline-flex items-center justify-center p-1.5 rounded-lg border transition-all ${
                                hasUnread
                                  ? hasMandatory
                                    ? 'text-[#FCA5A5] bg-[#EF4444]/15 border-[#EF4444]/50 shadow-[0_0_12px_rgba(239,68,68,0.28)]'
                                    : 'text-[#FDE68A] bg-[#F59E0B]/14 border-[#F59E0B]/45 shadow-[0_0_10px_rgba(245,158,11,0.22)]'
                                  : !sec.updatesHidden
                                    ? 'text-[#38BDF8] bg-white/[0.06] border-white/10'
                                    : 'text-[#94A3B8] hover:text-[#F8FAFC] bg-transparent border-transparent hover:bg-[#1E1E1E]'
                              }`}
                            >
                              <Bell className="w-3.5 h-3.5" strokeWidth={1.85} />
                              {hasUnread && (
                                announcementBadgeStyle === 'dot' && !hasMandatory ? (
                                  <span
                                    style={{ backgroundColor: badgeColor }}
                                    className="absolute -top-0.5 -right-0.5 w-2 h-2 rounded-full animate-pulse shadow-[0_0_6px_rgba(245,158,11,0.9)]"
                                  />
                                ) : (
                                  <span
                                    style={{ backgroundColor: badgeColor }}
                                    className="absolute -top-1.5 -right-1.5 min-w-[14px] h-[14px] px-0.5 rounded-full text-[9px] font-mono font-extrabold leading-none text-[#090B0E] flex items-center justify-center ring-2 ring-[#141414] animate-pulse"
                                  >
                                    {announcementBadgeStyle === 'count' && !hasMandatory
                                      ? sec.updates.length
                                      : '!'}
                                  </span>
                                )
                              )}
                            </button>
                          </Tooltip>
                        )
                      })()}
                      {onPingSingleSub && (
                        <Tooltip content={`Тест пинга локаций ключа «${sec.title}»`}>
                          <button
                            type="button"
                            aria-label={`Тест пинга ключа ${sec.title}`}
                            disabled={busyPing || sec.totalCount === 0}
                            onClick={(e) => {
                              e.stopPropagation()
                              void onPingSingleSub(sec.id)
                            }}
                            className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-[#F59E0B]/30 bg-[#F59E0B]/10 text-[10px] font-mono text-[#FBBF24] hover:bg-[#F59E0B]/20 hover:text-[#FDE68A] transition-colors disabled:opacity-40"
                          >
                            <Gauge className="w-3 h-3" strokeWidth={1.8} />
                            <span className="hidden sm:inline">Пинг</span>
                          </button>
                        </Tooltip>
                      )}
                      {!sec.isManual && onRefreshSingleSub && (
                        <Tooltip content="Обновить подписку">
                          <button
                            type="button"
                            aria-label="Обновить подписку"
                            disabled={isBusyThisSub || busyImport}
                            onClick={() => void onRefreshSingleSub(sec.id)}
                            className="p-1 rounded text-[#5A5A5A] hover:text-[#EDEDED] hover:bg-[#1E1E1E] transition-colors disabled:opacity-40"
                          >
                            <RefreshCw className={`w-3.5 h-3.5 ${isBusyThisSub ? 'animate-spin text-[#00FFFF]' : ''}`} strokeWidth={1.5} />
                          </button>
                        </Tooltip>
                      )}
                      {!sec.isManual && onDeleteSubscription && (
                        <Tooltip content="Удалить (можно восстановить 7 дней)">
                          <button
                            type="button"
                            aria-label="Удалить подписку"
                            onClick={() => setConfirmDeleteSub({ id: sec.id, title: sec.title })}
                            className="p-1 rounded text-[#5A5A5A] hover:text-[#EF4444] hover:bg-[#1E1E1E] transition-colors"
                          >
                            <Trash2 className="w-3.5 h-3.5" strokeWidth={1.5} />
                          </button>
                        </Tooltip>
                      )}
                    </div>
                  </div>

                  {expanded && !sec.isManual && (sec.tags.length > 0 || editingSubTagsId === sec.id) && (
                    <div className="pl-6 flex flex-wrap items-center gap-1.5">
                      {sec.tags.map((tg) => (
                        <span
                          key={tg}
                          className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] font-mono border ${
                            tagFilter === tg
                              ? 'bg-[#00FFFF]/15 border-[#00FFFF]/45 text-[#00FFFF]'
                              : 'bg-white/[0.03] border-white/[0.08] text-[#94A3B8]'
                          }`}
                        >
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation()
                              setTagFilter(tagFilter === tg ? 'ALL' : tg)
                            }}
                            className="hover:text-[#F8FAFC]"
                          >
                            #{tg}
                          </button>
                          {onUpdateSubscriptionTags && (
                            <button
                              type="button"
                              aria-label={`Удалить тег ${tg}`}
                              onClick={(e) => {
                                e.stopPropagation()
                                void onUpdateSubscriptionTags(
                                  sec.id,
                                  sec.tags.filter((x) => x !== tg),
                                )
                              }}
                              className="text-[#64748B] hover:text-[#EF4444] leading-none"
                            >
                              ×
                            </button>
                          )}
                        </span>
                      ))}
                      {onUpdateSubscriptionTags &&
                        (editingSubTagsId === sec.id ? (
                          <form
                            onSubmit={(e) => {
                              e.preventDefault()
                              const cleaned = subTagDraft.trim().replace(/^#+/, '')
                              if (cleaned) {
                                void onUpdateSubscriptionTags(sec.id, [...sec.tags, cleaned])
                              }
                              setSubTagDraft('')
                              setEditingSubTagsId(null)
                            }}
                            onClick={(e) => e.stopPropagation()}
                            className="inline-flex items-center gap-1"
                          >
                            <input
                              autoFocus
                              value={subTagDraft}
                              onChange={(e) => setSubTagDraft(e.target.value)}
                              onKeyDown={(e) => {
                                if (e.key === 'Escape') {
                                  setEditingSubTagsId(null)
                                  setSubTagDraft('')
                                }
                              }}
                              placeholder="#тег"
                              className="w-24 px-1.5 py-0.5 rounded bg-[#0B0E13] border border-[#00FFFF]/40 text-[10px] font-mono text-[#F8FAFC] focus:outline-none"
                            />
                            <button
                              type="submit"
                              className="px-1.5 py-0.5 rounded bg-[#00FFFF]/15 text-[#00FFFF] text-[10px] font-mono"
                            >
                              OK
                            </button>
                          </form>
                        ) : (
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation()
                              setEditingSubTagsId(sec.id)
                              setSubTagDraft('')
                            }}
                            className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded text-[10px] font-mono text-[#64748B] hover:text-[#CBD5E1] hover:bg-white/[0.04] transition-colors"
                          >
                            <Tag className="w-2.5 h-2.5 shrink-0" strokeWidth={1.6} />
                            <span>+ #тег</span>
                          </button>
                        ))}
                    </div>
                  )}

                  {!sec.isManual && sec.updates.length > 0 && !sec.updatesHidden && (() => {
                    const cards = sec.updates
                    const activeIdx = Math.min(activeUpdateTabBySub[sec.id] || 0, cards.length - 1)
                    const card = cards[activeIdx] || cards[0]
                    const hasUnread = Boolean(sec.updatesHash && sec.updatesHash !== sec.updatesReadHash)
                    const toneWrap =
                      card.tone === 'warn'
                        ? 'border-[#F59E0B]/35 bg-gradient-to-r from-[#1C160C] via-[#121217] to-[#0E131B]'
                        : card.tone === 'success'
                          ? 'border-[#10B981]/35 bg-gradient-to-r from-[#0B1C16] via-[#0E1519] to-[#0E131B]'
                          : 'border-[#00FFFF]/30 bg-gradient-to-r from-[#0A1922] via-[#0E151D] to-[#0E131B]'
                    const badgeCls =
                      card.tone === 'warn'
                        ? 'bg-[#F59E0B]/20 text-[#FCD34D] border-[#F59E0B]/40'
                        : card.tone === 'success'
                          ? 'bg-[#10B981]/20 text-[#6EE7B7] border-[#10B981]/40'
                          : 'bg-[#00FFFF]/15 text-[#67E8F9] border-[#00FFFF]/35'
                    return (
                      <div
                        onClick={(e) => e.stopPropagation()}
                        className={`ml-6 rounded-xl border px-3 py-2 text-[11px] space-y-1.5 shadow-[0_4px_18px_rgba(0,0,0,0.28)] ${toneWrap}`}
                      >
                        <div className="flex items-start justify-between gap-2">
                          <div className="min-w-0 flex-1 space-y-1">
                            {cards.length > 1 && (
                              <div className="flex flex-wrap items-center gap-1 pb-0.5">
                                {cards.map((c, idx) => (
                                  <button
                                    key={c.id || idx}
                                    type="button"
                                    onClick={() => {
                                      setActiveUpdateTabBySub((prev) => ({ ...prev, [sec.id]: idx }))
                                      if (hasUnread && onSetSubUpdatesState) {
                                        void onSetSubUpdatesState(sec.id, false, true)
                                      }
                                    }}
                                    className={`px-2 py-0.5 rounded-md text-[10px] font-mono transition-colors border ${
                                      idx === activeIdx
                                        ? 'bg-[#00FFFF]/15 border-[#00FFFF]/45 text-[#F8FAFC]'
                                        : 'bg-white/[0.03] border-white/[0.07] text-[#94A3B8] hover:text-white'
                                    }`}
                                  >
                                    {c.badge ? `${c.badge} · ` : ''}
                                    {c.title.length > 26 ? c.title.slice(0, 26) + '...' : c.title}
                                  </button>
                                ))}
                              </div>
                            )}
                            <div className="flex flex-wrap items-center gap-1.5">
                              <Bell className="w-3.5 h-3.5 text-[#00FFFF] shrink-0" strokeWidth={1.7} />
                              {card.badge && (
                                <span className={`px-1.5 py-0.5 rounded text-[9px] font-mono font-semibold uppercase border ${badgeCls}`}>
                                  {card.badge}
                                </span>
                              )}
                              <span className="font-semibold text-[#F8FAFC] truncate">{card.title}</span>
                              {card.date && (
                                <span className="text-[10px] font-mono text-[#64748B] tabular-nums">{card.date}</span>
                              )}
                              {hasUnread && (
                                <span className="w-1.5 h-1.5 rounded-full bg-[#F59E0B] shadow-[0_0_6px_#F59E0B]" />
                              )}
                            </div>
                            {card.body && (
                              <p className="text-[11px] text-[#CBD5E1] whitespace-pre-line leading-relaxed">
                                {card.body}
                              </p>
                            )}
                            {card.url && (
                              <button
                                type="button"
                                onClick={() =>
                                  void OpenExternalURL(card.url!).catch((e: unknown) =>
                                    pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось открыть ссылку' }),
                                  )
                                }
                                className="inline-flex items-center gap-1 text-[10px] font-mono text-[#38BDF8] hover:text-[#7DD3FC] pt-0.5"
                              >
                                <ExternalLink className="w-3 h-3" strokeWidth={1.7} />
                                <span>{card.buttonLabel || 'Подробнее'}</span>
                              </button>
                            )}
                          </div>
                          {onSetSubUpdatesState && (
                            (card.mandatory || card.priority === 'mandatory') && hasUnread ? (
                              <button
                                type="button"
                                onClick={() => {
                                  if (sec.rawSub && onOpenAnnouncements) {
                                    onOpenAnnouncements(sec.rawSub)
                                  } else {
                                    void onSetSubUpdatesState(sec.id, true, true)
                                  }
                                }}
                                className="shrink-0 inline-flex items-center gap-1 px-2 py-1 rounded-md text-[10px] font-mono font-semibold text-[#090B0E] bg-[#F59E0B] hover:brightness-110 transition-all"
                              >
                                <span>Ознакомиться</span>
                              </button>
                            ) : (
                              <Tooltip content="Скрыть вкладку (значок колокольчика останется в шапке ключа)" side="left">
                                <button
                                  type="button"
                                  aria-label="Скрыть вкладку обновления"
                                  onClick={() => void onSetSubUpdatesState(sec.id, true, true)}
                                  className="shrink-0 inline-flex items-center gap-1 px-1.5 py-0.5 rounded-md text-[10px] font-mono text-[#94A3B8] hover:text-white hover:bg-white/[0.08] transition-colors"
                                >
                                  <span>Скрыть</span>
                                  <X className="w-3 h-3" />
                                </button>
                              </Tooltip>
                            )
                          )}
                        </div>
                      </div>
                    )
                  })()}

                  {sec.quotaBars.length > 0 && (
                    <SubscriptionQuotaBars
                      bars={sec.quotaBars}
                      styleMode={trafficStyle}
                      onCycleStyle={handleCycleTrafficStyle}
                      primaryLink={sec.quickLinks.find((q) => q.kind === 'telegram') || sec.quickLinks[0]}
                      onOpenLink={(url) => void OpenExternalURL(url)}
                      expireText={sec.expireText}
                      updatedAt={sec.updatedAt}
                    />
                  )}

                  {(sec.description || sec.quickLinks.length > 0) && (
                    <div className="pl-6 pb-1.5 space-y-1.5 pt-1.5 border-t border-white/[0.08]">
                      {sec.description && (
                        <div className="space-y-1">
                          <p
                            className={`text-[11px] text-[#94A3B8] leading-relaxed break-words whitespace-pre-line select-text ${
                              descExpanded ? '' : 'line-clamp-3'
                            }`}
                          >
                            {sec.description}
                          </p>
                          {descIsLong && (
                            <button
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation()
                                setExpandedDescIds((prev) => ({ ...prev, [sec.id]: !descExpanded }))
                              }}
                              className="text-[10px] font-mono text-[#00FFFF] hover:underline"
                            >
                              {descExpanded ? 'Свернуть описание' : 'Развернуть полностью'}
                            </button>
                          )}
                        </div>
                      )}
                      {sec.quickLinks.length > 0 && (
                        <div className="flex flex-wrap items-center gap-1.5">
                          {sec.quickLinks.map((ql) => (
                            <Tooltip key={ql.url} content={`Открыть ${ql.url}`}>
                              <button
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation()
                                  void OpenExternalURL(ql.url).catch((err: unknown) =>
                                    pushToast({ kind: 'error', message: err instanceof Error ? err.message : 'Не удалось открыть ссылку' }),
                                  )
                                }}
                                className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-[#1E1E1E] hover:border-[#00FFFF]/40 border border-[#262626] text-[10px] text-[#EDEDED] transition-colors"
                              >
                                {renderQuickLinkIcon(ql.kind)}
                                <span>{ql.label}</span>
                              </button>
                            </Tooltip>
                          ))}
                        </div>
                      )}
                    </div>
                  )}
                </div>

                {/* Collapsible Server Rows: unmount when collapsed so hidden rows are never tab-focusable or in DOM */}
                {!isCollapsed && (
                  <div className="overflow-hidden divide-y divide-[#262626]">
                    {sec.items.length === 0 ? (
                      <div className="py-4 px-4 text-center text-[11px] text-[#94A3B8]">
                        Нет локаций по выбранному фильтру.
                      </div>
                    ) : (
                      sec.items.map((p) => {
                        const active = p.id === activeProfileId
                        const accent = p.style?.accent || ''
                        const probe = probeResults[p.id]
                        const ov = overrides[p.id]
                        const rawDisplayName = ov?.customName || stripFlagEmojis(p.name)
                        const displayName = secShowIP
                          ? rawDisplayName
                          : rawDisplayName.replace(/\b(?:\d{1,3}\.){3}\d{1,3}(?::\d{1,5})?\b/g, '•••.•••.•••.•••')
                        const rowReason = (probe?.healthReason || '').toLowerCase()
                        const isHardDeadRow = Boolean(
                          probe &&
                            !probe.tcpFallbackOk &&
                            probe.quickStatus !== QuickStatus.QuickStatusOK &&
                            probe.quickStatus !== QuickStatus.QuickStatusDegraded &&
                            probe.quickStatus !== QuickStatus.QuickStatusUnknown &&
                            (rowReason.includes('refused') ||
                              rowReason.includes('tls_handshake_fail') ||
                              rowReason.includes('config_invalid') ||
                              rowReason.includes('unsupported_transport') ||
                              rowReason.includes('xray_missing')),
                        )
                        // NEVER dim ambiguous "Таймаут замера" or working rows; only dim confirmed hard errors.
                        const isDead = Boolean(isHardDeadRow)
                        const anonCheck = isMaxAnon ? maxAnonChecks[p.id] : undefined
                        const isBlockedByMaxAnon = Boolean(isMaxAnon && anonCheck && !anonCheck.allowed)
                        const protoBlockReason = getProfileProtocolBlockReason(p)
                        const isPolicyBlocked = isBlockedByMaxAnon || Boolean(protoBlockReason)
                        const ownerLockedCustom = isProfileCustomizationLockedByOwner(p)
                        const ownerLockedExport = isProfileExportLockedByOwner(p)
                        const isDragTarget = dragOverId === p.id && dragId !== p.id
                        const isRenaming = renamingId === p.id

                        return (
                          <React.Fragment key={p.id}>
                            <LocationDivider style={p.style} />
                            <div
                              draggable={Boolean(onReorder) && !isRenaming && !ownerLockedCustom}
                              onDragStart={() => {
                                if (!ownerLockedCustom) setDragId(p.id)
                              }}
                              onDragOver={(e) => {
                                if (onReorder && !ownerLockedCustom) {
                                  e.preventDefault()
                                  if (dragOverId !== p.id) setDragOverId(p.id)
                                }
                              }}
                              onDragLeave={() => {
                                if (dragOverId === p.id) setDragOverId(null)
                              }}
                              onDragEnd={() => {
                                setDragId(null)
                                setDragOverId(null)
                              }}
                              onDrop={() => {
                                if (!ownerLockedCustom) void handleDropOn(p.id)
                              }}
                              onClick={() => onSelect(p.id)}
                              onDoubleClick={() => {
                                if (isPolicyBlocked) {
                                  onSelect(p.id)
                                  return
                                }
                                if (onConnectProfile) onConnectProfile(p.id)
                              }}
                              onContextMenu={(e) => {
                                e.preventDefault()
                                e.stopPropagation()
                                openServerContextMenu(e.clientX, e.clientY, p, displayName)
                              }}
                              role="button"
                              tabIndex={0}
                              aria-disabled={isPolicyBlocked}
                              aria-label={`${displayName}, ${formatProtocolLabel(p)}${secShowIP ? `, ${p.address}` : ''}${isPolicyBlocked ? ' (недоступно)' : ''}`}
                              onKeyDown={(e) => {
                                if (e.target !== e.currentTarget || isRenaming) return
                                if (e.key === 'Enter') {
                                  e.preventDefault()
                                  e.stopPropagation()
                                  if (isPolicyBlocked) {
                                    onSelect(p.id)
                                  } else if (onConnectProfile) {
                                    onConnectProfile(p.id)
                                  } else {
                                    onSelect(p.id)
                                  }
                                } else if (e.key === ' ') {
                                  e.preventDefault()
                                  e.stopPropagation()
                                  onSelect(p.id)
                                }
                              }}
                              style={
                                accent && !isPolicyBlocked
                                  ? {
                                      borderLeftWidth: '2px',
                                      borderLeftColor: accent,
                                    }
                                  : undefined
                              }
                              className={`vt-server-row relative group px-3 lg:px-4 py-2 grid items-center gap-3 transition-colors duration-150 ${
                                showProtocolColumn
                                  ? 'grid-cols-[minmax(0,1fr)_auto_36px] sm:grid-cols-[minmax(0,1fr)_minmax(130px,185px)_minmax(160px,auto)_48px] xl:grid-cols-[minmax(0,1fr)_minmax(175px,230px)_minmax(180px,auto)_52px]'
                                  : 'grid-cols-[minmax(0,1fr)_auto_36px] sm:grid-cols-[minmax(0,1fr)_minmax(160px,auto)_48px] xl:grid-cols-[minmax(0,1fr)_minmax(180px,auto)_52px]'
                              } ${
                                isPolicyBlocked
                                  ? 'opacity-45 grayscale bg-[#0A0C10] cursor-not-allowed hover:bg-[#11141B]'
                                  : isDead
                                    ? 'opacity-50 cursor-pointer'
                                    : 'cursor-pointer'
                              } ${
                                !isPolicyBlocked && active
                                  ? 'vt-row-surface-active border-l-2 border-l-[var(--valtis-primary)]'
                                  : !isPolicyBlocked
                                    ? 'vt-row-surface'
                                    : ''
                              } ${isDragTarget ? 'border-t-2 border-t-[#00FFFF]' : ''}`}
                            >
                              {/* Col 1: Flag + Name + IP + compact tags */}
                              <div className="flex items-center gap-2.5 min-w-0">
                                {onReorder && !ownerLockedCustom && (
                                  <GripVertical
                                    className="w-3.5 h-3.5 text-[#5A5A5A] opacity-0 group-hover:opacity-100 cursor-grab shrink-0 -ml-1.5"
                                    strokeWidth={1.5}
                                  />
                                )}
                                {showFlags && (
                                  <Tooltip
                                    content={
                                      ownerLockedCustom
                                        ? `${countryNameRu(p.country)} · смена иконки запрещена владельцем ключа`
                                        : `${countryNameRu(p.country)} · ${displayName} (клик для смены иконки)`
                                    }
                                  >
                                    <button
                                      type="button"
                                      disabled={ownerLockedCustom}
                                      aria-label={`Изменить флаг или иконку для ${displayName}`}
                                      onClick={(e) => {
                                        e.stopPropagation()
                                        if (!ownerLockedCustom) onOpenIconPicker(p)
                                      }}
                                      className="shrink-0 rounded hover:opacity-85 transition-opacity disabled:cursor-default"
                                    >
                                      <ServerIcon country={p.country} customIcon={p.customIcon} size="sm" />
                                    </button>
                                  </Tooltip>
                                )}

                                <div className="min-w-0 flex-1">
                                  {isRenaming ? (
                                    <input
                                      autoFocus
                                      value={renameDraft}
                                      onClick={(e) => e.stopPropagation()}
                                      onChange={(e) => setRenameDraft(e.target.value)}
                                      onBlur={() => void commitInlineRename(p)}
                                      onKeyDown={(e) => {
                                        e.stopPropagation()
                                        if (e.key === 'Enter') void commitInlineRename(p)
                                        if (e.key === 'Escape') setRenamingId(null)
                                      }}
                                      aria-label="Новое имя локации"
                                      className="w-full px-1.5 py-0.5 rounded bg-[#0A0A0A] border border-[#00FFFF] text-[12px] text-[#EDEDED] focus:outline-none"
                                    />
                                  ) : (
                                    <div className="flex items-center gap-1.5 min-w-0">
                                      <span
                                        className={`text-[13px] truncate ${
                                          isPolicyBlocked ? 'text-[#94A3B8]' : 'text-[#EDEDED]'
                                        } ${cardFontClass(p.style?.font)}`}
                                      >
                                        {displayName}
                                      </span>
                                      {isBlockedByMaxAnon && (
                                        <span className="shrink-0 inline-flex items-center gap-1 text-[9px] font-mono px-1.5 py-0.5 rounded bg-white/[0.06] border border-white/15 text-[#94A3B8]">
                                          <Lock className="w-2.5 h-2.5 shrink-0" strokeWidth={1.8} />
                                          <span>
                                            {anonCheck?.code === 'auto_mode_blocked'
                                              ? 'Авто выкл'
                                              : 'Не скрывает IP'}
                                          </span>
                                        </span>
                                      )}
                                      {!isBlockedByMaxAnon && protoBlockReason && (
                                        <span className="shrink-0 inline-flex items-center gap-1 text-[9px] font-mono px-1.5 py-0.5 rounded bg-[#F59E0B]/10 border border-[#F59E0B]/30 text-[#FBBF24]">
                                          <Lock className="w-2.5 h-2.5 shrink-0" strokeWidth={1.8} />
                                          <span>Запрещено</span>
                                        </span>
                                      )}
                                      {isPolicyBlocked && (
                                        <InfoButton
                                          tone="warn"
                                          heading={
                                            isBlockedByMaxAnon
                                              ? 'Локация отключена в Максимальной анонимности'
                                              : 'Протокол запрещен владельцем ключа'
                                          }
                                          body={
                                            isBlockedByMaxAnon
                                              ? `${anonCheck?.reason || 'Локация не скрывает реальный IP.'}\n\nКак разблокировать: нажмите «Вернуть Стандартный режим» в баннере выше или откройте Настройки -> Безопасность.`
                                              : protoBlockReason
                                          }
                                          side="top"
                                        />
                                      )}
                                      {ov?.group && (
                                        <span className="shrink-0 text-[10px] font-mono px-1 rounded bg-[#1E1E1E] text-[#8A8A8A] border border-[#262626]">
                                          {ov.group}
                                        </span>
                                      )}
                                      {(ov?.tags || []).map((t) => (
                                        <span key={t} className="shrink-0 text-[10px] font-mono text-[#00FFFF]">
                                          #{t}
                                        </span>
                                      ))}
                                      {p.style?.badge && (
                                        <span
                                          className="shrink-0 text-[9px] font-mono uppercase px-1 py-0.5 rounded border"
                                          style={{
                                            color: accent || '#00FFFF',
                                            borderColor: '#262626',
                                          }}
                                        >
                                          {p.style.badge}
                                        </span>
                                      )}
                                      {bestServerId && p.id === bestServerId && !isDead && !isPolicyBlocked && (
                                        <span className="shrink-0 text-[9px] font-mono px-1 py-0.5 rounded bg-[#1E1E1E] text-[#22C55E] border border-[#262626]">
                                          best
                                        </span>
                                      )}
                                    </div>
                                  )}
                                  <div className="text-[11px] font-mono text-[#94A3B8] truncate flex items-center gap-1.5">
                                    <span className="truncate">
                                      {secShowIP
                                        ? p.address
                                        : sec.hideServerIp
                                          ? 'IP скрыт владельцем ключа'
                                          : '•••.•••.•••.•••'}
                                    </span>
                                    {showProtocolColumn && (
                                      <span className={`sm:hidden shrink-0 text-[10px] ${isAegisProfile(p) ? 'text-[#00FFFF]' : 'text-[#B8C6D8]'}`}>
                                        · {formatProtocolLabel(p)}
                                      </span>
                                    )}
                                  </div>
                                </div>
                              </div>

                              {/* Col 2: Protocol with rich tooltip (strictly clipped inside cell so it NEVER overlaps Col 3) */}
                              {showProtocolColumn && (
                                <div className="hidden sm:block min-w-0 overflow-hidden">
                                  <Tooltip content={protocolDescription(p)}>
                                    <div
                                      className={`flex items-center gap-1.5 min-w-0 max-w-full text-[11px] font-mono ${
                                        isAegisProfile(p) ? 'text-[#00FFFF]' : 'text-[#B8C6D8]'
                                      }`}
                                    >
                                      {isAegisProfile(p) ? (
                                        <Shield className="w-3.5 h-3.5 text-[#00FFFF] shrink-0" strokeWidth={1.5} />
                                      ) : (
                                        <Zap className="w-3.5 h-3.5 text-[#94A3B8] shrink-0" strokeWidth={1.5} />
                                      )}
                                      <span className="truncate">{formatProtocolLabel(p)}</span>
                                    </div>
                                  </Tooltip>
                                </div>
                              )}

                              {/* Col 3: Latency + Method Label + Health Dot */}
                              <div className="flex items-center justify-end min-w-0 shrink-0">
                                <PingTest
                                  result={probe}
                                  protocol={isAegisProfile(p) ? 'valtis-aegis' : p.protocol}
                                  displayStyle={pingDisplayStyle}
                                  errorStyle={pingErrorStyle}
                                  hideIp={!secShowIP}
                                  disableRefresh={busyPing}
                                  quickRunning={Boolean(busyPing && runningProfileIds?.[p.id])}
                                  refreshing={Boolean(refreshingIds?.[p.id])}
                                  nowMs={nowMs}
                                  fullProgress={fullProbeState?.[p.id]}
                                  onClick={() => onOpenProbeDetails(p)}
                                  onRefresh={() =>
                                    void (onPingSingleProfile
                                      ? onPingSingleProfile(p.id)
                                      : useServersStore.getState().startQuickPingForProfile(p.id, true))
                                  }
                                />
                              </div>

                              {/* Col 4: Hover Quick Copy + Context Menu trigger */}
                              <div className="relative flex items-center justify-end gap-0.5">
                                {!ownerLockedExport && p.rawUri ? (
                                  <Tooltip content="Копировать VPN-ключ (URI)" shortcut="Ctrl+C">
                                    <button
                                      type="button"
                                      aria-label={`Копировать конфиг ${displayName}`}
                                      onClick={(e) => {
                                        e.stopPropagation()
                                        void copyWithToast(p.rawUri, 'конфиг')
                                      }}
                                      className="p-1 rounded text-[#94A3B8] hover:text-[#00FFFF] hover:bg-[#262626] opacity-0 group-hover:opacity-100 focus:opacity-100 transition-opacity"
                                    >
                                      <Copy className="w-3.5 h-3.5" strokeWidth={1.5} />
                                    </button>
                                  </Tooltip>
                                ) : ownerLockedExport ? (
                                  <Tooltip content="Копирование ключа отключено владельцем подписки">
                                    <span className="p-1 text-[#F59E0B]/70 opacity-60">
                                      <Lock className="w-3 h-3" strokeWidth={1.6} />
                                    </span>
                                  </Tooltip>
                                ) : null}

                                <Tooltip content="Действия с сервером (ПКМ)">
                                  <button
                                    type="button"
                                    aria-label={`Действия с сервером ${displayName}`}
                                    onClick={(e) => {
                                      e.stopPropagation()
                                      const rect = e.currentTarget.getBoundingClientRect()
                                      openServerContextMenu(rect.right - 208, rect.bottom + 4, p, displayName)
                                    }}
                                    className="p-1 rounded text-[#94A3B8] hover:text-[#EDEDED] hover:bg-[#262626] opacity-80 group-hover:opacity-100 focus:opacity-100 transition-opacity"
                                  >
                                    <MoreHorizontal className="w-4 h-4" strokeWidth={1.5} />
                                  </button>
                                </Tooltip>
                              </div>
                            </div>
                          </React.Fragment>
                        )
                      })
                    )}
                  </div>
                )}
              </div>
            )
          })
        )}
      </div>

      {/* Portal Right-Click Context Menu (V4.3) */}
      <ContextMenu
        open={ctxMenu.open}
        x={ctxMenu.x}
        y={ctxMenu.y}
        items={ctxMenu.items}
        onClose={() => setCtxMenu((prev) => ({ ...prev, open: false }))}
      />

      {/* Delete Subscription Confirmation Modal */}
      <ConfirmModal
        open={Boolean(confirmDeleteSub)}
        heading={`Удалить подписку «${confirmDeleteSub?.title || ''}»?`}
        description="Все локации этой подписки будут перемещены в 7-дневный архив, откуда их можно восстановить в любой момент."
        confirmLabel="Удалить в архив"
        onConfirm={() => {
          const target = confirmDeleteSub
          setConfirmDeleteSub(null)
          if (target && onDeleteSubscription) {
            if (subFilter === target.id) setSubFilter('ALL')
            void onDeleteSubscription(target.id)
          }
        }}
        onCancel={() => setConfirmDeleteSub(null)}
      />

      {/* Reset Subscription Customizations ("Вернуть всё как в ключе") Confirmation Modal */}
      <ConfirmModal
        open={Boolean(confirmResetSub)}
        heading={`Вернуть всё как в ключе для «${confirmResetSub?.title || ''}»?`}
        description="Все ваши переименования локаций, свои иконки, стили карточек, формат срока и пользовательские теги этой подписки будут сброшены к оригинальным значениям из ключа."
        confirmLabel="Вернуть как в ключе"
        onConfirm={() => {
          const target = confirmResetSub
          setConfirmResetSub(null)
          if (target && onResetSubCustomizations) {
            void onResetSubCustomizations(target.id)
          }
        }}
        onCancel={() => setConfirmResetSub(null)}
      />

      {/* QR Code Scanner / Generator / Encrypted Link Modal */}
      <QRModal
        open={qrState.open}
        initialMode={qrState.mode}
        profile={qrState.profile}
        onClose={() => setQrState((prev) => ({ ...prev, open: false }))}
      />

      {/* Raw sing-box Outbound JSON Editor Modal */}
      <RawJSONModal open={Boolean(rawJsonTarget)} profile={rawJsonTarget} onClose={() => setRawJsonTarget(null)} />
    </section>
  )
}
