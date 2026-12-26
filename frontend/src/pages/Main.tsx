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
import { useAppearanceStore } from '../stores/useAppearanceStore'
import { useConnectionStore } from '../stores/useConnectionStore'
import { useServersStore } from '../stores/useServersStore'
import { useSettingsStore } from '../stores/useSettingsStore'
import { pushToast } from '../stores/useToastStore'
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
  const metricLatencyMs = useConnectionStore((s) => s.metrics?.latencyMs ?? 0)
  const metricLastError = useConnectionStore((s) => s.metrics?.lastError ?? '')
  const busy = useConnectionStore((s) => s.busy)
  const error = useConnectionStore((s) => s.error)
  const connect = useConnectionStore((s) => s.connect)
  const disconnect = useConnectionStore((s) => s.disconnect)
  const appearance = useAppearanceStore((s) => s.appearance)
  const appearanceLoaded = useAppearanceStore((s) => s.loaded)
  const [isMdViewport, setIsMdViewport] = useState(() =>
    typeof window !== 'undefined' ? window.matchMedia('(min-width: 768px)').matches : true,
  )

  useEffect(() => {
    if (typeof window === 'undefined') return
    const mq = window.matchMedia('(min-width: 768px)')
    const onChange = () => setIsMdViewport(mq.matches)
    onChange()
    mq.addEventListener('change', onChange)
    return () => mq.removeEventListener('change', onChange)
  }, [])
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

  useEffect(() => {
    void (async () => {
      try {
        const [nodes, subSt, isAuto, cs, ts, ew, sh] = await Promise.all([
          GetServerPool(),
          GetSubscriptionHealth(),
          IsAutoModeActive().catch(() => false),
          GetLocationCustomizations().catch(() => null),
          GetTunnelStatus().catch(() => null),
          GetExternalVPNWarning().catch(() => null),
          GetShieldSummary().catch(() => null),
        ])
        const best = (nodes || []).find((n) => n.bestNow)
        setBestServerId(best?.id || '')
        setAutoMode(Boolean(isAuto))
        if (cs) setCustomSnap(cs)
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
        if (subSt && subSt.state !== 'idle') {
          setSubHealthText(lang === 'en' ? subSt.summaryEn : subSt.summaryRu)
        }
      } catch {
        // Ignore outside Wails runtime
      }
    })()
  }, [profiles.length, activeProfileId, status?.state, lang])

  // Re-check external VPN adapters/processes and tunnel status when user returns to VALTIS window
  useEffect(() => {
    const onFocus = () => {
      void GetExternalVPNWarning().then((ew) => setExtWarn(ew)).catch(() => {})
      void GetTunnelStatus().then((ts) => { if (ts) setTunnelStatus(ts) }).catch(() => {})
    }
    window.addEventListener('focus', onFocus)
    return () => window.removeEventListener('focus', onFocus)
  }, [])

  const isLTEName = (name: string) =>
    /(?:^|[^a-zа-яё0-9])(lte|лте|4g|5g|моб|mobile)(?:[^a-zа-яё0-9]|$)|белые списки|белый список|whitelist|cellular/i.test(
      name || '',
    )
  const activeProfile = useMemo(() => {
    const exact = profiles.find((p) => p.id === activeProfileId)
    if (exact) return exact
    return profiles.find((p) => !isLTEName(p.name)) || null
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
  // Keep connection errors on the left panel; subscription/import errors render cleanly inside ServerList (zero duplicate red boxes)
  const activeError = error || metricLastError || ''

  const handleToggle = async () => {
    if (isConnected) {
      await disconnect()
      return
    }
    if (activeProfile) {
      playSoundEffect('connect')
      await connect(activeProfile.id)
    } else {
      pushToast({ kind: 'warn', message: 'Добавьте подписку или ключ, чтобы подключиться' })
    }
  }

  const handleConnectSpecific = async (id: string) => {
    setAutoMode(false)
    await selectProfile(id)
    playSoundEffect('connect')
    await connect(id)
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
    } catch {
      pushToast({ kind: 'error', message: 'Не удалось переименовать локацию' })
    }
  }

  const activeName = activeProfile ? stripFlagEmojis(activeProfile.name) : ''
  const activeLatency =
    activeProbe && activeProbe.latencyMs >= 0
      ? activeProbe.subMs && activeProbe.latencyMs === 0
        ? '<1ms'
        : `${activeProbe.latencyMs}ms`
      : metricLatencyMs > 0
        ? `${metricLatencyMs}ms`
        : ''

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

  return (
    <div className="flex-1 grid grid-cols-1 grid-rows-[auto_minmax(0,1fr)] md:grid-rows-1 md:grid-cols-[276px_minmax(0,1fr)] lg:grid-cols-[312px_minmax(0,1fr)] xl:grid-cols-[348px_minmax(0,1fr)] min-h-0 overflow-hidden bg-[#090B0E] vt-page-enter">
      {/* Left 3D/2D Connection Control Stage (reflows cleanly above ServerList on <768px split-screen) */}
      <aside className="border-b md:border-b-0 md:border-r border-white/[0.08] flex flex-col justify-between min-h-0 max-h-[42vh] md:max-h-none overflow-y-auto bg-[#0B0E13] p-3 lg:p-4 gap-2.5 lg:gap-3">
        {/* 1. Compact Bordered Collapsible 3D / 2D Self-Hosted Route Map (lazy-loaded ONLY when enabled & visible) */}
        {appearanceLoaded && appearance.showRouteMap !== false && isMdViewport && (
          <div>
            <Suspense
              fallback={
                <div className="h-[132px] rounded-xl bg-[#11151B] border border-white/[0.08] flex items-center justify-center text-[11px] font-mono text-[#64748B]">
                  Загрузка карты...
                </div>
              }
            >
              <LazyRouteMapStage
                countryCode={activeProfile?.country}
                serverName={activeName}
                latencyText={activeLatency}
                state={connState}
              />
            </Suspense>
          </div>
        )}

        {/* 2. Sculpted 3D Connect Actuator + Concise Active Node Pill */}
        <div className="shrink-0 flex flex-col items-center text-center py-0.5">
          <ConnectButton
            state={connState}
            busy={busy}
            hasError={Boolean(activeError)}
            onToggle={() => void handleToggle()}
          />

          <div className="mt-3.5 w-full vt-panel rounded-xl px-3.5 py-2.5 flex items-center justify-between gap-2.5 text-left">
            {activeProfile ? (
              <>
                <div className="flex items-center gap-2.5 min-w-0">
                  <ServerIcon country={activeProfile.country} customIcon={activeProfile.customIcon} size="sm" />
                  <div className="min-w-0">
                    <div className="flex items-center gap-1.5 min-w-0">
                      <span className="text-xs font-semibold text-[#F8FAFC] truncate">{activeName}</span>
                      {autoMode && (
                        <span className="shrink-0 text-[9px] font-mono uppercase px-1 py-0.5 rounded bg-valtis-cyan/15 text-valtis-cyan border border-valtis-cyan/30">
                          Auto
                        </span>
                      )}
                    </div>
                    <div className="text-[10px] font-mono text-[#64748B] truncate">
                      <span className={isAegisProfile(activeProfile) ? 'text-[#00FFFF]' : ''}>
                        {formatProtocolLabel(activeProfile)}
                      </span>{' '}
                      · {maskActiveIP ? (activeSubLockedIP ? 'IP скрыт владельцем' : 'IP скрыт') : activeProfile.address}
                    </div>
                  </div>
                </div>
                <span
                  className={`shrink-0 text-[11px] font-mono font-medium tabular-nums transition-opacity duration-200 ${
                    isConnected ? 'text-[#34D399]' : 'text-[#94A3B8]'
                  }`}
                >
                  {activeLatency || '--'}
                </span>
              </>
            ) : (
              <span className="text-xs text-[#64748B] w-full text-center">Добавьте сервер или подписку справа</span>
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

        {/* 3. Live Exit IP & Service Availability + Protection & Tunnel Dock */}
        <div className="shrink-0 space-y-1.5">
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
              <ChevronRight className="w-3.5 h-3.5 text-[#64748B] shrink-0" strokeWidth={1.6} />
            </button>
          </Tooltip>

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
              <span className="text-[10px] font-mono text-[#64748B] shrink-0">Туннель</span>
            </button>
          </Tooltip>
        </div>
      </aside>

      {/* Right Server Table Column */}
      <ServerList
        connected={isConnected}
        showTrafficBar={appearance.showTrafficBar !== false}
        hideServerIps={userHideServerIPs}
        onToggleHideServerIps={async (nextHidden) => {
          try {
            await SetHideServerIPs(nextHidden)
            await syncSettings()
          } catch {}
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
        onSelect={(id) => {
          setAutoMode(false)
          void selectProfile(id)
        }}
        onConnectProfile={(id) => void handleConnectSpecific(id)}
        onQuickRename={handleQuickRename}
        onSelectAuto={() => {
          void (async () => {
            try {
              const bestId = await SelectAutoBestServer()
              if (bestId) {
                setAutoMode(true)
                await useServersStore.getState().sync()
              }
            } catch {}
          })()
        }}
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
          } catch {}
        }}
        onRestoreDeleted={async (ids) => {
          try {
            await RestoreDeletedLocations(ids)
            await useServersStore.getState().sync()
            setCustomSnap(await GetLocationCustomizations())
          } catch {}
        }}
        onOpenProbeDetails={handleOpenProbeDetails}
        onImport={importRaw}
        onRefresh={refreshSubscription}
        activePingMode={probeSettings?.quickPingMode || 'smart_universal'}
        activePingLoadMode={probeSettings?.pingLoadMode || 'default'}
        onPingAll={() => startQuickPingAll(true)}
        onPingWithMode={(mode) => setQuickPingModeAndRun(mode)}
        onPingLoadModeChange={(lm) => setPingLoadMode(lm)}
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
        lang="ru"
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
    </div>
  )
}
