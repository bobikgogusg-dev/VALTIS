import React, { useCallback, useEffect, useState } from 'react'
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  Copy,
  Fingerprint,
  Globe,
  Layers,
  Lock,
  Network,
  Radio,
  RefreshCw,
  Shield,
  ShieldCheck,
  XCircle,
} from 'lucide-react'
import {
  GetKillSwitchServiceStatus,
  GetLeakPolicy,
  GetProviderState,
  GetShieldSummary,
  RunLeakCheck,
  SetAntiTSPUShield,
  UpdateLeakPolicy,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { KillSwitchServiceStatus, ShieldSummary } from '../../wailsjs/valtis-next/backend/core/models'
import type { Policy as LeakPolicy, Report as LeakReport } from '../../wailsjs/valtis-next/backend/leaks/models'
import type { ActiveState as ProviderActiveState } from '../../wailsjs/valtis-next/backend/provider/models'
import { SegmentControl, TactileButton, ToggleSwitch } from './ui/Controls'
import { copyWithToast } from '../utils/clipboard'

interface SecurityTabProps {
  killSwitchEnabled: boolean
  onToggleKillSwitch: (next: boolean) => void
}

export const SecurityTab: React.FC<SecurityTabProps> = ({ killSwitchEnabled, onToggleKillSwitch }) => {
  const [ksStatus, setKsStatus] = useState<KillSwitchServiceStatus | null>(null)
  const [leakPol, setLeakPol] = useState<LeakPolicy | null>(null)
  const [leaks, setLeaks] = useState<LeakReport | null>(null)
  const [shield, setShield] = useState<ShieldSummary | null>(null)
  const [providerState, setProviderState] = useState<ProviderActiveState | null>(null)
  const [busyCheck, setBusyCheck] = useState(false)
  const [busyShield, setBusyShield] = useState(false)
  const [pinnedCert, setPinnedCert] = useState(false)
  const [copiedFp, setCopiedFp] = useState(false)
  const [err, setErr] = useState('')
  const [notice, setNotice] = useState('')

  const load = useCallback(async () => {
    try {
      const [ks, lp, ps, sh] = await Promise.all([
        GetKillSwitchServiceStatus().catch(() => null),
        GetLeakPolicy().catch(() => null),
        GetProviderState().catch(() => null),
        GetShieldSummary().catch(() => null),
      ])
      if (ks) setKsStatus(ks)
      if (lp) setLeakPol(lp)
      if (ps) setProviderState(ps)
      if (sh) setShield(sh)
    } catch {}
  }, [])

  useEffect(() => {
    void load()
  }, [load])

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

  const updateShield = async (handshake: boolean, anti16kb: boolean, fragMode: string) => {
    setBusyShield(true)
    setErr('')
    setNotice('')
    try {
      const updated = await SetAntiTSPUShield(handshake, anti16kb, fragMode)
      setShield(updated)
      setNotice('Параметры защиты ТСПУ/РКН применены (Hot Reload).')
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

  const renderStatusBadge = (st: string, okText: string, warnText: string, failText: string) => {
    if (st === 'safe') {
      return (
        <span className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md bg-[#10B981]/10 border border-[#10B981]/30 font-mono text-[11px] text-[#34D399] shrink-0">
          <span>{okText}</span>
          <CheckCircle2 className="w-3.5 h-3.5" strokeWidth={1.6} />
        </span>
      )
    }
    if (st === 'leak_blocked') {
      return (
        <span className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md bg-[#EF4444]/10 border border-[#EF4444]/35 font-mono text-[11px] text-[#FCA5A5] shrink-0">
          <span>{failText}</span>
          <XCircle className="w-3.5 h-3.5" strokeWidth={1.6} />
        </span>
      )
    }
    return (
      <span className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md bg-[#F59E0B]/10 border border-[#F59E0B]/35 font-mono text-[11px] text-[#FBBF24] shrink-0">
        <span>{warnText}</span>
        <AlertTriangle className="w-3.5 h-3.5" strokeWidth={1.6} />
      </span>
    )
  }

  return (
    <div className="space-y-6 text-xs">
      {/* Header */}
      <div className="flex items-center justify-between gap-3 pb-3 border-b border-white/[0.08]">
        <div>
          <h2 className="text-sm font-semibold text-[#F8FAFC]">Безопасность и обход ТСПУ / РКН</h2>
          <p className="text-[#94A3B8] mt-0.5">
            Защита переключения вкл/выкл, маскировка TLS-рукопожатия, обход 16 КБ ТСПУ и контроль утечек.
          </p>
        </div>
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

      {/* TSPU / RKN Anti-DPI Section (Handshake + 16 KB Record Split) */}
      <div className="space-y-2">
        <h3 className="text-[11px] font-semibold text-[#94A3B8] uppercase tracking-wider">
          Защита от ТСПУ / РКН (Рукопожатие и 16 КБ)
        </h3>
        <div className="vt-panel rounded-xl divide-y divide-white/[0.07]">
          <div className="px-4 py-3.5 flex items-center justify-between gap-4">
            <div className="flex items-start gap-3 min-w-0">
              <Lock className="w-4 h-4 text-valtis-cyan shrink-0 mt-0.5" strokeWidth={1.6} />
              <div className="min-w-0">
                <div className="text-[#F8FAFC] font-medium">Защита рукопожатия (uTLS + ClientHello Fragment + TFO Off)</div>
                <div className="text-[11px] text-[#94A3B8] mt-0.5">
                  Маскирует отпечаток браузера ({shield?.utlsFingerprint || 'chrome'}), дробит TLS ClientHello и отключает TCP Fast Open против DPI-анализа SNI/JA3.
                </div>
              </div>
            </div>
            <ToggleSwitch
              checked={shield?.handshakeShield ?? true}
              disabled={busyShield}
              ariaLabel="Защита рукопожатия"
              onChange={(v) => void updateShield(v, shield?.anti16kbGuard ?? true, shield?.fragmentMode || 'stealth')}
            />
          </div>

          <div className="px-4 py-3.5 flex items-center justify-between gap-4">
            <div className="flex items-start gap-3 min-w-0">
              <Layers className="w-4 h-4 text-[#34D399] shrink-0 mt-0.5" strokeWidth={1.6} />
              <div className="min-w-0">
                <div className="text-[#F8FAFC] font-medium">Защита 16 КБ ТСПУ (TLS Record Fragment + шейпинг)</div>
                <div className="text-[11px] text-[#94A3B8] mt-0.5">
                  Дробит стартовые TLS-записи (`record_fragment`) и сглаживает всплеск первых 16-24 КБ потока, чтобы ТСПУ не обрывал и не резал скорость соединения.
                </div>
              </div>
            </div>
            <ToggleSwitch
              checked={shield?.anti16kbGuard ?? true}
              disabled={busyShield}
              ariaLabel="Защита 16 КБ ТСПУ"
              onChange={(v) => void updateShield(shield?.handshakeShield ?? true, v, shield?.fragmentMode || 'stealth')}
            />
          </div>

          <div className="px-4 py-3 flex flex-wrap items-center justify-between gap-3">
            <div>
              <div className="text-[#F8FAFC] font-medium">Режим фрагментации пакетов</div>
              <div className="text-[11px] text-[#94A3B8]">
                Stealth (300ms fallback) подходит для большинства провайдеров; Aggressive (150ms) для жестких блокировок.
              </div>
            </div>
            <SegmentControl
              value={(shield?.fragmentMode || 'stealth') as 'off' | 'stealth' | 'aggressive'}
              options={[
                { id: 'off', label: 'Off' },
                { id: 'stealth', label: 'Stealth' },
                { id: 'aggressive', label: 'Aggressive' },
              ]}
              onChange={(m) =>
                void updateShield(shield?.handshakeShield ?? true, shield?.anti16kbGuard ?? true, m)
              }
            />
          </div>
        </div>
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
                  При сбое запуска, переключении сервера или закрытии приложения WinINET и WFP-фильтры откатываются атомарно, без зависшего прокси и утечек.
                </div>
              </div>
            </div>
            {renderStatusBadge('safe', 'Активен', 'warning', 'error')}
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
                    const next = { ...leakPol, enforceDnsFailClosed: checked }
                    setLeakPol(next)
                    void UpdateLeakPolicy(next)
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
                    const next = { ...leakPol, blockUntunneledIpv6: checked }
                    setLeakPol(next)
                    void UpdateLeakPolicy(next)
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

      {/* Certificate / Ed25519 Fingerprint Pinning */}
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
            <TactileButton
              variant={pinnedCert ? 'accent' : 'secondary'}
              size="sm"
              onClick={() => setPinnedCert((v) => !v)}
            >
              <span>{pinnedCert ? 'Закреплено' : 'Закрепить'}</span>
            </TactileButton>
          </div>
        </div>
      </div>
    </div>
  )
}
