import React, { Suspense, lazy, useEffect, useMemo, useState } from 'react'
import { AlertTriangle, ChevronRight, Globe2, RefreshCw, ShieldCheck } from 'lucide-react'
import {
  CheckServicesAvailability,
  GetExternalVPNWarning,
  GetLocationCustomizations,
  GetServerPool,
  GetShieldSummary,
  GetSubscriptionHealth,
  GetTunnelStatus,
  IsAutoModeActive,
  RestoreDeletedLocations,
  SelectAutoBestServer,
  SetHideServerIPs,
  SetLocationOrder,
  SetLocationOverride,
  SetPrivacyMode,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type {
  ExternalVPNWarning,
  LocationCustomizationSnapshot,
  Profile,
  ServiceCheckReport,
  ShieldSummary,
  Subscription,
} from '../../wailsjs/valtis-next/backend/core/models'
import { KillSwitchSupportLevel, type TunnelStatus } from '../../wailsjs/valtis-next/backend/tunnel/models'
import { AnnouncementModal } from '../components/AnnouncementModal'
import { CardStyleModal } from '../components/CardStyleModal'
import { ConnectButton } from '../components/ConnectButton'
import { IconPickerModal } from '../components/IconPickerModal'
import { LocationMetaModal } from '../components/LocationMetaModal'
import { ProbeDetailsModal } from '../components/ProbeDetailsModal'
import { ServerIcon, stripFlagEmojis } from '../components/ServerIcon'
import { ServerList } from '../components/ServerList'
import { TactileButton } from '../components/ui/Controls'
import { Tooltip } from '../components/ui/Tooltip'
import { useI18n } from '../i18n'
import { resolveInterface, useAppearanceStore } from '../stores/useAppearanceStore'
import { useConnectionStore } from '../stores/useConnectionStore'
import { useServersStore } from '../stores/useServersStore'
import { useSettingsStore } from '../stores/useSettingsStore'
import { pushToast } from '../stores/useToastStore'
import { evaluateProfileForMaxAnonymity, getSubOwnerLabel } from '../utils/privacyFilter'
import { formatProtocolLabel, isAegisProfile } from '../utils/protocolLabel'
import { playSoundEffect } from '../utils/sounds'

const LazyRouteMapStage = lazy(() =>
  import('../components/RouteMapStage').then((m) => ({ default: m.RouteMapStage })),
)

interface MainPageProps {
  onOpenAdvanced: (tab?: string, subId?: string) => void
}

export const MainPage: React.FC<MainPageProps> = ({ onOpenAdvanced }) => {
  // Granular selectors: 1.5s byte/speed metric ticks NEVER trigger MainPage/ServerList re-renders!
  const status = useConnectionStore((s) => s.status)
  const connectedProfileId = useConnectionStore((s) => s.connectedProfileId)
  const metricLatencyMs = useConnectionStore((s) => s.metrics?.latencyMs ?? 0)
  const metricLastError = useConnectionStore((s) => s.metrics?.lastError ?? '')
  const metricKillSwitchLocked = useConnectionStore((s) => Boolean(s.metrics?.killSwitchLocked))
  const busy = useConnectionStore((s) => s.busy)
  const error = useConnectionStore((s) => s.error)
  const connect = useConnectionStore((s) => s.connect)
  const disconnect = useConnectionStore((s) => s.disconnect)
  const appearance = useAppearanceStore((s) => s.appearance)
  const appearanceLoaded = useAppearanceStore((s) => s.loaded)
  const ui = useMemo(() => resolveInterface(appearance), [appearance])
  const {
    profiles,
    subscriptions,
    manualPinned,
    manualCollapsed,
    busySubId,
    activeProfileId,
    device,
    protocolFilter,
    probeResults,
    refreshingIds,
    runningProfileIds,
    streamingLayers,
    fullProbeState,
    speedTestingIds,
    probeProgress,
    probeSettings,
    busyImport,
    busyPing,
    initialLoading,
    error: serverError,
    notice,
    importRaw,
    refreshSubscription,
    refreshSingleSub,
    deleteSubscription,
    toggleSubPin,
    toggleSubCollapse,
    setAllSubsCollapsed,
    setSubscriptionOrder,
    setSubscriptionTags,
    startQuickPingAll,
    startQuickPingForSubscription,
    startQuickPingForProfile,
    runAvailabilityOnce,
    selectPingModeOnly,
    setQuickPingModeAndRun,
    setPingLoadMode,
    forceRefreshAll,
    cancelQuickPing,
    startFullProbe,
    cancelFullProbe,
    runSpeedTest,
    selectProfile,
    deleteProfile,
    setCustomIcon,
    setSubscriptionIcon,
    setSubscriptionExpiryDisplay,
    setSubUpdatesState,
    resetSubCustomizations,
    setProfileStyle,
    setProtocolFilter,
  } = useServersStore()

  const { lang } = useI18n()
  const settings = useSettingsStore((s) => s.settings)
  const syncSettings = useSettingsStore((s) => s.sync)
  const [iconTarget, setIconTarget] = useState<Profile | null>(null)
  const [subIconTarget, setSubIconTarget] = useState<Subscription | null>(null)
  const [announceModalSubId, setAnnounceModalSubId] = useState<string>('')
  const [styleTarget, setStyleTarget] = useState<Profile | null>(null)
  const [metaTarget, setMetaTarget] = useState<Profile | null>(null)
  const [customSnap, setCustomSnap] = useState<LocationCustomizationSnapshot | null>(null)
  const [probeTarget, setProbeTarget] = useState<Profile | null>(null)
  const [bestServerId, setBestServerId] = useState('')
  const [subHealthText, setSubHealthText] = useState('')
  const [autoMode, setAutoMode] = useState(false)
  const [tunnelStatus, setTunnelStatus] = useState<TunnelStatus | null>(null)
  const [extWarn, setExtWarn] = useState<ExternalVPNWarning | null>(null)
  const [shield, setShield] = useState<ShieldSummary | null>(null)
  const [svcCheck, setSvcCheck] = useState<ServiceCheckReport | null>(null)
  const [checkingSvc, setCheckingSvc] = useState(false)
  const [extWarnNotified, setExtWarnNotified] = useState(false)

  const handleCheckServices = async () => {
    setCheckingSvc(true)
    try {
      const rep = await CheckServicesAvailability()
      setSvcCheck(rep)
    } catch {
      pushToast({ kind: 'error', message: 'Не удалось проверить выходной IP и сервисы' })
    } finally {
      setCheckingSvc(false)
    }
  }

  const profilesFingerprint = useMemo(
    () => `${profiles.length}:${profiles.map((p) => p.id).join(',')}:${subscriptions.map((s) => `${s.id}@${s.updatedAt}`).join(',')}`,
    [profiles, subscriptions],
  )

  // Heavy customization/pool snapshot runs ONLY when subscriptions/profiles list changes (never on every row click!)
  useEffect(() => {
    void (async () => {
      try {
        const [nodes, subSt, isAuto, cs] = await Promise.all([
          GetServerPool(),
          GetSubscriptionHealth(),
          IsAutoModeActive().catch(() => false),
          GetLocationCustomizations().catch(() => null),
        ])
        const best = (nodes || []).find((n) => n.bestNow)
        setBestServerId(best?.id || '')
        setAutoMode(Boolean(isAuto))
        if (cs) setCustomSnap(cs)
        if (subSt && subSt.state !== 'idle') {
          setSubHealthText(lang === 'en' ? subSt.summaryEn : subSt.summaryRu)
        }
      } catch {
        // Ignore outside Wails runtime
      }
    })()
  }, [profilesFingerprint, lang])

  // Lightweight tunnel/shield/conflict refresh runs on connection state transitions only
  useEffect(() => {
    void (async () => {
      try {
        const [ts, ew, sh] = await Promise.all([
          GetTunnelStatus().catch(() => null),
          GetExternalVPNWarning().catch(() => null),
          GetShieldSummary().catch(() => null),
        ])
        if (ts) setTunnelStatus(ts)
        setExtWarn(ew)
        if (ew?.detected && !extWarnNotified) {
          setExtWarnNotified(true)
          pushToast({
            kind: 'warn',
            title: 'Обнаружен другой VPN',
            message: ew.message || 'Отключите активный сторонний VPN-клиент, чтобы избежать конфликта туннеля.',
            action: { label: 'Диагностика', onClick: () => onOpenAdvanced('tunnel') },
          })
        }
        if (sh) setShield(sh)
      } catch {
        // Ignore outside Wails runtime
      }
    })()
  }, [status?.state])

  // Re-check external VPN adapters/processes and tunnel status when user returns to VALTIS window
  useEffect(() => {
    const onFocus = () => {
      void GetExternalVPNWarning().then((ew) => setExtWarn(ew)).catch(() => {})
      void GetTunnelStatus().then((ts) => { if (ts) setTunnelStatus(ts) }).catch(() => {})
    }
    window.addEventListener('focus', onFocus)
    return () => window.removeEventListener('focus', onFocus)
  }, [])

  const isLTEProfile = (p: Profile) => {
    const ovTags = customSnap?.overrides?.[p.id]?.tags
    if (Array.isArray(ovTags) && ovTags.some((tg) => /^(lte|лте|mobile|cellular|белые\s*списки)$/i.test((tg || '').trim()))) {
      return true
    }
    if (p.style?.badge && /^(lte|лте|4g\+?|5g\+?)$/i.test(p.style.badge.trim())) {
      return true
    }
    return /(?:^|[^a-zа-яё0-9])(lte\d*|лте\d*|4g\+?|\d*5g\+?|моб(?:ил[а-яё]*)?|mobile|mts|мтс|билайн|beeline|мегафон|megafon|теле2|tele2|yota|йота|t2)(?:[^a-zа-яё0-9]|$)|бел(?:ые|ых|ым|ый)\s+спис(?:ки|ков|кам|ок)|whitelist|cellular/i.test(
      p.name || '',
    )
  }
  const activeProfile = useMemo(() => {
    const exact = profiles.find((p) => p.id === activeProfileId)
    if (exact) return exact
    const firstSubId = profiles[0]?.subId || ''
    const inSameSub = firstSubId ? profiles.find((p) => p.subId === firstSubId && !isLTEProfile(p)) : undefined
    return inSameSub || profiles.find((p) => !isLTEProfile(p)) || null
  }, [profiles, activeProfileId])
  const activeSubLockedIP = useMemo(() => {
    if (!activeProfile?.subId) return false
    const sub = subscriptions.find((s) => s.id === activeProfile.subId)
    return Boolean(sub?.hideServerIp)
  }, [activeProfile?.subId, subscriptions])
  const userHideServerIPs = settings?.hideServerIps !== false
  const maskActiveIP = activeSubLockedIP || userHideServerIPs
  const activeProbe = activeProfile ? probeResults[activeProfile.id] : undefined

  const handleOpenProbeDetails = (p: Profile) => {
    setProbeTarget(p)
    void startFullProbe(p.id, false)
  }

  const connState = status?.state || 'IDLE'
  const isConnected = connState === 'CONNECTED'
  const isConnecting = connState === 'CONNECTING' || connState === 'RECONNECTING' || busy
  const privacyMode = (settings?.privacyMode || 'standard').toLowerCase()
  const isMaxAnon = privacyMode === 'maximum'
  const locationClickAction = (settings?.locationClickAction || 'switch_when_connected').toLowerCase()
  // Keep connection errors on the left panel; subscription/import errors render cleanly inside ServerList (zero duplicate red boxes)
  const activeError = error || metricLastError || ''

  // Auto-open AnnouncementModal when ANY subscription has an unread MANDATORY announcement from the key owner!
  const mandatoryUnreadSub = useMemo(() => {
    return subscriptions.find((s) => {
      if (!s.updates || s.updates.length === 0) return false
      const hasUnread = Boolean(s.updatesHash && s.updatesHash !== s.updatesReadHash)
      if (!hasUnread) return false
      return s.updates.some((u) => Boolean(u.mandatory || u.priority === 'mandatory'))
    })
  }, [subscriptions])

  const activeAnnounceSub = useMemo(() => {
    if (announceModalSubId) {
      const explicit = subscriptions.find((s) => s.id === announceModalSubId)
      if (explicit && explicit.updates && explicit.updates.length > 0) return explicit
    }
    return mandatoryUnreadSub || null
  }, [announceModalSubId, subscriptions, mandatoryUnreadSub])

  const handleDisableMaxAnonymity = async () => {
    try {
      const res = await SetPrivacyMode('standard')
      await syncSettings()
      pushToast({ kind: 'info', title: 'Стандартный режим включен', message: res.summary })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось переключить режим приватности' })
    }
  }

  const handleToggle = async () => {
    if (isConnected || isConnecting || metricKillSwitchLocked) {
      await disconnect()
      return
    }
    if (activeProfile) {
      if (isMaxAnon) {
        const chk = evaluateProfileForMaxAnonymity(activeProfile)
        if (!chk.allowed) {
          pushToast({
            kind: 'warn',
            title: 'Заблокировано Макс. анонимностью',
            message: chk.reason,
            action: { label: 'Настройки', onClick: () => onOpenAdvanced('security') },
          })
          return
        }
      }
      playSoundEffect('connect')
      await connect(activeProfile.id)
    } else {
      pushToast({ kind: 'warn', message: 'Добавьте подписку или ключ, чтобы подключиться' })
    }
  }

  const handleConnectSpecific = async (id: string) => {
    const target = profiles.find((p) => p.id === id)
    if (target && isMaxAnon) {
      const chk = evaluateProfileForMaxAnonymity(target)
      if (!chk.allowed) {
        pushToast({
          kind: 'warn',
          title: 'Заблокировано Макс. анонимностью',
          message: chk.reason,
          action: { label: 'Снять в Настройках', onClick: () => onOpenAdvanced('security') },
        })
        return
      }
    }
    const wasAlreadyConnected = isConnected
    const isSameRunning = wasAlreadyConnected && (connectedProfileId || activeProfileId) === id
    if (isSameRunning) {
      return
    }
    setAutoMode(false)
    await selectProfile(id)
    playSoundEffect(wasAlreadyConnected ? 'switch' : 'connect')
    if (wasAlreadyConnected && target) {
      pushToast({
        kind: 'info',
        title: 'Переключение локации',
        message: `Подключаем: ${stripFlagEmojis(target.name)}`,
        durationMs: 2600,
      })
    }
    await connect(id)
  }

  const handleRowClick = (id: string) => {
    const target = profiles.find((p) => p.id === id)
    if (target && isMaxAnon) {
      const chk = evaluateProfileForMaxAnonymity(target)
      if (!chk.allowed) {
        pushToast({
          kind: 'warn',
          title: 'Локация недоступна в Макс. анонимности',
          message: `${chk.reason} Чтобы вернуть все локации, переключите режим в Настройках -> Безопасность.`,
          action: { label: 'Открыть Безопасность', onClick: () => onOpenAdvanced('security') },
        })
        return
      }
    }
    if (locationClickAction === 'always_connect') {
      void handleConnectSpecific(id)
      return
    }
    if (locationClickAction === 'switch_when_connected' && isConnected) {
      void handleConnectSpecific(id)
      return
    }
    setAutoMode(false)
    void selectProfile(id)
  }

  const handleHighlightOnly = (id: string) => {
    setAutoMode(false)
    void selectProfile(id)
  }

  const handleImportAndConnect = async (raw: string): Promise<boolean> => {
    const prevIds = new Set(useServersStore.getState().profiles.map((p) => p.id))
    const ok = await importRaw(raw)
    if (!ok) return false
    const nextState = useServersStore.getState()
    const fresh = nextState.profiles.filter((p) => !prevIds.has(p.id))
    const pool = fresh.length > 0 ? fresh : nextState.profiles
    const pick =
      pool.find((p) => !isLTEProfile(p) && (!isMaxAnon || evaluateProfileForMaxAnonymity(p).allowed)) ||
      pool.find((p) => !isMaxAnon || evaluateProfileForMaxAnonymity(p).allowed) ||
      nextState.profiles.find((p) => p.id === nextState.activeProfileId) ||
      pool[0]
    if (pick) {
      await handleConnectSpecific(pick.id)
    }
    return true
  }

  const handleQuickRename = async (profile: Profile, nextName: string) => {
    const existing = customSnap?.overrides?.[profile.id]
    try {
      const updated = await SetLocationOverride(profile.id, {
        customName: nextName.trim(),
        tags: existing?.tags || [],
        group: existing?.group || '',
      })
      setCustomSnap(updated)
      pushToast({ kind: 'info', message: nextName.trim() ? `Переименовано: ${nextName.trim()}` : 'Имя сброшено к исходному' })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось переименовать локацию' })
    }
  }

  const connectedProfile = useMemo(() => {
    if ((isConnected || isConnecting) && connectedProfileId) {
      return profiles.find((p) => p.id === connectedProfileId) || activeProfile
    }
    return activeProfile
  }, [isConnected, isConnecting, connectedProfileId, profiles, activeProfile])
  const connectedSubLockedIP = useMemo(() => {
    if (!connectedProfile?.subId) return false
    const sub = subscriptions.find((s) => s.id === connectedProfile.subId)
    return Boolean(sub?.hideServerIp)
  }, [connectedProfile?.subId, subscriptions])
  const maskConnectedIP = connectedSubLockedIP || userHideServerIPs
  const sanitizeDisplayName = (raw: string, maskIp: boolean): string => {
    const clean = stripFlagEmojis(raw || '')
    if (!maskIp) return clean
    return clean.replace(/\b(?:\d{1,3}\.){3}\d{1,3}(?::\d{1,5})?\b/g, '•••.•••.•••.•••')
  }
  const mapServerName = connectedProfile ? sanitizeDisplayName(connectedProfile.name, maskConnectedIP) : ''
  const mapProbe = connectedProfile ? probeResults[connectedProfile.id] : undefined
  const mapLatency =
    mapProbe && mapProbe.latencyMs >= 0
      ? mapProbe.subMs && mapProbe.latencyMs === 0
        ? '<1ms'
        : `${mapProbe.latencyMs}ms`
      : metricLatencyMs > 0
        ? `${metricLatencyMs}ms`
        : ''
  const activeLatency =
    activeProbe && activeProbe.latencyMs >= 0
      ? activeProbe.subMs && activeProbe.latencyMs === 0
        ? '<1ms'
        : `${activeProbe.latencyMs}ms`
      : metricLatencyMs > 0
        ? `${metricLatencyMs}ms`
        : ''

  // Codex #8: Single shared eligible-profile set for map hub aggregation AND map country click selection
  const mapEligibleProfiles = useMemo(() => {
    const subMap = new Map(subscriptions.map((s) => [s.id, s]))
    return profiles.filter((p) => {
      if (isMaxAnon && !evaluateProfileForMaxAnonymity(p).allowed) return false
      if (p.subId) {
        const sub = subMap.get(p.subId)
        const allowed = sub?.ownerPolicy?.allowedProtocols
        if (allowed && allowed.length > 0) {
          const proto = (p.protocol || '').toLowerCase()
          const matches = allowed.some((a) => {
            const norm = a.trim().toLowerCase()
            return norm === proto || (norm === 'ss' && proto === 'shadowsocks') || (norm === 'hy2' && proto === 'hysteria2')
          })
          if (!matches) return false
        }
      }
      return true
    })
  }, [profiles, subscriptions, isMaxAnon])

  const tunnelModeUpper = (tunnelStatus?.activeMode || status?.mode || 'mixed')
    .replace('system_proxy', 'SYSPROXY')
    .toUpperCase()
  const tunnelPortText =
    tunnelModeUpper === 'TUN'
      ? '· valtis-tun0'
      : tunnelStatus?.systemProxyApplied && tunnelStatus?.activePorts?.http
        ? `:${tunnelStatus.activePorts.http} · WinINET`
        : tunnelStatus?.activePorts?.socks5
          ? `:${tunnelStatus.activePorts.socks5}`
          : ''

  const bottomDotColor = isConnected
    ? tunnelStatus?.killSwitchSupport === KillSwitchSupportLevel.KillSwitchFull
      ? 'bg-[#10B981]'
      : 'bg-valtis-cyan'
    : isConnecting
      ? 'bg-[#F59E0B]'
      : 'bg-[#64748B]'

  const stageProfile = isConnected || isConnecting ? connectedProfile : activeProfile
  const stageName = stageProfile ? sanitizeDisplayName(stageProfile.name, isConnected || isConnecting ? maskConnectedIP : maskActiveIP) : ''
  const stageLatency = isConnected || isConnecting ? mapLatency || activeLatency : activeLatency
  const stageSubtitle =
    connState === 'CONNECTED'
      ? 'Подключено'
      : connState === 'RECONNECTING'
        ? 'Переподключение...'
        : isConnecting
          ? 'Подключение...'
          : 'Выбрано'

  return (
    <div className="flex-1 grid grid-cols-1 grid-rows-[auto_minmax(0,1fr)] md:grid-rows-1 md:grid-cols-[276px_minmax(0,1fr)] lg:grid-cols-[312px_minmax(0,1fr)] xl:grid-cols-[348px_minmax(0,1fr)] min-h-0 overflow-hidden bg-transparent vt-page-enter">
      {/* Left Connection Control Stage: Optical Minimalist vs Full Pro */}
      <aside
        data-blur="true"
        className={
          ui.minimal
            ? 'vt-min-stage border-b md:border-b-0 md:border-r border-white/[0.08] min-h-0 max-h-[38vh] md:max-h-none vt-shell vt-glass'
            : 'border-b md:border-b-0 md:border-r border-white/[0.08] flex flex-col justify-between min-h-0 max-h-[42vh] md:max-h-none overflow-y-auto vt-shell vt-glass p-3 lg:p-4 gap-2.5 lg:gap-3'
        }
      >
        {/* 1. Compact Bordered Collapsible 3D / 2D Self-Hosted Route Map (Pro mode, lazy-loaded ONLY when enabled) */}
        {appearanceLoaded && ui.routeMap && (
          <div>
            <Suspense
              fallback={
                <div className="h-[132px] rounded-xl bg-[#11151B] border border-white/[0.08] flex items-center justify-center text-[11px] font-mono text-[#B8C6D8]">
                  Загрузка карты...
                </div>
              }
            >
              <LazyRouteMapStage
                countryCode={connectedProfile?.country}
                serverName={mapServerName}
                latencyText={mapLatency}
                state={connState}
                profiles={mapEligibleProfiles}
                probeResults={probeResults}
                onSelectCountry={(iso2) => {
                  const target = (iso2 || '').toUpperCase()
                  if (!target) return
                  const candidates = mapEligibleProfiles.filter(
                    (p) => (p.country || '').toUpperCase() === target,
                  )
                  if (candidates.length === 0) {
                    pushToast({
                      kind: 'warn',
                      message: isMaxAnon
                        ? `Локации в стране ${target} недоступны в режиме Максимальной анонимности.`
                        : `В ваших ключах нет доступных локаций для страны ${target}.`,
                    })
                    return
                  }
                  const workingLatency = (id: string): number => {
                    const pr = probeResults[id]
                    if (!pr) return 999999
                    if (pr.quickStatus === 'timeout' || pr.quickStatus === 'error') return 999999
                    if (typeof pr.latencyMs !== 'number' || !Number.isFinite(pr.latencyMs) || pr.latencyMs < 0) {
                      return 999999
                    }
                    if (pr.latencyMs === 0 && pr.quickStatus !== 'ok' && pr.locationAlive !== true) {
                      return 999999
                    }
                    return pr.latencyMs
                  }
                  candidates.sort((a, b) => workingLatency(a.id) - workingLatency(b.id))
                  handleRowClick(candidates[0].id)
                }}
              />
            </Suspense>
          </div>
        )}

        {/* 2. Sculpted 3D Connect Actuator + Active Location Card + Critical Alerts */}
        <div className={ui.minimal ? 'vt-min-core flex flex-col items-center text-center' : 'shrink-0 flex flex-col items-center text-center py-0.5'}>
          <div className={ui.minimal ? 'vt-min-mobile-row' : 'w-full flex flex-col items-center'}>
            <ConnectButton
              state={connState}
              busy={busy}
              hasError={Boolean(activeError)}
              onToggle={() => void handleToggle()}
            />

            {ui.minimal ? (
              <div className="vt-min-location flex-1 md:flex-none vt-panel rounded-xl px-3.5 py-3 flex items-center justify-between gap-2.5 text-left">
                {stageProfile ? (
                  <>
                    <div className="flex items-center gap-3 min-w-0">
                      <ServerIcon country={stageProfile.country} customIcon={stageProfile.customIcon} size="md" />
                      <div className="min-w-0">
                        <div className="flex items-center gap-1.5 min-w-0">
                          <span className="text-[13px] font-semibold text-[#F8FAFC] truncate">{stageName}</span>
                          {autoMode && (
                            <span className="shrink-0 text-[9px] font-mono uppercase px-1 py-0.5 rounded bg-valtis-cyan/15 text-valtis-cyan border border-valtis-cyan/30">
                              Auto
                            </span>
                          )}
                        </div>
                        <div
                          className={`text-[11px] mt-0.5 truncate ${
                            isConnected
                              ? 'text-[#34D399]'
                              : isConnecting
                                ? 'text-[var(--valtis-primary)]'
                                : 'text-[#B8C6D8]'
                          }`}
                        >
                          {stageSubtitle}
                        </div>
                      </div>
                    </div>
                    <span
                      className={`shrink-0 text-xs font-mono font-medium tabular-nums transition-opacity duration-200 ${
                        isConnected ? 'text-[#34D399]' : 'text-[#C4CFDD]'
                      }`}
                    >
                      {stageLatency || '--'}
                    </span>
                  </>
                ) : (
                  <span className="text-xs text-[#B8C6D8] w-full text-center">Выберите или добавьте локацию справа</span>
                )}
              </div>
            ) : (
              <div className="mt-3.5 w-full vt-panel rounded-xl px-3.5 py-2.5 flex items-center justify-between gap-2.5 text-left">
                {stageProfile ? (
                  <>
                    <div className="flex items-center gap-2.5 min-w-0">
                      <ServerIcon country={stageProfile.country} customIcon={stageProfile.customIcon} size="sm" />
                      <div className="min-w-0">
                        <div className="flex items-center gap-1.5 min-w-0">
                          <span className="text-xs font-semibold text-[#F8FAFC] truncate">{stageName}</span>
                          {autoMode && (
                            <span className="shrink-0 text-[9px] font-mono uppercase px-1 py-0.5 rounded bg-valtis-cyan/15 text-valtis-cyan border border-valtis-cyan/30">
                              Auto
                            </span>
                          )}
                        </div>
                        <div className="text-[10px] font-mono text-[#B8C6D8] truncate">
                          <span className={isAegisProfile(stageProfile) ? 'text-[#00FFFF]' : ''}>
                            {formatProtocolLabel(stageProfile)}
                          </span>{' '}
                          · {(isConnected || isConnecting ? maskConnectedIP : maskActiveIP) ? ((isConnected || isConnecting ? connectedSubLockedIP : activeSubLockedIP) ? 'IP скрыт владельцем' : 'IP скрыт') : stageProfile.address}
                        </div>
                      </div>
                    </div>
                    <span
                      className={`shrink-0 text-[11px] font-mono font-medium tabular-nums transition-opacity duration-200 ${
                        isConnected ? 'text-[#34D399]' : 'text-[#C4CFDD]'
                      }`}
                    >
                      {stageLatency || '--'}
                    </span>
                  </>
                ) : (
                  <span className="text-xs text-[#B8C6D8] w-full text-center">Добавьте сервер или подписку справа</span>
                )}
              </div>
            )}
          </div>

          {extWarn?.detected && (
            <button
              type="button"
              onClick={() => onOpenAdvanced('tunnel')}
              className="mt-2.5 w-full px-3 py-2 rounded-lg bg-[#F59E0B]/10 border border-[#F59E0B]/40 text-left text-[11px] text-[#FBBF24] hover:bg-[#F59E0B]/15 transition-colors flex items-start gap-2"
            >
              <AlertTriangle className="w-3.5 h-3.5 shrink-0 mt-0.5" strokeWidth={1.6} />
              <span className="leading-snug">{extWarn.message}</span>
            </button>
          )}

          {metricKillSwitchLocked && !isConnected && (
            <div className="mt-2.5 w-full text-left text-[11px] px-3 py-2.5 rounded-lg bg-[#F59E0B]/15 border border-[#F59E0B]/50 text-[#FDE68A] space-y-2">
              <div className="font-medium flex items-center gap-1.5">
                <AlertTriangle className="w-3.5 h-3.5 shrink-0" strokeWidth={1.7} />
                <span>Kill Switch удерживает блокировку сети после обрыва</span>
              </div>
              <div className="flex flex-wrap items-center gap-1.5">
                <TactileButton variant="primary" size="xs" onClick={() => void disconnect()}>
                  Снять блокировку
                </TactileButton>
                {activeProfile && (
                  <TactileButton variant="secondary" size="xs" onClick={() => void connect(activeProfile.id)}>
                    Переподключить
                  </TactileButton>
                )}
              </div>
            </div>
          )}

          {/* Actionable Error State (V4.6) */}
          {activeError && (
            <div className="mt-2.5 w-full text-left text-[11px] px-3 py-2.5 rounded-lg bg-[#EF4444]/10 border border-[#EF4444]/40 text-[#FCA5A5] space-y-2">
              <div className="font-mono break-words leading-snug">{activeError}</div>
              <div className="flex flex-wrap items-center gap-1.5">
                <TactileButton variant="secondary" size="xs" onClick={() => onOpenAdvanced('tunnel')}>
                  Диагностика
                </TactileButton>
                {activeProfile && (
                  <TactileButton variant="accent" size="xs" onClick={() => void handleToggle()}>
                    Повторить
                  </TactileButton>
                )}
              </div>
            </div>
          )}
        </div>

        {/* 3. Bottom Dock: Compact Tunnel Pill in Minimalist vs Full Service/Shield/Tunnel Dock in Pro */}
        {ui.minimal ? (
          <Tooltip content={tunnelStatus?.killSwitchWarning || `Режим туннеля: ${tunnelModeUpper}. Нажмите для настройки`} side="top">
            <button
              type="button"
              aria-label={`Настройки туннеля (${tunnelModeUpper})`}
              onClick={() => onOpenAdvanced('tunnel')}
              className="vt-btn vt-btn-secondary vt-min-tunnel self-center"
            >
              <span className={`w-2 h-2 rounded-full shrink-0 ${bottomDotColor}`} />
              <span className="text-[11px] font-mono text-[#E2E8F0]">{tunnelModeUpper}</span>
              <ChevronRight className="w-3.5 h-3.5 text-[#B8C6D8] shrink-0" strokeWidth={1.7} />
            </button>
          </Tooltip>
        ) : (
          <div className="shrink-0 space-y-1.5">
            {ui.serviceChecks && (
              <div className="vt-panel rounded-lg px-3 py-2 space-y-1.5">
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-1.5 min-w-0">
                    <Globe2 className="w-3.5 h-3.5 text-valtis-cyan shrink-0" strokeWidth={1.6} />
                    <span className="text-[11px] font-mono text-[#E2E8F0] truncate">
                      {svcCheck?.exitIp
                        ? `${svcCheck.exitIp}${svcCheck.countryCode ? ` · ${svcCheck.countryCode}` : ''}`
                        : 'Выходной IP и сервисы'}
                    </span>
                  </div>
                  <Tooltip content="Проверить реальный Exit IP, YouTube, Discord, ChatGPT и Telegram" side="top">
                    <button
                      type="button"
                      disabled={checkingSvc}
                      aria-label="Проверить выходной IP и сервисы"
                      onClick={() => void handleCheckServices()}
                      className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-white/[0.06] hover:bg-valtis-cyan/15 border border-white/10 text-[10px] font-mono text-valtis-cyan disabled:opacity-50 shrink-0"
                    >
                      <RefreshCw className={`w-3 h-3 ${checkingSvc ? 'animate-spin' : ''}`} strokeWidth={1.7} />
                      <span>{checkingSvc ? '...' : 'Тест'}</span>
                    </button>
                  </Tooltip>
                </div>
                {svcCheck && svcCheck.services && svcCheck.services.length > 0 && (
                  <div className="grid grid-cols-2 gap-1 pt-0.5">
                    {svcCheck.services.map((item) => (
                      <div
                        key={item.id}
                        className="flex items-center justify-between gap-1 px-1.5 py-0.5 rounded bg-black/35 border border-white/[0.06] text-[10px] font-mono"
                      >
                        <span className="flex items-center gap-1 text-[#CBD5E1] truncate">
                          <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${item.ok ? 'bg-[#34D399]' : 'bg-[#EF4444]'}`} />
                          {item.name}
                        </span>
                        <span className={item.ok ? 'text-[#34D399]' : 'text-[#FCA5A5]'}>
                          {item.ok ? `${item.latencyMs}ms` : 'ERR'}
                        </span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}

            {ui.protectionDock && (
              <Tooltip content="Настройки защиты рукопожатия uTLS, 16 КБ ТСПУ/РКН и ON/OFF Guard" side="top">
                <button
                  type="button"
                  aria-label="Открыть настройки защиты ТСПУ"
                  onClick={() => onOpenAdvanced('security')}
                  className="vt-btn vt-btn-secondary w-full px-3 py-2 rounded-lg justify-between text-left"
                >
                  <div className="flex items-center gap-2 min-w-0">
                    <ShieldCheck
                      className={`w-3.5 h-3.5 shrink-0 ${
                        shield?.handshakeShield && shield?.anti16kbGuard ? 'text-[#34D399]' : 'text-[#F59E0B]'
                      }`}
                      strokeWidth={1.6}
                    />
                    <span className="text-[11px] font-mono text-[#CBD5E1] truncate">
                      {shield?.summaryText || 'ON/OFF · uTLS · 16KB · DNS'}
                    </span>
                  </div>
                  <ChevronRight className="w-3.5 h-3.5 text-[#B8C6D8] shrink-0" strokeWidth={1.6} />
                </button>
              </Tooltip>
            )}

            {ui.tunnelDock && (
              <Tooltip content={tunnelStatus?.killSwitchWarning || 'Открыть настройки туннеля и 9-шаговую диагностику'} side="top">
                <button
                  type="button"
                  aria-label="Открыть настройки туннеля"
                  onClick={() => onOpenAdvanced('tunnel')}
                  className="vt-btn vt-btn-secondary w-full px-3 py-2 rounded-lg justify-between text-left"
                >
                  <div className="flex items-center gap-2 min-w-0">
                    <span className={`w-2 h-2 rounded-full shrink-0 ${bottomDotColor}`} />
                    <span className="text-[11px] font-mono text-[#E2E8F0] truncate">
                      {tunnelModeUpper}
                      {tunnelPortText ? ` ${tunnelPortText}` : ''}
                    </span>
                  </div>
                  <span className="text-[10px] font-mono text-[#B8C6D8] shrink-0">Туннель</span>
                </button>
              </Tooltip>
            )}
          </div>
        )}
      </aside>

      {/* Right Server Table Column */}
      <ServerList
        expanded={ui.expanded}
        connected={isConnected}
        showTrafficBar={ui.trafficBar}
        hideServerIps={userHideServerIPs}
        onToggleHideServerIps={async (nextHidden) => {
          try {
            await SetHideServerIPs(nextHidden)
            await syncSettings()
            await useServersStore.getState().sync()
          } catch (e: unknown) {
            pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось изменить скрытие IP' })
          }
        }}
        profiles={profiles}
        subscriptions={subscriptions}
        manualPinned={manualPinned}
        manualCollapsed={manualCollapsed}
        busySubId={busySubId}
        activeProfileId={activeProfileId}
        autoMode={autoMode}
        bestServerId={bestServerId}
        subHealthText={subHealthText}
        protocolFilter={protocolFilter}
        probeResults={probeResults}
        refreshingIds={refreshingIds}
        runningProfileIds={runningProfileIds}
        fullProbeState={fullProbeState}
        probeProgress={probeProgress}
        autoDisableDead={probeSettings?.autoDisableDead ?? false}
        problemLocationAction={probeSettings?.problemLocationAction || 'off'}
        maxVisibleLatencyMs={probeSettings?.maxVisibleLatencyMs || 1000}
        filterHighPing={Boolean(probeSettings?.filterHighPing)}
        filterUnavailable={Boolean(probeSettings?.filterUnavailable)}
        filterNoPing={Boolean(probeSettings?.filterNoPing)}
        customSnap={customSnap}
        busyImport={busyImport}
        busyPing={busyPing}
        initialLoading={initialLoading}
        hwidText={device?.hwid}
        error={serverError}
        notice={notice}
        onSelect={handleRowClick}
        onHighlightOnly={handleHighlightOnly}
        onConnectProfile={(id) => void handleConnectSpecific(id)}
        onQuickRename={handleQuickRename}
        onSelectAuto={() => {
          if (isMaxAnon) {
            pushToast({
              kind: 'warn',
              title: 'Автовыбор заблокирован',
              message: 'В режиме Максимальной анонимности все авто-режимы отключены. Выберите зарубежную локацию вручную или верните Стандартный режим.',
              action: { label: 'Настройки', onClick: () => onOpenAdvanced('security') },
            })
            return
          }
          void (async () => {
            try {
              const bestId = await SelectAutoBestServer()
              if (bestId) {
                setAutoMode(true)
                await useServersStore.getState().sync()
                if (isConnected) {
                  playSoundEffect('switch')
                  await useConnectionStore.getState().sync()
                }
              }
            } catch (e: unknown) {
              pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось выбрать лучшую локацию' })
            }
          })()
        }}
        privacyMode={privacyMode === 'maximum' ? 'maximum' : 'standard'}
        locationClickAction={
          locationClickAction === 'select_only' || locationClickAction === 'always_connect'
            ? locationClickAction
            : 'switch_when_connected'
        }
        pingErrorStyle={(appearance.pingErrorStyle as 'question' | 'na') || 'question'}
        announcementBadgeStyle={(appearance.announcementBadgeStyle as 'exclamation' | 'count' | 'dot') || 'exclamation'}
        showProtocolColumn={ui.protocolColumn}
        showFlags={ui.flags}
        onDisableMaxAnonymity={handleDisableMaxAnonymity}
        onOpenSettingsTab={(tab, subId) => onOpenAdvanced(tab, subId)}
        onOpenAnnouncements={(sub) => setAnnounceModalSubId(sub.id)}
        onDelete={(id) => void deleteProfile(id)}
        onToggleSubPin={toggleSubPin}
        onToggleSubCollapse={toggleSubCollapse}
        onSetAllSubsCollapsed={setAllSubsCollapsed}
        onReorderSubscriptions={setSubscriptionOrder}
        onUpdateSubscriptionTags={setSubscriptionTags}
        onOpenSecurityTab={(subId) => onOpenAdvanced('security', subId)}
        onRefreshSingleSub={refreshSingleSub}
        onPingSingleSub={(subId) => startQuickPingForSubscription(subId, true)}
        onDeleteSubscription={async (subId) => {
          await deleteSubscription(subId)
          try {
            setCustomSnap(await GetLocationCustomizations())
          } catch {}
        }}
        onFilterChange={setProtocolFilter}
        onOpenIconPicker={(p) => setIconTarget(p)}
        onOpenSubIconPicker={(sub) => setSubIconTarget(sub)}
        onUpdateSubExpiryDisplay={setSubscriptionExpiryDisplay}
        onSetSubUpdatesState={setSubUpdatesState}
        onResetSubCustomizations={async (subId) => {
          await resetSubCustomizations(subId)
          try {
            setCustomSnap(await GetLocationCustomizations())
          } catch {}
        }}
        onOpenStylePicker={(p) => setStyleTarget(p)}
        onOpenMetaEditor={(p) => setMetaTarget(p)}
        onReorder={async (ids) => {
          try {
            await SetLocationOrder(ids)
            await useServersStore.getState().sync()
            setCustomSnap(await GetLocationCustomizations())
          } catch (e: unknown) {
            pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось сохранить порядок локаций' })
          }
        }}
        onRestoreDeleted={async (ids) => {
          try {
            await RestoreDeletedLocations(ids)
            await useServersStore.getState().sync()
            setCustomSnap(await GetLocationCustomizations())
          } catch (e: unknown) {
            pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось восстановить локации из архива' })
          }
        }}
        onOpenProbeDetails={handleOpenProbeDetails}
        onImport={importRaw}
        onImportAndConnect={handleImportAndConnect}
        onRefresh={refreshSubscription}
        activePingMode={probeSettings?.quickPingMode || 'clash_unified'}
        activePingLoadMode={probeSettings?.pingLoadMode || 'default'}
        pingDisplayStyle={appearance.pingDisplayStyle || 'exact_source'}
        customPingUrl={probeSettings?.customPingUrl || ''}
        onPingAll={() => startQuickPingAll(true)}
        onRunAvailabilityOnce={() => runAvailabilityOnce()}
        onSelectPingModeOnly={(mode) => selectPingModeOnly(mode)}
        onPingWithMode={(mode) => setQuickPingModeAndRun(mode)}
        onPingLoadModeChange={(lm) => setPingLoadMode(lm)}
        onPingDisplayStyleChange={(st) => void useAppearanceStore.getState().update({ pingDisplayStyle: st })}
        onPingSingleProfile={(id) => startQuickPingForProfile(id, true)}
        onForceRefreshPing={forceRefreshAll}
        onCancelPing={cancelQuickPing}
      />

      <IconPickerModal
        open={Boolean(iconTarget || subIconTarget)}
        heading={subIconTarget ? subIconTarget.name || 'Подписка' : iconTarget?.name || ''}
        subtitle={
          subIconTarget
            ? 'PNG (с прозрачностью), JPG, WebP, SVG или флаг для шапки подписки'
            : undefined
        }
        autoCountry={subIconTarget ? 'GL' : iconTarget?.country || 'GL'}
        currentIcon={subIconTarget ? subIconTarget.customIcon || '' : iconTarget?.customIcon || ''}
        lang={lang === 'en' ? 'en' : 'ru'}
        onSelect={async (icon) => {
          if (subIconTarget) {
            await setSubscriptionIcon(subIconTarget.id, icon)
          } else if (iconTarget) {
            await setCustomIcon(iconTarget.id, icon)
          }
        }}
        onClose={() => {
          setIconTarget(null)
          setSubIconTarget(null)
        }}
      />

      <CardStyleModal
        open={Boolean(styleTarget)}
        profile={styleTarget}
        onSave={async (id, st) => {
          await setProfileStyle(id, st)
        }}
        onClose={() => setStyleTarget(null)}
      />

      <LocationMetaModal
        open={Boolean(metaTarget)}
        profile={metaTarget}
        current={metaTarget ? customSnap?.overrides?.[metaTarget.id] : undefined}
        groups={customSnap?.groups || []}
        onSave={async (id, ov) => {
          const updated = await SetLocationOverride(id, ov)
          setCustomSnap(updated)
        }}
        onClose={() => setMetaTarget(null)}
      />

      <ProbeDetailsModal
        open={Boolean(probeTarget)}
        profile={probeTarget}
        hideIp={Boolean(
          probeTarget &&
            (userHideServerIPs ||
              (probeTarget.subId && subscriptions.find((s) => s.id === probeTarget.subId)?.hideServerIp)),
        )}
        result={probeTarget ? probeResults[probeTarget.id] : undefined}
        streamedLayers={probeTarget ? streamingLayers[probeTarget.id] : undefined}
        fullProgress={probeTarget ? fullProbeState[probeTarget.id] : undefined}
        speedTesting={Boolean(probeTarget && speedTestingIds[probeTarget.id])}
        onReprobe={async (id) => {
          await startFullProbe(id, true)
        }}
        onCancel={async (id) => {
          await cancelFullProbe(id)
        }}
        onSpeedTest={async (id) => {
          await runSpeedTest(id)
        }}
        onClose={() => setProbeTarget(null)}
      />

      <AnnouncementModal
        open={Boolean(activeAnnounceSub)}
        subId={activeAnnounceSub?.id || ''}
        subTitle={activeAnnounceSub?.name || 'Подписка'}
        ownerName={activeAnnounceSub ? getSubOwnerLabel(activeAnnounceSub) : ''}
        planLabel={activeAnnounceSub?.ownerPolicy?.planLabel || ''}
        cards={activeAnnounceSub?.updates || []}
        mandatory={Boolean(activeAnnounceSub?.updates?.some((u) => u.mandatory || u.priority === 'mandatory'))}
        hasUnread={Boolean(activeAnnounceSub?.updatesHash && activeAnnounceSub.updatesHash !== activeAnnounceSub.updatesReadHash)}
        onAcknowledge={async (subId, hideAfter) => {
          await setSubUpdatesState(subId, hideAfter, true)
          setAnnounceModalSubId('')
        }}
        onClose={() => setAnnounceModalSubId('')}
      />
    </div>
  )
}
