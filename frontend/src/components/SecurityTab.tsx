import React, { useCallback, useEffect, useState } from 'react'
import {
  AlertTriangle,
  ArrowLeft,
  Check,
  CheckCircle2,
  Copy,
  Fingerprint,
  Globe,
  KeyRound,
  Layers,
  Lock,
  Network,
  Pin,
  Radio,
  RefreshCw,
  RotateCcw,
  Save,
  Shield,
  ShieldAlert,
  ShieldCheck,
  Unlock,
  XCircle,
} from 'lucide-react'
import {
  GetKillSwitchServiceStatus,
  GetLeakPolicy,
  GetProfileAnonymityMap,
  GetProviderState,
  GetShieldSummary,
  GetTSPUGovernance,
  IsMaxAnonymityActive,
  ResetSubscriptionTSPU,
  RunLeakCheck,
  SetPrivacyMode,
  UpdateLeakPolicy,
  UpdateSubscriptionTSPU,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type {
  KillSwitchServiceStatus,
  MaxPrivacySummary,
  ShieldSummary,
  SubscriptionTSPUConfig,
  TSPUGovernanceView,
} from '../../wailsjs/valtis-next/backend/core/models'
import type { Policy as LeakPolicy, Report as LeakReport } from '../../wailsjs/valtis-next/backend/leaks/models'
import type { ActiveState as ProviderActiveState } from '../../wailsjs/valtis-next/backend/provider/models'
import { useAppearanceStore } from '../stores/useAppearanceStore'
import { useServersStore } from '../stores/useServersStore'
import { useSettingsStore } from '../stores/useSettingsStore'
import { pushToast } from '../stores/useToastStore'
import { SegmentControl, TactileButton, ToggleSwitch } from './ui/Controls'
import { InfoButton } from './ui/InfoButton'
import { copyWithToast } from '../utils/clipboard'

interface SecurityTabProps {
  killSwitchEnabled: boolean
  onToggleKillSwitch: (next: boolean) => void
  initialSubId?: string
  onScopeChange?: (subId: string) => void
  onBack?: () => void
}

export const SecurityTab: React.FC<SecurityTabProps> = ({
  killSwitchEnabled,
  onToggleKillSwitch,
  initialSubId = '',
  onScopeChange,
  onBack,
}) => {
  const [ksStatus, setKsStatus] = useState<KillSwitchServiceStatus | null>(null)
  const [leakPol, setLeakPol] = useState<LeakPolicy | null>(null)
  const [leaks, setLeaks] = useState<LeakReport | null>(null)
  const [shield, setShield] = useState<ShieldSummary | null>(null)
  const [privacySum, setPrivacySum] = useState<MaxPrivacySummary | null>(null)
  const [busyPrivacy, setBusyPrivacy] = useState(false)
  const [gov, setGov] = useState<TSPUGovernanceView | null>(null)
  const [selectedSubId, setSelectedSubId] = useState<string>('')
  const [switchedToAnotherLocked, setSwitchedToAnotherLocked] = useState(false)
  const [draftTSPU, setDraftTSPU] = useState<SubscriptionTSPUConfig | null>(null)
  const [providerState, setProviderState] = useState<ProviderActiveState | null>(null)
  const [busyCheck, setBusyCheck] = useState(false)
  const [busyShield, setBusyShield] = useState(false)
  const [copiedFp, setCopiedFp] = useState(false)
  const [err, setErr] = useState('')
  const [notice, setNotice] = useState('')

  const loadGovernance = useCallback(async (targetSubId: string, markSwitchedFromLocked = false) => {
    try {
      const view = await GetTSPUGovernance(targetSubId)
      setGov(view)
      setSelectedSubId(view.selectedSubId || '__global__')
      setDraftTSPU({ ...view.effectiveTspu })
      setSwitchedToAnotherLocked(markSwitchedFromLocked && Boolean(view.lockedByAdmin))
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : String(e))
    }
  }, [])

  const load = useCallback(async () => {
    try {
      const [ks, lp, ps, sh, gv, maxActive, anonMap] = await Promise.all([
        GetKillSwitchServiceStatus().catch(() => null),
        GetLeakPolicy().catch(() => null),
        GetProviderState().catch(() => null),
        GetShieldSummary().catch(() => null),
        GetTSPUGovernance(initialSubId || '').catch(() => null),
        IsMaxAnonymityActive().catch(() => false),
        GetProfileAnonymityMap().catch((): Record<string, { allowed?: boolean } | undefined> => ({})),
      ])
      if (ks) setKsStatus(ks)
      if (lp) setLeakPol(lp)
      if (ps) setProviderState(ps)
      if (sh) setShield(sh)
      const entries = Object.values(anonMap || {}).filter(Boolean) as Array<{ allowed?: boolean }>
      const blockedCount = entries.filter((x) => !x.allowed).length
      setPrivacySum({
        enabled: Boolean(maxActive),
        tunnelMode: '',
        killSwitch: false,
        routingProfile: maxActive ? 'global' : '',
        dnsMode: maxActive ? 'doh' : '',
        sendHwid: true,
        blockWebRtcStun: Boolean(maxActive),
        blockIpv6: Boolean(maxActive),
        splitMode: maxActive ? 'off' : '',
        blockedLocations: blockedCount,
        totalLocations: entries.length,
        summary: '',
      })
      if (gv) {
        setGov(gv)
        setSelectedSubId(gv.selectedSubId || '__global__')
        setDraftTSPU({ ...gv.effectiveTspu })
      }
    } catch {}
  }, [initialSubId])

  useEffect(() => {
    void load()
  }, [load])

  const handleSelectScope = async (nextSubId: string, fromLockGate = false) => {
    setErr('')
    setNotice('')
    await loadGovernance(nextSubId, fromLockGate)
    onScopeChange?.(nextSubId === '__global__' ? '' : nextSubId)
  }

  const handleSwitchPrivacyMode = async (mode: 'standard' | 'maximum') => {
    setBusyPrivacy(true)
    setErr('')
    setNotice('')
    try {
      const res = await SetPrivacyMode(mode)
      setPrivacySum(res)
      await Promise.all([
        useSettingsStore.getState().sync(),
        useServersStore.getState().sync(),
        useAppearanceStore.getState().sync(),
      ])
      if (mode === 'maximum') {
        const blocked = res.blockedLocations || 0
        const total = res.totalLocations || 0
        setNotice(
          `Режим Максимальной анонимности включен. Серыми и недоступными стали ${blocked} из ${total} локаций (RU-выходы, RU-мосты, белые списки/LTE, прямые прокси, авто-режимы).`,
        )
        pushToast({
          kind: 'success',
          title: 'Максимальная анонимность включена',
          message: `Отключены небезопасные локации (${blocked} из ${total}) и все авто-режимы.`,
        })
      } else {
        setNotice('Возвращен Стандартный режим: все локации, авто-режимы и Split Tunneling снова доступны.')
        pushToast({ kind: 'info', message: 'Возвращен Стандартный режим приватности' })
      }
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setBusyPrivacy(false)
    }
  }

  const handleRunLeakCheck = async () => {
    setBusyCheck(true)
    setErr('')
    try {
      const rep = await RunLeakCheck()
      setLeaks(rep)
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setBusyCheck(false)
    }
  }

  const saveTSPUConfig = async (nextCfg: SubscriptionTSPUConfig) => {
    const scope = gov?.selectedSubId || selectedSubId || '__global__'
    setBusyShield(true)
    setErr('')
    setNotice('')
    try {
      const updatedGov = await UpdateSubscriptionTSPU(scope, { ...nextCfg, enabled: true })
      setGov(updatedGov)
      setDraftTSPU({ ...updatedGov.effectiveTspu })
      const sh = await GetShieldSummary().catch(() => null)
      if (sh) setShield(sh)
      setNotice(
        scope === '__global__'
          ? 'Глобальные параметры защиты ТСПУ 16 КБ применены (Hot Reload).'
          : `Параметры ТСПУ 16 КБ для подписки «${updatedGov.selectedSubName}» сохранены и применены.`,
      )
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setBusyShield(false)
    }
  }

  const handleResetTSPU = async () => {
    const scope = gov?.selectedSubId || selectedSubId || '__global__'
    setBusyShield(true)
    setErr('')
    setNotice('')
    try {
      const updatedGov = await ResetSubscriptionTSPU(scope)
      setGov(updatedGov)
      setDraftTSPU({ ...updatedGov.effectiveTspu })
      setNotice('Параметры ТСПУ 16 КБ сброшены к настройкам ключа / по умолчанию.')
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setBusyShield(false)
    }
  }

  const fingerprint = providerState?.enabled
    ? `ed25519:${providerState.providerId || providerState.source}:${providerState.verified ? 'verified' : 'unverified'}`
    : 'ed25519:valtis-vanilla-local-trust'

  const copyFingerprint = async () => {
    const ok = await copyWithToast(fingerprint, 'отпечаток Ed25519')
    if (ok) {
      setCopiedFp(true)
      window.setTimeout(() => setCopiedFp(false), 1800)
    }
  }

  const dnsStatus = leaks?.dns?.status || 'safe'
  const ipv6Status = leaks?.ipv6?.status || (leakPol?.blockUntunneledIpv6 ? 'safe' : 'warning')
  const webrtcStatus = leaks?.webrtc?.status || 'warning'

  const activeCfg: SubscriptionTSPUConfig = draftTSPU ||
    gov?.effectiveTspu || {
      enabled: true,
      handshakeShield: shield?.handshakeShield ?? true,
      anti16kbGuard: shield?.anti16kbGuard ?? true,
      fragmentMode: shield?.fragmentMode || 'stealth',
      fragmentLength: '40-90',
      fragmentDelay: '10-35',
      packetsMode: 'auto',
      xhttpPadding: true,
      utlsFingerprint: shield?.utlsFingerprint || 'chrome',
    }

  const otherSubscriptions = (gov?.subscriptions || []).filter((s) => s.subId !== gov?.selectedSubId)
  const allSubsLocked = (gov?.totalSubscriptions || 0) > 0 && (gov?.unlockedSubscriptions || 0) === 0

  const renderStatusBadge = (st: string, okText: string, warnText: string, failText: string) => {
    if (st === 'safe') {
      return (
        <span className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md bg-[#10B981]/10 border border-[#10B981]/30 font-mono text-[11px] text-[#34D399] shrink-0">
          <span>{okText}</span>
          <CheckCircle2 className="w-3.5 h-3.5 shrink-0" strokeWidth={1.6} />
        </span>
      )
    }
    if (st === 'leak_blocked') {
      return (
        <span className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md bg-[#EF4444]/10 border border-[#EF4444]/35 font-mono text-[11px] text-[#FCA5A5] shrink-0">
          <span>{failText}</span>
          <XCircle className="w-3.5 h-3.5 shrink-0" strokeWidth={1.6} />
        </span>
      )
    }
    return (
      <span className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md bg-[#F59E0B]/10 border border-[#F59E0B]/35 font-mono text-[11px] text-[#FBBF24] shrink-0">
        <span>{warnText}</span>
        <AlertTriangle className="w-3.5 h-3.5 shrink-0" strokeWidth={1.6} />
      </span>
    )
  }

  return (
    <div className="space-y-6 text-xs">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-3 pb-3 border-b border-white/[0.08]">
        <div>
          <h2 className="text-sm font-semibold text-[#F8FAFC]">Безопасность и обход ТСПУ 16 КБ / РКН</h2>
          <p className="text-[#94A3B8] mt-0.5">
            Защита переключения вкл/выкл, маскировка TLS-рукопожатия, обход лимита 16 КБ ТСПУ по каждой подписке и контроль утечек.
          </p>
        </div>
        <div className="flex items-center gap-2">
          {onBack && (
            <TactileButton
              variant="secondary"
              size="sm"
              onClick={onBack}
              icon={<ArrowLeft className="w-3.5 h-3.5" strokeWidth={1.6} />}
            >
              <span>Назад</span>
            </TactileButton>
          )}
          <TactileButton
            variant="accent"
            size="sm"
            loading={busyCheck}
            onClick={() => void handleRunLeakCheck()}
            icon={<RefreshCw className="w-3.5 h-3.5" strokeWidth={1.6} />}
          >
            <span>{busyCheck ? 'Проверка...' : 'Проверить утечки'}</span>
          </TactileButton>
        </div>
      </div>

      {err && (
        <div className="px-3.5 py-2.5 rounded-lg bg-[#EF4444]/10 border border-[#EF4444]/40 text-[#FCA5A5] font-mono text-[11px]">
          {err}
        </div>
      )}
      {notice && (
        <div className="px-3.5 py-2.5 rounded-lg bg-[#10B981]/10 border border-[#10B981]/35 text-[#34D399] font-mono text-[11px] flex items-center gap-2">
          <CheckCircle2 className="w-3.5 h-3.5 shrink-0" strokeWidth={1.6} />
          <span>{notice}</span>
        </div>
      )}

      {/* Privacy Mode Switcher: Standard vs Maximum Anonymity */}
      <div className="space-y-2.5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-1.5">
            <h3 className="text-[11px] font-semibold text-[#94A3B8] uppercase tracking-wider">
              Режим приватности и защиты реального IP
            </h3>
            <InfoButton
              tone="accent"
              heading="Режим Максимальной анонимности"
              body={
                'Создан для сценариев, когда никто не должен видеть ваш реальный IP и регион/город.\n\n' +
                'При включении VALTIS автоматически:\n' +
                '• Переводит маршрутизацию в Global (0% трафика мимо туннеля)\n' +
                '• Включает шифрованный DoH DNS, блок IPv6 / WebRTC / STUN / mDNS и скрытие IP серверов\n' +
                '• Отключает Split Tunneling и ВСЕ авто-режимы (Автовыбор, Авто #1/#2/#3, LTE-Авто)\n' +
                '• Делает серыми и недоступными локации, которые не скрывают ваш IP (выходы в РФ, RU-мосты, белые списки/LTE, прямые HTTP/SOCKS прокси).\n\n' +
                'Вернуться в Стандартный режим можно в 1 клик здесь или из баннера над списком серверов.'
              }
              side="bottom"
            />
          </div>
          {privacySum?.enabled && (
            <span className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded bg-emerald-500/15 border border-emerald-500/35 font-mono text-[10px] text-emerald-300">
              <ShieldAlert className="w-3 h-3" strokeWidth={1.8} />
              <span>
                Скрыто небезопасных локаций: {privacySum.blockedLocations || 0} из {privacySum.totalLocations || 0}
              </span>
            </span>
          )}
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <button
            type="button"
            disabled={busyPrivacy}
            onClick={() => void handleSwitchPrivacyMode('standard')}
            className={`text-left p-3.5 rounded-xl border transition-all disabled:opacity-50 ${
              !privacySum?.enabled
                ? 'bg-[#121923] border-[#00FFFF]/55 shadow-[0_0_16px_rgba(0,255,255,0.08)]'
                : 'bg-[#0C1016] border-white/[0.08] hover:border-white/20'
            }`}
          >
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-semibold text-[#F8FAFC]">Стандартный режим</span>
              {!privacySum?.enabled && (
                <span className="px-1.5 py-0.5 rounded bg-[#00FFFF]/15 border border-[#00FFFF]/35 text-[9px] font-mono text-[#00FFFF]">
                  Активен
                </span>
              )}
            </div>
            <p className="text-[11px] text-[#94A3B8] mt-1 leading-relaxed">
              Доступны все локации ключа, Автовыбор, авто-балансировщики, Split Tunneling и Smart/RU-Direct маршруты.
            </p>
          </button>

          <button
            type="button"
            disabled={busyPrivacy}
            onClick={() => void handleSwitchPrivacyMode('maximum')}
            className={`text-left p-3.5 rounded-xl border transition-all disabled:opacity-50 ${
              privacySum?.enabled
                ? 'bg-gradient-to-br from-[#081F1A] to-[#0E161E] border-emerald-400/60 shadow-[0_0_18px_rgba(16,185,129,0.14)]'
                : 'bg-[#0C1016] border-white/[0.08] hover:border-emerald-400/35'
            }`}
          >
            <div className="flex items-center justify-between gap-2">
              <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-[#F8FAFC]">
                <ShieldCheck className="w-3.5 h-3.5 text-[#34D399]" strokeWidth={1.8} />
                <span>Максимальная анонимность</span>
              </span>
              {privacySum?.enabled && (
                <span className="px-1.5 py-0.5 rounded bg-emerald-500/20 border border-emerald-400/40 text-[9px] font-mono text-emerald-300">
                  Активен
                </span>
              )}
            </div>
            <p className="text-[11px] text-[#94A3B8] mt-1 leading-relaxed">
              100% трафика через зарубежный шифрованный VPN + DoH + блок IPv6/WebRTC. Локации без скрытия IP (РФ, RU-мосты, белые списки/LTE, прямые прокси) и все авто-режимы станут серыми и недоступными.
            </p>
          </button>
        </div>

        <div className="px-3 py-2 rounded-lg bg-[#0D1117] border border-amber-500/25 text-[11px] text-[#CBD5E1] flex items-start gap-2">
          <AlertTriangle className="w-3.5 h-3.5 text-amber-400 shrink-0 mt-0.5" strokeWidth={1.7} />
          <span>
            <strong className="text-amber-200">Честное предупреждение:</strong> в режиме Максимальной анонимности все локации, которые не гарантируют скрытие реального IP/региона, а также все авто-режимы блокируются и отображаются серыми. Чтобы снова пользоваться ими, нажмите «Стандартный режим» выше или в баннере над списком серверов.
          </span>
        </div>
      </div>

      {/* TSPU 16 KB / RKN Anti-DPI Section with Per-Subscription Owner Lock Governance */}
      <div className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-1.5">
            <h3 className="text-[11px] font-semibold text-[#94A3B8] uppercase tracking-wider">
              Защита от ТСПУ 16 КБ / РКН (sing-box + Xray)
            </h3>
            <InfoButton
              heading="Как работает защита 16 КБ ТСПУ в VALTIS"
              body={
                'ТСПУ часто режет скорость или рвет соединение на первых 16-24 КБ TLS-потока и анализирует ClientHello (SNI/JA3).\n\n' +
                '• Для sing-box (AnyTLS, Trojan, VLESS TLS): включаются uTLS, дробление TLS ClientHello, дробление TLS-записей и отключение TCP Fast Open.\n' +
                '• Для Xray-core (XHTTP, REALITY, VALTIS-Aegis): включаются REALITY-безопасное дробление первых пакетов (1-3), интервалы и XHTTP Padding Obfs.\n' +
                '• Для Hysteria2 / TUIC (QUIC): uTLS автоматически не навязывается, чтобы не ломать QUIC.\n' +
                '• Владелец подписки может сам задать параметры ТСПУ и при необходимости заблокировать изменение для своего ключа.'
              }
              side="bottom"
            />
          </div>

          {/* Per-Subscription Scope Switcher */}
          {gov && (gov.totalSubscriptions > 0 || gov.selectedSubId === '__global__') && (
            <div className="flex items-center gap-1.5 flex-wrap">
              <span className="text-[11px] text-[#64748B]">Профиль ТСПУ:</span>
              <select
                aria-label="Выбрать подписку для настройки ТСПУ 16 КБ"
                value={gov.selectedSubId}
                onChange={(e) => void handleSelectScope(e.target.value, false)}
                className="h-7 px-2.5 rounded-lg bg-[#141922] border border-white/[0.10] text-[11px] font-mono text-[#EDEDED] focus:outline-none focus:border-[#00FFFF] max-w-[260px]"
              >
                {gov.subscriptions.map((sub) => (
                  <option key={sub.subId} value={sub.subId}>
                    {sub.pinned ? '★ ' : ''}
                    {sub.subName}
                    {sub.lockedByAdmin ? ' (заблокировано админом)' : ''}
                  </option>
                ))}
                <option value="__global__">Глобально (отдельные ключи)</option>
              </select>
            </div>
          )}
        </div>

        {/* LOCKED BY KEY ADMIN GATE */}
        {gov?.lockedByAdmin ? (
          <div className="rounded-xl border border-[#F59E0B]/40 bg-[#141414] p-4 space-y-4">
            <div className="flex items-start gap-3">
              <div className="w-9 h-9 rounded-lg bg-[#F59E0B]/15 border border-[#F59E0B]/35 flex items-center justify-center shrink-0">
                <Lock className="w-4.5 h-4.5 text-[#FBBF24]" strokeWidth={1.8} />
              </div>
              <div className="min-w-0 flex-1 space-y-1.5">
                <div className="flex items-center gap-2 flex-wrap">
                  <h4 className="text-sm font-semibold text-[#F8FAFC]">
                    Администратор ключа «{gov.selectedSubName}» заблокировал вам эту возможность
                  </h4>
                  <InfoButton
                    tone="warn"
                    heading="Почему настройки ТСПУ заблокированы?"
                    body={
                      'Владелец этой подписки заранее настроил параметры обхода 16 КБ ТСПУ и фрагментации под свои серверы и заблокировал ручное редактирование через заголовки подписки, чтобы случайная смена настроек не сломала подключение.'
                    }
                    side="bottom"
                  />
                </div>
                {switchedToAnotherLocked && (
                  <p className="text-[11px] font-medium text-[#FBBF24]">
                    В выбранной подписке «{gov.selectedSubName}» администратор также установил запрет на изменение защиты ТСПУ 16 КБ.
                  </p>
                )}
                {gov.lockReason && (
                  <p className="text-[11px] text-[#CBD5E1] bg-white/[0.03] border border-white/[0.07] rounded-lg px-2.5 py-1.5">
                    Комментарий администратора: {gov.lockReason}
                  </p>
                )}
                <p className="text-[11px] text-[#94A3B8]">
                  Защита ТСПУ 16 КБ для этого ключа продолжает работать автоматически по параметрам владельца:
                </p>
                <div className="flex flex-wrap items-center gap-1.5 pt-0.5 font-mono text-[10px]">
                  <span className="px-2 py-0.5 rounded bg-[#10B981]/10 border border-[#10B981]/30 text-[#34D399]">
                    Рукопожатие: {gov.effectiveTspu.handshakeShield ? 'ВКЛ' : 'ВЫКЛ'}
                  </span>
                  <span className="px-2 py-0.5 rounded bg-[#10B981]/10 border border-[#10B981]/30 text-[#34D399]">
                    Защита 16 КБ: {gov.effectiveTspu.anti16kbGuard ? 'ВКЛ' : 'ВЫКЛ'}
                  </span>
                  <span className="px-2 py-0.5 rounded bg-white/[0.04] border border-white/[0.08] text-[#CBD5E1]">
                    Режим: {gov.effectiveTspu.fragmentMode} ({gov.effectiveTspu.fragmentLength || '40-90'} / {gov.effectiveTspu.fragmentDelay || '10-35'}мс)
                  </span>
                  <span className="px-2 py-0.5 rounded bg-white/[0.04] border border-white/[0.08] text-[#CBD5E1]">
                    Пакеты: {gov.effectiveTspu.packetsMode || 'auto'}
                  </span>
                  <span className="px-2 py-0.5 rounded bg-white/[0.04] border border-white/[0.08] text-[#CBD5E1]">
                    XHTTP Padding: {gov.effectiveTspu.xhttpPadding ? 'ВКЛ' : 'ВЫКЛ'}
                  </span>
                </div>
              </div>
            </div>

            {/* Multi-subscription explicit choice: go back OR pick another subscription */}
            {gov.totalSubscriptions > 1 && (
              <div className="pt-3 border-t border-white/[0.08] space-y-2">
                <div className="text-[11px] font-semibold text-[#CBD5E1]">
                  У вас несколько подписок ({gov.totalSubscriptions}). Выберите другую подписку или вернитесь назад:
                </div>
                {allSubsLocked && (
                  <div className="px-3 py-2 rounded-lg bg-[#F59E0B]/10 border border-[#F59E0B]/30 text-[11px] text-[#FBBF24]">
                    Во всех добавленных подписках администратор заблокировал изменение ТСПУ 16 КБ. Вы можете вернуться назад или настроить глобальный профиль для отдельных ключей.
                  </div>
                )}
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                  {otherSubscriptions.map((other) => (
                    <button
                      key={other.subId}
                      type="button"
                      onClick={() => void handleSelectScope(other.subId, true)}
                      className={`text-left px-3 py-2 rounded-lg border transition-colors flex items-center justify-between gap-2 ${
                        other.lockedByAdmin
                          ? 'bg-[#191510] border-[#F59E0B]/25 hover:border-[#F59E0B]/50'
                          : 'bg-[#0F171A] border-[#00FFFF]/30 hover:border-[#00FFFF]/60'
                      }`}
                    >
                      <div className="min-w-0">
                        <div className="flex items-center gap-1.5 text-xs font-medium text-[#F8FAFC] truncate">
                          {other.pinned && <Pin className="w-3 h-3 text-[#00FFFF] shrink-0" strokeWidth={1.7} />}
                          <span className="truncate">{other.subName}</span>
                        </div>
                        {other.tags && other.tags.length > 0 && (
                          <div className="flex flex-wrap gap-1 mt-1">
                            {other.tags.slice(0, 4).map((tg) => (
                              <span key={tg} className="text-[9px] font-mono text-[#64748B]">
                                #{tg}
                              </span>
                            ))}
                          </div>
                        )}
                      </div>
                      {other.lockedByAdmin ? (
                        <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-[#F59E0B]/15 text-[#FBBF24] text-[10px] font-mono shrink-0">
                          <Lock className="w-3 h-3 shrink-0" strokeWidth={1.7} />
                          <span>Тоже запрет</span>
                        </span>
                      ) : (
                        <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-[#10B981]/15 text-[#34D399] text-[10px] font-mono shrink-0">
                          <Unlock className="w-3 h-3 shrink-0" strokeWidth={1.7} />
                          <span>Настроить</span>
                        </span>
                      )}
                    </button>
                  ))}
                </div>
              </div>
            )}

            <div className="flex flex-wrap items-center gap-2 pt-1">
              {onBack && (
                <TactileButton
                  variant="secondary"
                  size="sm"
                  onClick={onBack}
                  icon={<ArrowLeft className="w-3.5 h-3.5" strokeWidth={1.7} />}
                >
                  <span>Назад к серверам</span>
                </TactileButton>
              )}
              <TactileButton
                variant="secondary"
                size="sm"
                onClick={() => void handleSelectScope('__global__', false)}
                icon={<KeyRound className="w-3.5 h-3.5" strokeWidth={1.6} />}
              >
                <span>Настроить для отдельных ключей</span>
              </TactileButton>
            </div>
          </div>
        ) : (
          /* UNLOCKED EDITABLE PER-SUBSCRIPTION OR GLOBAL TSPU 16 KB CONTROLS */
          <div className="vt-panel rounded-xl divide-y divide-white/[0.07]">
            <div className="px-4 py-2.5 bg-white/[0.02] flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2 text-[11px] text-[#CBD5E1]">
                <Unlock className="w-3.5 h-3.5 text-[#34D399] shrink-0" strokeWidth={1.7} />
                <span>
                  Настройка для:{' '}
                  <strong className="text-[#F8FAFC]">{gov?.selectedSubName || 'Глобально (отдельные ключи)'}</strong>
                </span>
              </div>
              <button
                type="button"
                disabled={busyShield}
                onClick={() => void handleResetTSPU()}
                className="inline-flex items-center gap-1 text-[11px] text-[#94A3B8] hover:text-[#F8FAFC] disabled:opacity-40"
              >
                <RotateCcw className="w-3 h-3 shrink-0" strokeWidth={1.7} />
                <span>Сбросить</span>
              </button>
            </div>

            <div className="px-4 py-3.5 flex items-center justify-between gap-4">
              <div className="flex items-start gap-3 min-w-0">
                <Lock className="w-4 h-4 text-valtis-cyan shrink-0 mt-0.5" strokeWidth={1.6} />
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5">
                    <span className="text-[#F8FAFC] font-medium">Защита рукопожатия (uTLS + ClientHello Fragment + TFO Off)</span>
                    <InfoButton
                      heading="Защита TLS-рукопожатия"
                      body="Подменяет TLS-отпечаток на отпечаток браузера, дробит первый ClientHello-пакет и отключает TCP Fast Open, чтобы DPI не определял SNI и сигнатуру прокси."
                      side="top"
                    />
                  </div>
                  <div className="text-[11px] text-[#94A3B8] mt-0.5">
                    Маскирует отпечаток браузера ({activeCfg.utlsFingerprint || 'chrome'}), дробит TLS ClientHello и отключает TCP Fast Open против DPI-анализа SNI/JA3.
                  </div>
                </div>
              </div>
              <ToggleSwitch
                checked={activeCfg.handshakeShield}
                disabled={busyShield}
                ariaLabel="Защита рукопожатия"
                onChange={(v) => {
                  const next = { ...activeCfg, handshakeShield: v }
                  setDraftTSPU(next)
                  void saveTSPUConfig(next)
                }}
              />
            </div>

            <div className="px-4 py-3.5 flex items-center justify-between gap-4">
              <div className="flex items-start gap-3 min-w-0">
                <Layers className="w-4 h-4 text-[#34D399] shrink-0 mt-0.5" strokeWidth={1.6} />
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5">
                    <span className="text-[#F8FAFC] font-medium">Защита 16 КБ ТСПУ (Record Split + Xray 1-3 + XHTTP Padding)</span>
                    <InfoButton
                      heading="Обход блокировки и троттлинга на 16 КБ ТСПУ"
                      body="ТСПУ анализирует стартовый всплеск 16-24 КБ после рукопожатия. В sing-box включается дробление TLS-записей, а в Xray-core (XHTTP/REALITY) добавляется безопасная нарезка пакетов 1-3 и обфускация XHTTP Padding."
                      side="top"
                    />
                  </div>
                  <div className="text-[11px] text-[#94A3B8] mt-0.5">
                    Дробит стартовые TLS-записи и первые пакеты потока, сглаживает всплеск первых 16-24 КБ в обоих ядрах (sing-box и Xray-core).
                  </div>
                </div>
              </div>
              <ToggleSwitch
                checked={activeCfg.anti16kbGuard}
                disabled={busyShield}
                ariaLabel="Защита 16 КБ ТСПУ"
                onChange={(v) => {
                  const next = { ...activeCfg, anti16kbGuard: v }
                  setDraftTSPU(next)
                  void saveTSPUConfig(next)
                }}
              />
            </div>

            <div className="px-4 py-3 flex flex-wrap items-center justify-between gap-3">
              <div>
                <div className="text-[#F8FAFC] font-medium">Режим фрагментации пакетов</div>
                <div className="text-[11px] text-[#94A3B8]">
                  Авто сам подбирает безопасную фрагментацию под провайдера; Stealth (40-90б) и Aggressive (10-30б) или ручные пресеты ниже.
                </div>
              </div>
              <SegmentControl
                value={(activeCfg.fragmentMode || 'auto') as 'auto' | 'off' | 'stealth' | 'aggressive'}
                options={[
                  { id: 'auto', label: 'Авто' },
                  { id: 'stealth', label: 'Stealth' },
                  { id: 'aggressive', label: 'Aggressive' },
                  { id: 'off', label: 'Off' },
                ]}
                onChange={(m) => {
                  const next: SubscriptionTSPUConfig = {
                    ...activeCfg,
                    fragmentMode: m,
                    fragmentLength: m === 'aggressive' ? '10-30' : '40-90',
                    fragmentDelay: m === 'aggressive' ? '5-20' : '10-35',
                    packetsMode: m === 'auto' ? 'auto' : activeCfg.packetsMode || 'auto',
                  }
                  setDraftTSPU(next)
                  void saveTSPUConfig(next)
                }}
              />
            </div>

            {/* Wide Manual Carrier & TSPU Presets */}
            <div className="px-4 py-2.5 flex flex-wrap items-center gap-1.5 bg-white/[0.015]">
              <span className="text-[10px] font-mono text-[#94A3B8] mr-1">Пресеты ТСПУ:</span>
              {[
                { label: 'Авто-баланс', mode: 'auto', len: '40-90', delay: '10-35', pkts: 'auto' },
                { label: 'МТС / МегаФон (30-70б)', mode: 'stealth', len: '30-70', delay: '8-25', pkts: '1-3' },
                { label: 'Билайн / Т2 (20-50б)', mode: 'stealth', len: '20-50', delay: '6-20', pkts: '1-3' },
                { label: 'Ростелеком (40-90б)', mode: 'stealth', len: '40-90', delay: '10-35', pkts: 'auto' },
                { label: 'Жесткий ТСПУ (10-30б)', mode: 'aggressive', len: '10-30', delay: '5-18', pkts: '1-3' },
                { label: 'Мягкий (60-120б)', mode: 'stealth', len: '60-120', delay: '15-40', pkts: 'tlshello' },
              ].map((pr) => {
                const isSel =
                  activeCfg.fragmentMode === pr.mode &&
                  activeCfg.fragmentLength === pr.len &&
                  activeCfg.fragmentDelay === pr.delay
                return (
                  <button
                    key={pr.label}
                    type="button"
                    disabled={busyShield}
                    onClick={() => {
                      const next: SubscriptionTSPUConfig = {
                        ...activeCfg,
                        fragmentMode: pr.mode,
                        fragmentLength: pr.len,
                        fragmentDelay: pr.delay,
                        packetsMode: pr.pkts,
                      }
                      setDraftTSPU(next)
                      void saveTSPUConfig(next)
                    }}
                    className={`px-2 py-0.5 rounded font-mono text-[10px] border transition-colors ${
                      isSel
                        ? 'bg-[rgb(var(--valtis-primary-rgb)/0.16)] border-[rgb(var(--valtis-primary-rgb)/0.55)] text-[var(--valtis-primary)]'
                        : 'bg-[#0A0E15]/80 border-white/10 text-[#CBD5E1] hover:border-white/25'
                    }`}
                  >
                    {pr.label}
                  </button>
                )
              })}
            </div>

            {/* Fine-grained 16 KB Fragmentation & XHTTP Padding parameters */}
            <div className="px-4 py-3.5 space-y-3">
              <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-2.5">
                <label className="space-y-1">
                  <span className="text-[10px] font-mono text-[#94A3B8] block">Длина фрагмента (байт)</span>
                  <input
                    type="text"
                    value={activeCfg.fragmentLength || ''}
                    placeholder="40-90"
                    onChange={(e) => setDraftTSPU({ ...activeCfg, fragmentLength: e.target.value })}
                    className="vt-input w-full px-2.5 py-1.5 text-xs font-mono"
                  />
                </label>

                <label className="space-y-1">
                  <span className="text-[10px] font-mono text-[#94A3B8] block">Интервал (мс)</span>
                  <input
                    type="text"
                    value={activeCfg.fragmentDelay || ''}
                    placeholder="10-35"
                    onChange={(e) => setDraftTSPU({ ...activeCfg, fragmentDelay: e.target.value })}
                    className="vt-input w-full px-2.5 py-1.5 text-xs font-mono"
                  />
                </label>

                <label className="space-y-1">
                  <span className="text-[10px] font-mono text-[#94A3B8] block">Режим пакетов Xray</span>
                  <select
                    value={activeCfg.packetsMode || 'auto'}
                    disabled={busyShield}
                    onChange={(e) => {
                      const next = { ...activeCfg, packetsMode: e.target.value }
                      setDraftTSPU(next)
                      void saveTSPUConfig(next)
                    }}
                    className="vt-input w-full px-2 py-1.5 text-xs font-mono bg-[#0B0E13]"
                  >
                    <option value="auto">Авто (1-3 REALITY / tlshello TLS)</option>
                    <option value="1-3">1-3 (REALITY-safe TCP split)</option>
                    <option value="tlshello">tlshello (только TLS)</option>
                  </select>
                </label>

                <label className="space-y-1">
                  <span className="text-[10px] font-mono text-[#94A3B8] block">uTLS отпечаток</span>
                  <select
                    value={activeCfg.utlsFingerprint || 'chrome'}
                    disabled={busyShield}
                    onChange={(e) => {
                      const next = { ...activeCfg, utlsFingerprint: e.target.value }
                      setDraftTSPU(next)
                      void saveTSPUConfig(next)
                    }}
                    className="vt-input w-full px-2 py-1.5 text-xs font-mono bg-[#0B0E13]"
                  >
                    <option value="chrome">Chrome (по умолч.)</option>
                    <option value="firefox">Firefox</option>
                    <option value="safari">Safari</option>
                    <option value="edge">Edge</option>
                    <option value="ios">iOS (Safari Mobile)</option>
                    <option value="android">Android (Chrome Mobile)</option>
                    <option value="360">360 Browser</option>
                    <option value="qq">QQ Browser</option>
                    <option value="randomized">Randomized (случайный)</option>
                  </select>
                </label>
              </div>

              <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
                <div className="flex items-center gap-2.5">
                  <ToggleSwitch
                    checked={activeCfg.xhttpPadding}
                    disabled={busyShield}
                    ariaLabel="XHTTP 16KB Padding"
                    onChange={(v) => {
                      const next = { ...activeCfg, xhttpPadding: v }
                      setDraftTSPU(next)
                      void saveTSPUConfig(next)
                    }}
                  />
                  <span className="text-[11px] text-[#CBD5E1]">XHTTP 16KB Padding Obfs (для XHTTP/SplitHTTP)</span>
                </div>

                <TactileButton
                  variant="accent"
                  size="sm"
                  loading={busyShield}
                  onClick={() => void saveTSPUConfig(activeCfg)}
                  icon={<Save className="w-3.5 h-3.5" strokeWidth={1.6} />}
                >
                  <span>Применить 16 КБ</span>
                </TactileButton>
              </div>
            </div>
          </div>
        )}
      </div>

      {/* ON/OFF Transition Guard & Kill Switch */}
      <div className="space-y-2">
        <h3 className="text-[11px] font-semibold text-[#94A3B8] uppercase tracking-wider">
          Защита при вкл/выкл VPN и Kill Switch
        </h3>
        <div className="vt-panel rounded-xl divide-y divide-white/[0.07]">
          <div className="px-4 py-3 flex items-center justify-between gap-4">
            <div className="flex items-start gap-3 min-w-0">
              <ShieldCheck className="w-4 h-4 text-[#34D399] shrink-0 mt-0.5" strokeWidth={1.6} />
              <div className="min-w-0">
                <div className="text-[#F8FAFC] font-medium">ON/OFF Transition Guard (Fail-Safe откат)</div>
                <div className="text-[11px] text-[#94A3B8] mt-0.5">
                  При сбое запуска, переключении сервера или закрытии приложения системный прокси и WFP-фильтры откатываются атомарно, без зависшего прокси и утечек.
                </div>
              </div>
            </div>
            {renderStatusBadge(shield?.transitionGuard === false ? 'warning' : 'safe', 'Активен', 'warning', 'error')}
          </div>

          <div className="px-4 py-3.5 flex items-center justify-between gap-4">
            <div className="flex items-start gap-3 min-w-0">
              <Shield className="w-4 h-4 text-valtis-cyan shrink-0 mt-0.5" strokeWidth={1.6} />
              <div className="min-w-0">
                <div className="text-[#F8FAFC] font-medium">Kill Switch (WFP)</div>
                <div className="text-[11px] text-[#94A3B8] mt-0.5">
                  Блокирует исходящий трафик вне туннеля при обрыве (в режимах TUN и Mixed + TUN).
                </div>
                {ksStatus && (
                  <div className="mt-1 font-mono text-[10px] text-[#64748B]">
                    Служба {ksStatus.serviceName || 'ValtisNext'}:{' '}
                    {ksStatus.running
                      ? `RUNNING · активных фильтров: ${ksStatus.filterCount}`
                      : ksStatus.message || 'не запущена'}
                  </div>
                )}
              </div>
            </div>
            <ToggleSwitch checked={killSwitchEnabled} onChange={onToggleKillSwitch} ariaLabel="Kill Switch WFP" />
          </div>

          {leakPol && (
            <>
              <div className="px-4 py-3 flex items-center justify-between gap-4">
                <div>
                  <div className="text-[#F8FAFC] font-medium">DNS Fail-Closed</div>
                  <div className="text-[11px] text-[#94A3B8]">Разрывать соединение при обнаружении DNS мимо туннеля</div>
                </div>
                <ToggleSwitch
                  checked={leakPol.enforceDnsFailClosed}
                  ariaLabel="DNS Fail-Closed"
                  onChange={(checked) => {
                    const prev = leakPol
                    const next = { ...leakPol, enforceDnsFailClosed: checked }
                    setLeakPol(next)
                    setErr('')
                    void UpdateLeakPolicy(next).catch((e: unknown) => {
                      setLeakPol(prev)
                      setErr(e instanceof Error ? e.message : String(e))
                    })
                  }}
                />
              </div>

              <div className="px-4 py-3 flex items-center justify-between gap-4">
                <div>
                  <div className="text-[#F8FAFC] font-medium">Блокировка нетуннелируемого IPv6</div>
                  <div className="text-[11px] text-[#94A3B8]">Исключает раскрытие реального IPv6 провайдера</div>
                </div>
                <ToggleSwitch
                  checked={leakPol.blockUntunneledIpv6}
                  ariaLabel="Блокировка IPv6"
                  onChange={(checked) => {
                    const prev = leakPol
                    const next = { ...leakPol, blockUntunneledIpv6: checked }
                    setLeakPol(next)
                    setErr('')
                    void UpdateLeakPolicy(next).catch((e: unknown) => {
                      setLeakPol(prev)
                      setErr(e instanceof Error ? e.message : String(e))
                    })
                  }}
                />
              </div>
            </>
          )}
        </div>
      </div>

      {/* Leak Status Rows */}
      <div className="space-y-2">
        <h3 className="text-[11px] font-semibold text-[#94A3B8] uppercase tracking-wider">Проверка утечек</h3>
        {!leaks ? (
          <div className="vt-panel rounded-xl px-4 py-6 text-center space-y-2.5">
            <div className="text-xs text-[#94A3B8]">Проверки утечек DNS, IPv6 и WebRTC еще не запускались.</div>
            <div>
              <TactileButton
                variant="accent"
                size="sm"
                loading={busyCheck}
                onClick={() => void handleRunLeakCheck()}
                icon={<RefreshCw className="w-3.5 h-3.5" strokeWidth={1.6} />}
              >
                <span>Запустить leak test</span>
              </TactileButton>
            </div>
          </div>
        ) : (
          <div className="vt-panel rounded-xl divide-y divide-white/[0.07]">
            <div className="px-4 py-3 flex items-center justify-between gap-4">
              <div className="flex items-start gap-3 min-w-0">
                <Globe className="w-4 h-4 text-[#94A3B8] shrink-0 mt-0.5" strokeWidth={1.6} />
                <div className="min-w-0">
                  <div className="text-[#F8FAFC] font-medium">DNS</div>
                  <div className="text-[11px] font-mono text-[#94A3B8] mt-0.5 break-words">
                    {leaks?.dns?.detail || 'DoH активен · запросы направляются через защищенный резолвер'}
                  </div>
                </div>
              </div>
              {renderStatusBadge(dnsStatus, 'DoH · OK', 'warning', 'blocked')}
            </div>

            <div className="px-4 py-3 flex items-center justify-between gap-4">
              <div className="flex items-start gap-3 min-w-0">
                <Network className="w-4 h-4 text-[#94A3B8] shrink-0 mt-0.5" strokeWidth={1.6} />
                <div className="min-w-0">
                  <div className="text-[#F8FAFC] font-medium">IPv6</div>
                  <div className="text-[11px] font-mono text-[#94A3B8] mt-0.5 break-words">
                    {leaks?.ipv6?.detail || 'Нетуннелируемый IPv6 заблокирован политикой'}
                  </div>
                </div>
              </div>
              {renderStatusBadge(ipv6Status, 'blocked · OK', 'warning', 'leak')}
            </div>

            <div className="px-4 py-3 flex items-center justify-between gap-4">
              <div className="flex items-start gap-3 min-w-0">
                <Radio className="w-4 h-4 text-[#94A3B8] shrink-0 mt-0.5" strokeWidth={1.6} />
                <div className="min-w-0">
                  <div className="text-[#F8FAFC] font-medium">WebRTC</div>
                  <div className="text-[11px] font-mono text-[#94A3B8] mt-0.5 break-words">
                    {leaks?.webrtc?.detail || 'Рекомендуется отключить Non-Proxied UDP в настройках браузера'}
                  </div>
                  {leaks?.webrtc?.guidance && (
                    <div className="text-[11px] text-[#64748B] mt-1">{leaks.webrtc.guidance}</div>
                  )}
                </div>
              </div>
              {renderStatusBadge(webrtcStatus, 'OK', 'warning', 'leak')}
            </div>
          </div>
        )}
      </div>

      {/* Certificate / Ed25519 Fingerprint */}
      <div className="space-y-2">
        <h3 className="text-[11px] font-semibold text-[#94A3B8] uppercase tracking-wider">Сертификат и подпись</h3>
        <div className="vt-panel rounded-xl px-4 py-3 flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-start gap-3 min-w-0 flex-1">
            <Fingerprint className="w-4 h-4 text-[#94A3B8] shrink-0 mt-0.5" strokeWidth={1.6} />
            <div className="min-w-0">
              <div className="text-[#F8FAFC] font-medium">Отпечаток подписи (Ed25519)</div>
              <div className="mt-1 font-mono text-[11px] text-[#94A3B8] break-all select-text">{fingerprint}</div>
            </div>
          </div>
          <div className="flex items-center gap-1.5 shrink-0">
            <TactileButton
              variant="secondary"
              size="sm"
              onClick={() => void copyFingerprint()}
              icon={
                copiedFp ? (
                  <Check className="w-3.5 h-3.5 text-[#34D399]" strokeWidth={1.6} />
                ) : (
                  <Copy className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />
                )
              }
            >
              <span>{copiedFp ? 'Скопировано' : 'Копировать'}</span>
            </TactileButton>
          </div>
        </div>
      </div>
    </div>
  )
}
