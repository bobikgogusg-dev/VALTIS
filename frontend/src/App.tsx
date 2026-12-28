import { Component, type ErrorInfo, type ReactNode, Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Events } from '@wailsio/runtime'
import { ArrowLeft, HelpCircle, Image as ImageIcon, Search, Settings, ShieldCheck } from 'lucide-react'
import { version } from '../package.json'
import {
  GetTunnelStatus,
  RequestAppQuit,
  SetLanguage,
} from '../wailsjs/valtis-next/backend/core/coreservice'
import type { TunnelStatus } from '../wailsjs/valtis-next/backend/tunnel/models'
import valtisLogoPng from './assets/branding/valtis-logo.png'
import { BeginnerGuideModal } from './components/BeginnerGuideModal'
import { BrandingProvider, useBranding } from './components/BrandingProvider'
import { CommandPalette } from './components/CommandPalette'
import { ConfirmModal } from './components/ConfirmModal'
import { stripFlagEmojis } from './components/ServerIcon'
import { StatusBar } from './components/StatusBar'
import { Toaster } from './components/Toaster'
import { WallpaperStage } from './components/WallpaperStage'
import { WALLPAPER_COUNT_2D, WALLPAPER_COUNT_3D, WALLPAPER_PRESETS } from './data/wallpapers'
import { TactileButton } from './components/ui/Controls'
import { Tooltip } from './components/ui/Tooltip'
import { I18nProvider, useI18n } from './i18n'
import { MainPage } from './pages/Main'

const loadAdvancedPage = () =>
  import('./pages/Advanced').then((m) => ({ default: m.AdvancedPage }))

interface LazyErrorBoundaryProps {
  onBack: () => void
  onRetry: () => void
  children: ReactNode
}

interface LazyErrorBoundaryState {
  hasError: boolean
}

class LazyPageErrorBoundary extends Component<LazyErrorBoundaryProps, LazyErrorBoundaryState> {
  state: LazyErrorBoundaryState = { hasError: false }

  static getDerivedStateFromError(): Partial<LazyErrorBoundaryState> {
    return { hasError: true }
  }

  componentDidCatch(_err: Error, _info: ErrorInfo) {}

  render() {
    if (this.state.hasError) {
      return (
        <div className="flex-1 flex flex-col items-center justify-center gap-3 bg-[#090B0E] p-6 text-center">
          <div className="text-sm font-medium text-[#F8FAFC]">Не удалось загрузить экран настроек</div>
          <div className="text-xs text-[#94A3B8]">Попробуйте повторить загрузку или вернуться на главный экран.</div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => {
                this.setState({ hasError: false })
                this.props.onRetry()
              }}
              className="vt-btn vt-btn-primary px-3 py-1.5 text-xs rounded-lg"
            >
              Повторить
            </button>
            <button
              type="button"
              onClick={() => {
                this.setState({ hasError: false })
                this.props.onBack()
              }}
              className="vt-btn vt-btn-secondary px-3 py-1.5 text-xs rounded-lg"
            >
              На главную
            </button>
          </div>
        </div>
      )
    }
    return <div className="flex-1 flex flex-col min-h-0">{this.props.children}</div>
  }
}
import { resolveInterface, useAppearanceStore, type UIMode } from './stores/useAppearanceStore'
import { useConnectionStore } from './stores/useConnectionStore'
import { useNotificationsStore } from './stores/useNotificationsStore'
import { useServersStore } from './stores/useServersStore'
import { useSettingsStore } from './stores/useSettingsStore'
import { pushToast, type ToastKind } from './stores/useToastStore'
import { playSoundEffect } from './utils/sounds'

function mapBackendToastKind(kind?: string): ToastKind {
  switch ((kind || '').toLowerCase()) {
    case 'connect':
    case 'success':
      return 'success'
    case 'error':
      return 'error'
    case 'warning':
    case 'warn':
    case 'degradation':
      return 'warn'
    case 'copy':
      return 'copy'
    default:
      return 'info'
  }
}

function AppShell() {
  const [page, setPage] = useState<'main' | 'advanced'>('main')
  const aboutPending = useRef(false)

  const aboutRef = useCallback((el: HTMLElement | null) => {
    if (!el || !aboutPending.current) return
    aboutPending.current = false
    el.focus({ preventScroll: true })
    el.scrollIntoView({
      block: 'nearest',
      behavior: 'instant',
    })
  }, [])

  useEffect(() => {
    if (page === 'main') {
      aboutPending.current = false
    }
  }, [page])
  const [advancedInitialTab, setAdvancedInitialTab] = useState<string>('security')
  const [advancedInitialSubId, setAdvancedInitialSubId] = useState<string>('')
  const [advNavSeq, setAdvNavSeq] = useState(0)
  const [advRetryKey, setAdvRetryKey] = useState(0)
  const LazyAdvancedPage = useMemo(() => lazy(loadAdvancedPage), [advRetryKey])
  const [paletteOpen, setPaletteOpen] = useState(false)
  const [guideOpen, setGuideOpen] = useState(false)
  const [confirmQuitOpen, setConfirmQuitOpen] = useState(false)
  const [tunnelStatus, setTunnelStatus] = useState<TunnelStatus | null>(null)
  const appearance = useAppearanceStore((s) => s.appearance)
  const updateAppearance = useAppearanceStore((s) => s.update)
  const syncAppearance = useAppearanceStore((s) => s.sync)
  const syncNotifications = useNotificationsStore((s) => s.sync)
  const ui = useMemo(() => resolveInterface(appearance), [appearance])

  const { brand, providerState } = useBranding()
  const { t } = useI18n()
  const status = useConnectionStore((s) => s.status)
  const metrics = useConnectionStore((s) => s.metrics)
  const connect = useConnectionStore((s) => s.connect)
  const disconnect = useConnectionStore((s) => s.disconnect)
  const syncConn = useConnectionStore((s) => s.sync)
  const syncLive = useConnectionStore((s) => s.syncLive)

  const profiles = useServersStore((s) => s.profiles)
  const activeProfileId = useServersStore((s) => s.activeProfileId)
  const probeResults = useServersStore((s) => s.probeResults)
  const syncServers = useServersStore((s) => s.sync)
  const initProbeEvents = useServersStore((s) => s.initProbeEvents)
  const refreshSubscription = useServersStore((s) => s.refreshSubscription)
  const importRaw = useServersStore((s) => s.importRaw)
  const startQuickPingAll = useServersStore((s) => s.startQuickPingAll)
  const selectProfile = useServersStore((s) => s.selectProfile)
  const settings = useSettingsStore((s) => s.settings)
  const syncSettings = useSettingsStore((s) => s.sync)

  const openAdvancedTab = useCallback((tab = 'security', subId = '') => {
    setAdvancedInitialTab(tab)
    setAdvancedInitialSubId(subId)
    setAdvNavSeq((n) => n + 1)
    setPage('advanced')
  }, [])

  const handleSelectUiMode = useCallback(
    async (mode: UIMode) => {
      if ((appearance.uiMode || 'minimal') === mode) return
      const ok = await updateAppearance({ uiMode: mode })
      if (!ok) {
        pushToast({ kind: 'error', message: 'Не удалось сохранить режим интерфейса' })
      }
    },
    [appearance.uiMode, updateAppearance],
  )

  const isConnected = status?.state === 'CONNECTED'
  const isConnecting = status?.state === 'CONNECTING' || status?.state === 'RECONNECTING'

  const isLTEProfile = (p: { name?: string; tags?: string[]; isLte?: boolean }) => {
    if (p.isLte) return true
    if (Array.isArray(p.tags) && p.tags.some((tg) => /^(lte|лте|mobile|cellular|белые\s*списки)$/i.test((tg || '').trim()))) {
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
    const inSameSub = firstSubId
      ? profiles.find((p) => p.subId === firstSubId && !isLTEProfile(p))
      : undefined
    return inSameSub || profiles.find((p) => !isLTEProfile(p)) || null
  }, [profiles, activeProfileId])
  const activeProbe = activeProfile ? probeResults[activeProfile.id] : undefined

  const handleToggleConnect = useCallback(async () => {
    if (isConnected || isConnecting || metrics?.killSwitchLocked) {
      await disconnect()
      return
    }
    if (activeProfile) {
      playSoundEffect('connect')
      await connect(activeProfile.id)
    } else {
      pushToast({ kind: 'warn', message: 'Нет выбранного сервера. Добавьте подписку или ключ.' })
    }
  }, [isConnected, isConnecting, metrics?.killSwitchLocked, disconnect, connect, activeProfile])

  const handleConnectSpecific = useCallback(
    async (profileId: string) => {
      await selectProfile(profileId)
      playSoundEffect('connect')
      await connect(profileId)
      setPage('main')
    },
    [selectProfile, connect],
  )

  useEffect(() => {
    const unsub = initProbeEvents()
    // Always load notification & settings preferences immediately even when started minimized in tray,
    // so tray auto-connect honors user's sound/notification settings right away.
    void syncSettings()
    void syncNotifications()
    void syncAppearance()

    let mountedSynced = false
    const runInitialSync = () => {
      if (mountedSynced) return
      mountedSynced = true
      void syncConn()
      void syncServers()
    }
    let onMountVis: (() => void) | null = null
    if (!document.hidden) {
      runInitialSync()
    } else {
      onMountVis = () => {
        if (!document.hidden) {
          runInitialSync()
          if (onMountVis) document.removeEventListener('visibilitychange', onMountVis)
        }
      }
      document.addEventListener('visibilitychange', onMountVis)
    }
    return () => {
      if (onMountVis) document.removeEventListener('visibilitychange', onMountVis)
      unsub()
    }
  }, [initProbeEvents, syncConn, syncServers, syncSettings, syncAppearance, syncNotifications])

  useEffect(() => {
    void GetTunnelStatus()
      .then((ts) => setTunnelStatus(ts))
      .catch(() => {})
  }, [status?.state, page])

  // Live traffic speed polling while connected (pauses automatically when minimized/hidden in tray -> 0% idle CPU)
  useEffect(() => {
    if (!isConnected) return
    const tick = () => {
      if (document.hidden) return
      void syncLive()
    }
    const onVis = () => {
      if (!document.hidden) void syncLive()
    }
    const id = window.setInterval(tick, 1500)
    document.addEventListener('visibilitychange', onVis)
    return () => {
      window.clearInterval(id)
      document.removeEventListener('visibilitychange', onVis)
    }
  }, [isConnected, syncLive])

  // Subscribe to backend notifications, tray navigation, and tray connect/disconnect refreshes
  useEffect(() => {
    let offNotif = () => {}
    let offNav = () => {}
    let offState = () => {}
    try {
      offNotif = Events.On('valtis:notification', (ev: unknown) => {
        const raw = (ev as { data?: unknown })?.data
        const item = (Array.isArray(raw) ? raw[0] : raw) as
          | { kind?: string; title?: string; message?: string }
          | undefined
        if (!item?.message) return
        const kind = mapBackendToastKind(item.kind)
        const rawKind = (item.kind || '').toLowerCase()
        if (rawKind === 'disconnect') playSoundEffect('disconnect')
        else if (rawKind === 'subscription') playSoundEffect('subscription')
        else if (rawKind === 'degradation' || rawKind === 'warning' || rawKind === 'warn') playSoundEffect('degradation')
        else if (kind === 'success') playSoundEffect('connected')
        else if (kind === 'error') playSoundEffect('error')
        pushToast({
          kind,
          title: item.title,
          message: item.message,
          action:
            kind === 'error'
              ? { label: 'Диагностика', onClick: () => openAdvancedTab('tunnel') }
              : kind === 'warn'
                ? { label: 'Подробнее', onClick: () => openAdvancedTab('tunnel') }
                : undefined,
        })
      })

      offNav = Events.On('valtis:navigate', (ev: unknown) => {
        const raw = (ev as { data?: unknown })?.data
        const payload = (Array.isArray(raw) ? raw[0] : raw) as { page?: string; tab?: string } | undefined
        if (payload?.page === 'advanced') {
          openAdvancedTab(payload.tab || 'security')
        } else if (payload?.page === 'main') {
          setPage('main')
        }
      })

      offState = Events.On('valtis:state-refresh', () => {
        void syncConn()
        void syncServers()
      })
    } catch {}
    return () => {
      offNotif()
      offNav()
      offState()
    }
  }, [openAdvancedTab, syncConn, syncServers])

  // V4.4 Global Keyboard Shortcuts bound ONCE via ref (zero re-bind churn on state ticks)
  const shortcutsRef = useRef({
    handleToggleConnect,
    refreshSubscription,
    isConnected,
    isConnecting,
    page,
    paletteOpen,
    guideOpen,
    confirmQuitOpen,
  })
  shortcutsRef.current = {
    handleToggleConnect,
    refreshSubscription,
    isConnected,
    isConnecting,
    page,
    paletteOpen,
    guideOpen,
    confirmQuitOpen,
  }

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const cur = shortcutsRef.current
      const anyModalOpen = cur.guideOpen || cur.paletteOpen || cur.confirmQuitOpen
      if (anyModalOpen) {
        if (e.key === 'Escape') {
          if (cur.confirmQuitOpen) setConfirmQuitOpen(false)
          else if (cur.paletteOpen) setPaletteOpen(false)
          else if (cur.guideOpen) setGuideOpen(false)
        }
        return
      }

      const ctrl = e.ctrlKey || e.metaKey
      const keyLower = e.key.toLowerCase()
      const targetTag = ((e.target as HTMLElement | null)?.tagName || '').toLowerCase()
      const isEditable =
        targetTag === 'input' ||
        targetTag === 'textarea' ||
        targetTag === 'select' ||
        Boolean((e.target as HTMLElement | null)?.isContentEditable)

      if (ctrl && keyLower === 'k') {
        e.preventDefault()
        setPaletteOpen((v) => !v)
        return
      }
      if (ctrl && e.key === ',') {
        e.preventDefault()
        setPage((p) => (p === 'main' ? 'advanced' : 'main'))
        return
      }
      if (ctrl && e.shiftKey && keyLower === 'c') {
        e.preventDefault()
        void cur.handleToggleConnect()
        return
      }
      if (ctrl && keyLower === 'r' && !isEditable) {
        e.preventDefault()
        void cur.refreshSubscription()
        return
      }
      if (ctrl && keyLower === 'q') {
        e.preventDefault()
        if (cur.isConnected || cur.isConnecting) {
          setConfirmQuitOpen(true)
        } else {
          void RequestAppQuit()
        }
        return
      }
      if (e.key === 'Escape' && cur.page === 'advanced' && !isEditable) {
        setPage('main')
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])

  const displayBrandName = useMemo(() => {
    const mode = (settings?.clientIdentityMode || 'valtis').toLowerCase()
    const custom = (settings?.customClientName || '').trim()
    if (mode === 'happ') return 'Happ'
    if (mode === 'hiddify') return 'Hiddify Next'
    if (mode === 'v2rayn') return 'v2rayN'
    if (mode === 'clash') return 'Clash Meta'
    if (mode === 'singbox') return 'sing-box'
    if (mode === 'custom' && custom) {
      const idx = custom.search(/[/ (]/)
      return idx > 0 ? custom.slice(0, idx).trim() : custom
    }
    return brand.name && brand.name !== 'VALTIS_NEXT' ? brand.name : 'VALTIS'
  }, [brand.name, settings?.clientIdentityMode, settings?.customClientName])

  useEffect(() => {
    document.title = `${displayBrandName} ${version}`
  }, [displayBrandName])

  const animationsOff = settings?.animationsEnabled === false

  // Codex #4: Mirror vt-no-anim onto <html> so RouteMapStage MutationObserver respects disabled animations
  useEffect(() => {
    document.documentElement.classList.toggle('vt-no-anim', animationsOff)
    return () => {
      document.documentElement.classList.remove('vt-no-anim')
    }
  }, [animationsOff])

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

  const connectedProfileId = useConnectionStore((s) => s.connectedProfileId)
  const isConnOrConnecting =
    status?.state === 'CONNECTED' || status?.state === 'CONNECTING' || status?.state === 'RECONNECTING'
  const effectiveStatusProfile =
    isConnOrConnecting && connectedProfileId
      ? profiles.find((p) => p.id === connectedProfileId) || activeProfile
      : activeProfile
  const effectiveStatusProbe = effectiveStatusProfile ? probeResults[effectiveStatusProfile.id] : activeProbe
  const activeName = effectiveStatusProfile ? stripFlagEmojis(effectiveStatusProfile.name) : ''
  const activeLatency =
    effectiveStatusProbe && effectiveStatusProbe.latencyMs >= 0
      ? effectiveStatusProbe.subMs && effectiveStatusProbe.latencyMs === 0
        ? '<1ms'
        : `${effectiveStatusProbe.latencyMs}ms`
      : metrics?.latencyMs && metrics.latencyMs > 0
        ? `${metrics.latencyMs}ms`
        : ''

  return (
    <div className={`dark vt-app-shell h-screen w-screen overflow-hidden flex flex-col text-[#F1F5F9] select-none ${animationsOff ? 'vt-no-anim' : ''}`}>
      {/* Single App-Level Scenic Wallpaper & Scrim Layer (L1-L3) */}
      <WallpaperStage />

      {/* Precision Hardware Top Header */}
      <header
        data-blur="true"
        className="vt-header relative z-10 shrink-0 border-b border-white/[0.08] items-center vt-shell vt-glass shadow-[inset_0_-1px_0_rgba(0,0,0,0.45)]"
      >
        <div className="vt-identity flex flex-1 items-center gap-2 min-w-0 whitespace-nowrap">
          {page === 'advanced' && (
            <Tooltip content={t('nav.main')} shortcut="Esc" side="bottom">
              <TactileButton
                variant="secondary"
                size="xs"
                aria-label="Вернуться на главный экран"
                onClick={() => setPage('main')}
                icon={<ArrowLeft className="w-3.5 h-3.5" strokeWidth={1.6} />}
              >
                <span className="hidden lg:inline">Главная</span>
              </TactileButton>
            </Tooltip>
          )}

          <div className="vt-brand flex items-center min-w-0 gap-2">
            <img
              src={brand.logo_url || valtisLogoPng}
              alt=""
              className="vt-brand-logo w-7 h-7 rounded-[7px] object-contain shrink-0"
            />
            <span className="vt-brand-name truncate text-[13px] font-semibold tracking-[0.12em] text-[#F8FAFC]">
              {displayBrandName}
            </span>
            {page === 'main' ? (
              <Tooltip
                side="bottom"
                delayMs={400}
                content={`Публичная бета-сборка VALTIS ${version}. Нажмите, чтобы открыть «О программе»`}
              >
                <button
                  type="button"
                  className="vt-beta-badge"
                  aria-label={`VALTIS ${version} BETA-TEST. О программе`}
                  onClick={() => {
                    aboutPending.current = true
                    openAdvancedTab('system')
                  }}
                >
                  <span>{version}</span>
                  <span className="vt-beta-ink">BETA-TEST</span>
                </button>
              </Tooltip>
            ) : (
              <span className="shrink-0 rounded bg-[#141922] border border-white/[0.08] px-1.5 py-0.5 font-mono text-[10px] text-[#B8C6D8]">
                {version}
              </span>
            )}
            {providerState?.enabled && brand.show_powered_by && (
              <span className="vt-powered shrink-0 font-mono text-[10px] text-[#B8C6D8]">
                Powered by VALTIS
              </span>
            )}
          </div>
        </div>

        <div className="vt-actions flex shrink-0 items-center whitespace-nowrap">
          {ui.headerQuickActions && (
            <div className="vt-quick">
              <Tooltip
                content={`Выбрать фон (${WALLPAPER_PRESETS.length}: ${WALLPAPER_COUNT_3D} в 3D и ${WALLPAPER_COUNT_2D} в 2D) и авто-подстройку темы`}
                side="bottom"
              >
                <button
                  type="button"
                  aria-label="Выбрать фон и тему VALTIS"
                  onClick={() => openAdvancedTab('custom')}
                  className="vt-btn vt-btn-secondary rounded-lg text-[#CBD5E1] hover:text-[#F8FAFC]"
                >
                  <ImageIcon className="w-3.5 h-3.5 text-[var(--valtis-primary)] shrink-0" strokeWidth={1.7} />
                  <span>Фоны</span>
                </button>
              </Tooltip>

              <Tooltip content="Пошаговый гид для новичков и ответы на частые вопросы (FAQ)" side="bottom">
                <button
                  type="button"
                  aria-label="Я новичок: открыть пошаговый гид и FAQ"
                  onClick={() => setGuideOpen(true)}
                  className="vt-btn vt-btn-secondary rounded-lg text-[var(--valtis-primary)] border-[var(--valtis-primary)]/30 hover:border-[var(--valtis-primary)]/55"
                >
                  <HelpCircle className="w-3.5 h-3.5 shrink-0" strokeWidth={1.7} />
                  <span>Я новичок</span>
                </button>
              </Tooltip>

              <Tooltip content="Быстрый поиск локаций, настроек и действий" shortcut="Ctrl+K" side="bottom">
                <button
                  type="button"
                  aria-label="Открыть палитру команд"
                  onClick={() => setPaletteOpen(true)}
                  className="vt-btn vt-btn-secondary font-mono rounded-lg text-[#C4CFDD]"
                >
                  <Search className="w-3.5 h-3.5 shrink-0" strokeWidth={1.6} />
                  <span>Команды</span>
                  <kbd className="px-1 py-0.5 rounded bg-[#0B0E13] border border-white/10 text-[9px] text-[#B8C6D8]">
                    Ctrl+K
                  </kbd>
                </button>
              </Tooltip>

              <Tooltip content="Панель защиты: ON/OFF Guard, Рукопожатие uTLS и ТСПУ 16 КБ" side="bottom">
                <button
                  type="button"
                  aria-label="Открыть панель защиты ТСПУ"
                  onClick={() => openAdvancedTab('security')}
                  className={`vt-btn font-mono rounded-lg border ${
                    isConnected
                      ? 'bg-[#10B981]/10 border-[#10B981]/35 text-[#34D399]'
                      : 'bg-[#141922] border-white/[0.08] text-[#C4CFDD] hover:text-[#F8FAFC] hover:border-white/15'
                  }`}
                >
                  <ShieldCheck className="w-3.5 h-3.5 shrink-0" strokeWidth={1.6} />
                  <span>{isConnected ? 'Щит активен' : 'Защита ТСПУ'}</span>
                </button>
              </Tooltip>
            </div>
          )}

          {/* Instant 1-click Минимал / Профи Switcher */}
          <div className="vt-mode" role="group" aria-label="Режим интерфейса">
            {(
              [
                ['minimal', 'Минимал'],
                ['expanded', 'Профи'],
              ] as const
            ).map(([mode, label]) => (
              <Tooltip
                key={mode}
                side="bottom"
                content={
                  mode === 'minimal'
                    ? 'Минималистичный вид: чистый экран, только подключение и локации'
                    : 'Максимально расширенный вид: карта 3D/2D, счетчики трафика, фильтры и все 18 разделов'
                }
              >
                <button
                  type="button"
                  aria-pressed={(appearance.uiMode || 'minimal') === mode}
                  onClick={() => void handleSelectUiMode(mode)}
                >
                  {label}
                </button>
              </Tooltip>
            ))}
          </div>

          <Tooltip content={page === 'main' ? 'Открыть настройки' : 'Вернуться к серверам'} shortcut="Ctrl+," side="bottom">
            <TactileButton
              className="vt-settings"
              variant={page === 'advanced' ? 'accent' : 'secondary'}
              size="sm"
              aria-label={page === 'main' ? 'Настройки' : 'К серверам'}
              onClick={() => (page === 'main' ? openAdvancedTab('security') : setPage('main'))}
              icon={<Settings className="w-3.5 h-3.5 shrink-0" strokeWidth={1.6} />}
            >
              <span>{page === 'main' ? 'Настройки' : 'К серверам'}</span>
            </TactileButton>
          </Tooltip>
        </div>
      </header>

      {/* Main Content Area */}
      <div className="relative z-10 flex-1 min-h-0 flex flex-col overflow-hidden">
        {page === 'main' ? (
          <MainPage onOpenAdvanced={openAdvancedTab} />
        ) : (
          <LazyPageErrorBoundary
            onBack={() => setPage('main')}
            onRetry={() => setAdvRetryKey((k) => k + 1)}
          >
            <Suspense
              fallback={
                <div className="flex-1 flex items-center justify-center vt-shell text-xs font-mono text-[#B8C6D8]">
                  Загрузка настроек...
                </div>
              }
            >
              <LazyAdvancedPage
                key={advRetryKey}
                aboutRef={aboutRef}
                initialTab={advancedInitialTab}
                initialSubId={advancedInitialSubId}
                navigationSeq={advNavSeq}
                onBack={() => setPage('main')}
              />
            </Suspense>
          </LazyPageErrorBoundary>
        )}
      </div>

      {/* V4.9 24px Persistent Status Bar (Pro mode only) */}
      {ui.statusBar && (
        <StatusBar
          brandLabel={displayBrandName}
          version={version}
          tunnelMode={tunnelModeUpper}
          tunnelPort={tunnelPortText}
          state={status?.state || 'IDLE'}
          serverName={activeName}
          latencyText={activeLatency}
          downBps={metrics?.downBps || 0}
          upBps={metrics?.upBps || 0}
          activeConns={metrics?.activeConns || 0}
          onOpenConnections={() => openAdvancedTab('connections')}
          onOpenLogs={() => openAdvancedTab('logs')}
          onOpenDiagnostics={() => openAdvancedTab('tunnel')}
        />
      )}

      {/* Interactive Beginner Tour & Actionable FAQ */}
      <BeginnerGuideModal
        open={guideOpen}
        onClose={() => setGuideOpen(false)}
        onPasteClipboard={async () => {
          let text = ''
          try {
            text = (await navigator.clipboard.readText()) || ''
          } catch {
            pushToast({ kind: 'warn', message: 'Нет доступа к буферу обмена. Нажмите «+ Ключ» и вставьте ссылку вручную (Ctrl+V).' })
            return
          }
          if (!text.trim()) {
            pushToast({ kind: 'warn', message: 'Буфер обмена пуст. Скопируйте ссылку подписки или ключ.' })
            return
          }
          setPage('main')
          try {
            await importRaw(text.trim())
          } catch (e: unknown) {
            pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось импортировать ключ из буфера' })
          }
        }}
        onRunSmartPing={async () => {
          setPage('main')
          try {
            await startQuickPingAll(true)
          } catch {
            pushToast({ kind: 'error', message: 'Не удалось запустить проверку пинга' })
          }
        }}
        onOpenAdvancedTab={(tName) => openAdvancedTab(tName)}
      />

      {/* V4.2 Global In-App Toast Stack */}
      <Toaster />

      {/* V4.4 Global Command Palette (Ctrl+K) */}
      <CommandPalette
        open={paletteOpen}
        isConnected={isConnected}
        profiles={profiles}
        probeResults={probeResults}
        onClose={() => setPaletteOpen(false)}
        onToggleConnect={() => void handleToggleConnect()}
        onConnectProfile={(id) => void handleConnectSpecific(id)}
        onRefreshSubs={() => void refreshSubscription()}
        onPingAll={() => void startQuickPingAll(true)}
        onOpenSettingsTab={(tab) => openAdvancedTab(tab)}
      />

      {/* V4.4 Quit Confirmation when VPN is Connected */}
      <ConfirmModal
        open={confirmQuitOpen}
        heading="Выйти из VALTIS?"
        description="Сейчас активно VPN-соединение. При выходе туннель будет безопасно остановлен, а системный прокси Windows восстановлен."
        confirmLabel="Отключить и выйти"
        onConfirm={() => {
          setConfirmQuitOpen(false)
          void RequestAppQuit()
        }}
        onCancel={() => setConfirmQuitOpen(false)}
      />
    </div>
  )
}

const syncBackendLang = (lang: string) => {
  void SetLanguage(lang).catch(() => {})
}

function App() {
  return (
    <I18nProvider onBackendLangChange={syncBackendLang}>
      <BrandingProvider>
        <AppShell />
      </BrandingProvider>
    </I18nProvider>
  )
}

export default App
