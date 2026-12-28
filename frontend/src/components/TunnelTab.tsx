import React, { useCallback, useEffect, useState } from 'react'
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  Lock,
  Save,
  Shield,
  ShieldAlert,
  ShieldOff,
  Wifi,
  Wrench,
  XCircle,
} from 'lucide-react'
import {
  ApplySuggestedFreePort,
  GetExternalVPNWarning,
  GetTUNServiceStatus,
  GetTunnelStatus,
  InstallTUNService,
  RunVPN9StepDiagnostics,
  SetTunnelMode,
  UpdateTunnelConfig,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { ExternalVPNWarning, TUNServiceInfo, VPN9StepReport } from '../../wailsjs/valtis-next/backend/core/models'
import {
  KillSwitchSupportLevel,
  TunnelConfig,
  TunnelMode,
  type TunnelStatus,
} from '../../wailsjs/valtis-next/backend/tunnel/models'
import { LANShareModal } from './LANShareModal'
import { RadioDot, TactileButton, ToggleSwitch } from './ui/Controls'
import { useConnectionStore } from '../stores/useConnectionStore'
import { useSettingsStore } from '../stores/useSettingsStore'

const PROXY_ONLY_MODES = new Set<TunnelMode>([
  TunnelMode.ModeSOCKS5,
  TunnelMode.ModeHTTP,
  TunnelMode.ModeSystemProxy,
])

export const TunnelTab: React.FC = () => {
  const [status, setStatus] = useState<TunnelStatus | null>(null)
  const [draft, setDraft] = useState<TunnelConfig | null>(null)
  const [numInputs, setNumInputs] = useState({ socks5: '', http: '', tproxy: '', mtu: '' })
  const [saving, setSaving] = useState(false)
  const [notice, setNotice] = useState('')
  const [error, setError] = useState('')
  const [confirmMode, setConfirmMode] = useState<TunnelMode | null>(null)
  const [extWarn, setExtWarn] = useState<ExternalVPNWarning | null>(null)
  const [tunSvc, setTunSvc] = useState<TUNServiceInfo | null>(null)
  const [installingSvc, setInstallingSvc] = useState(false)
  const [diagReport, setDiagReport] = useState<VPN9StepReport | null>(null)
  const [diagBusy, setDiagBusy] = useState(false)
  const [showLanWizard, setShowLanWizard] = useState(false)
  const connState = useConnectionStore((s) => s.status?.state || 'IDLE')
  const globalKillSwitchEnabled = useSettingsStore((s) => s.settings?.killSwitch !== false)

  const syncDraftWithInputs = (cfg: TunnelConfig) => {
    const next = TunnelConfig.createFrom(cfg)
    setDraft(next)
    setNumInputs({
      socks5: String(next.socks5Port || 20808),
      http: String(next.httpPort || 20809),
      tproxy: String(next.tproxyPort || 1081),
      mtu: String(next.mtu || 1420),
    })
  }

  const load = useCallback(async () => {
    try {
      const [st, warn, svc] = await Promise.all([
        GetTunnelStatus(),
        GetExternalVPNWarning().catch(() => null),
        GetTUNServiceStatus().catch(() => null),
      ])
      setStatus(st)
      syncDraftWithInputs(st.config)
      if (warn) setExtWarn(warn)
      if (svc) setTunSvc(svc)
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }, [])

  const handleInstallTUNService = async () => {
    setInstallingSvc(true)
    setError('')
    setNotice('')
    try {
      const info = await InstallTUNService()
      setTunSvc(info)
      await load()
      setNotice('Служба ValtisNext установлена и запущена · режим переключен на TUN (valtis-tun0).')
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setInstallingSvc(false)
    }
  }

  const runDiag = async () => {
    setDiagBusy(true)
    try {
      const rep = await RunVPN9StepDiagnostics()
      setDiagReport(rep)
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setDiagBusy(false)
    }
  }

  useEffect(() => {
    void load()
  }, [load])

  const isModeAllowed = (m: TunnelMode): boolean => {
    if (!status) return true
    if (status.providerLocked && m !== status.config.mode) return false
    if (!status.allowedModes || status.allowedModes.length === 0) return true
    return status.allowedModes.includes(m)
  }

  const handleSelectMode = (target: TunnelMode) => {
    if (!draft || !isModeAllowed(target)) return
    const currentlyProtected =
      draft.mode === TunnelMode.ModeTUN ||
      (draft.mode === TunnelMode.ModeMixed && draft.mixed?.enableTun)
    if (currentlyProtected && PROXY_ONLY_MODES.has(target)) {
      setConfirmMode(target)
      return
    }
    setDraft(TunnelConfig.createFrom({ ...draft, mode: target }))
    setNotice('')
    setError('')
  }

  const confirmKillSwitchDrop = () => {
    if (!draft || !confirmMode) return
    setDraft(TunnelConfig.createFrom({ ...draft, mode: confirmMode }))
    setConfirmMode(null)
  }

  const handleSave = async () => {
    if (!draft) return
    const parsePort = (raw: string, fallback: number, min = 1024, max = 65535) => {
      const n = Number.parseInt(raw.trim(), 10)
      if (Number.isNaN(n) || n < min || n > max) return fallback
      return n
    }
    const payload = TunnelConfig.createFrom({
      ...draft,
      socks5Port: parsePort(numInputs.socks5, draft.socks5Port || 20808, 1024, 65535),
      httpPort: parsePort(numInputs.http, draft.httpPort || 20809, 1024, 65535),
      tproxyPort: parsePort(numInputs.tproxy, draft.tproxyPort || 1081, 1024, 65535),
      mtu: parsePort(numInputs.mtu, draft.mtu || 1420, 576, 9000),
    })
    setSaving(true)
    setNotice('')
    setError('')
    try {
      const updated = await UpdateTunnelConfig(payload)
      setStatus(updated)
      syncDraftWithInputs(updated.config)
      setNotice('Настройки туннеля сохранены и применены.')
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e))
      await load()
    } finally {
      setSaving(false)
    }
  }

  const handleApplyFreePort = async () => {
    setSaving(true)
    setError('')
    setNotice('')
    try {
      const updated = await ApplySuggestedFreePort()
      setStatus(updated)
      syncDraftWithInputs(updated.config)
      setNotice('Свободный порт применен.')
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setSaving(false)
    }
  }

  const handleSwitchSuggestedMode = async (m: TunnelMode) => {
    setSaving(true)
    setError('')
    setNotice('')
    try {
      const updated = await SetTunnelMode(m)
      setStatus(updated)
      syncDraftWithInputs(updated.config)
      setNotice(`Режим переключен на ${m.toUpperCase()}.`)
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setSaving(false)
    }
  }

  if (!status || !draft) {
    return <div className="py-6 text-xs text-[#94A3B8]">Загрузка режимов туннеля...</div>
  }

  const ksPreviewSupport: KillSwitchSupportLevel =
    draft.mode === TunnelMode.ModeTUN
      ? KillSwitchSupportLevel.KillSwitchFull
      : draft.mode === TunnelMode.ModeTProxy
        ? KillSwitchSupportLevel.KillSwitchPartial
        : draft.mode === TunnelMode.ModeMixed && draft.mixed?.enableTun
          ? KillSwitchSupportLevel.KillSwitchFull
          : KillSwitchSupportLevel.KillSwitchNone

  return (
    <div className="space-y-6 text-xs">
      {/* Kill Switch Drop Confirmation Modal */}
      {confirmMode && (
        <div
          className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4"
          onClick={() => setConfirmMode(null)}
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="vt-panel vt-modal-enter w-full max-w-md max-h-[calc(100vh-2rem)] overflow-y-auto rounded-xl p-5 space-y-4"
          >
            <div className="flex items-center gap-2 text-[#FBBF24] text-sm font-semibold">
              <AlertTriangle className="w-4 h-4 shrink-0" strokeWidth={1.6} />
              <span>Kill Switch будет отключен</span>
            </div>
            <p className="text-[#94A3B8] leading-relaxed">
              При переходе в режим <strong className="text-[#F8FAFC] uppercase">{confirmMode}</strong> системный WFP Kill Switch перестает блокировать трафик приложений вне локального прокси. Для полной защиты используйте TUN или Mixed (с TUN).
            </p>
            <div className="flex justify-end gap-2 pt-1">
              <TactileButton variant="secondary" size="sm" onClick={() => setConfirmMode(null)}>
                Отмена
              </TactileButton>
              <TactileButton variant="primary" size="sm" onClick={confirmKillSwitchDrop}>
                Продолжить
              </TactileButton>
            </div>
          </div>
        </div>
      )}

      {/* Header */}
      <div className="flex items-center justify-between gap-3 pb-3 border-b border-white/[0.08]">
        <div>
          <h2 className="text-sm font-semibold text-[#F8FAFC]">Режим туннеля</h2>
          <p className="text-[#94A3B8] mt-0.5">
            Маршрутизация трафика в sing-box: локальный Mixed/Proxy (без прав администратора) или системный TUN.
          </p>
        </div>
        <TactileButton
          variant="primary"
          size="md"
          loading={saving}
          onClick={() => void handleSave()}
          icon={<Save className="w-3.5 h-3.5" strokeWidth={1.7} />}
        >
          <span>{saving ? 'Применение...' : 'Применить'}</span>
        </TactileButton>
      </div>

      {/* External VPN Warning */}
      {extWarn?.detected && (
        <div className="px-3.5 py-2.5 rounded-lg bg-[#F59E0B]/10 border border-[#F59E0B]/40 flex items-start gap-2.5 text-[#FBBF24]">
          <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" strokeWidth={1.6} />
          <div>
            <div className="font-medium">Обнаружен другой VPN-клиент</div>
            <div className="text-[11px] text-[#F1F5F9]/85 mt-0.5">{extWarn.message}</div>
          </div>
        </div>
      )}

      {/* ValtisNext LocalSystem TUN Service Card (HappService-style elevation-free Wintun adapter) */}
      {tunSvc && (
        <div
          className={`px-3.5 py-2.5 rounded-lg border flex items-center justify-between gap-3 ${
            tunSvc.canUseTun
              ? 'bg-[#10B981]/10 border-[#10B981]/35 text-[#34D399]'
              : 'bg-[#06E5E5]/10 border-[#06E5E5]/35 text-[#67E8F9]'
          }`}
        >
          <div className="flex items-start gap-2.5 min-w-0">
            {tunSvc.canUseTun ? (
              <CheckCircle2 className="w-4 h-4 shrink-0 mt-0.5" strokeWidth={1.6} />
            ) : (
              <Wrench className="w-4 h-4 shrink-0 mt-0.5" strokeWidth={1.6} />
            )}
            <div className="min-w-0">
              <div className="font-medium">
                {tunSvc.serviceRunning
                  ? 'Служба TUN (ValtisNext · Wintun) активна'
                  : tunSvc.canUseTun
                    ? 'TUN-адаптер (valtis-tun0) доступен'
                    : 'Служба TUN (ValtisNext) не установлена'}
              </div>
              <div className="text-[11px] opacity-85 mt-0.5 leading-snug">{tunSvc.message}</div>
            </div>
          </div>
          {!tunSvc.serviceRunning && tunSvc.wintunPresent && isModeAllowed(TunnelMode.ModeTUN) && (
            <TactileButton
              variant="accent"
              size="sm"
              loading={installingSvc}
              onClick={() => void handleInstallTUNService()}
            >
              {installingSvc ? 'Установка...' : 'Установить TUN-службу'}
            </TactileButton>
          )}
        </div>
      )}

      {/* Kill Switch Indicator Strip */}
      <div
        className={`px-3.5 py-2.5 rounded-lg border flex items-center justify-between gap-3 ${
          ksPreviewSupport === KillSwitchSupportLevel.KillSwitchFull && globalKillSwitchEnabled
            ? 'bg-[#10B981]/10 border-[#10B981]/35 text-[#34D399]'
            : 'bg-[#F59E0B]/10 border-[#F59E0B]/35 text-[#FBBF24]'
        }`}
      >
        <div className="flex items-center gap-2.5">
          {ksPreviewSupport === KillSwitchSupportLevel.KillSwitchFull && globalKillSwitchEnabled ? (
            <Shield className="w-4 h-4 shrink-0" strokeWidth={1.6} />
          ) : ksPreviewSupport === KillSwitchSupportLevel.KillSwitchPartial && globalKillSwitchEnabled ? (
            <ShieldAlert className="w-4 h-4 shrink-0" strokeWidth={1.6} />
          ) : (
            <ShieldOff className="w-4 h-4 shrink-0" strokeWidth={1.6} />
          )}
          <div className="font-medium">
            {!globalKillSwitchEnabled
              ? 'Kill Switch выключен в разделе Безопасность'
              : ksPreviewSupport === KillSwitchSupportLevel.KillSwitchFull
                ? draft.mode !== status.config.mode || Boolean(draft.mixed?.enableTun) !== Boolean(status.config.mixed?.enableTun)
                  ? 'Черновик: после нажатия «Применить» будет доступна полная защита Kill Switch через TUN'
                  : connState === 'CONNECTED'
                    ? 'Kill Switch активен (полная защита через TUN)'
                    : 'Kill Switch готов к работе (включится при подключении через TUN)'
                : ksPreviewSupport === KillSwitchSupportLevel.KillSwitchPartial
                  ? 'Kill Switch: частичная защита (TProxy)'
                  : 'Kill Switch не активен в прокси-режиме (работа без прав администратора)'}
          </div>
        </div>
        {status.systemProxyApplied && (
          <span className="shrink-0 font-mono text-[11px] text-valtis-cyan">
            WinINET {status.systemProxyAddress}
          </span>
        )}
      </div>

      {/* Conflict Resolution Strip */}
      {status.conflictMessage && (
        <div className="px-3.5 py-2.5 rounded-lg bg-[#F59E0B]/10 border border-[#F59E0B]/40 flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2 text-[#FBBF24]">
            <AlertTriangle className="w-4 h-4 shrink-0" strokeWidth={1.6} />
            <span>{status.conflictMessage}</span>
          </div>
          <div className="flex items-center gap-2">
            {status.conflictKind === 'port' && status.suggestedPort && status.suggestedPort > 0 && (
              <TactileButton
                variant="primary"
                size="xs"
                onClick={() => void handleApplyFreePort()}
                icon={<Wrench className="w-3.5 h-3.5" strokeWidth={1.6} />}
              >
                <span>Порт :{status.suggestedPort}</span>
              </TactileButton>
            )}
            {status.conflictKind === 'tun' && status.suggestedMode && (
              <TactileButton
                variant="primary"
                size="xs"
                onClick={() => void handleSwitchSuggestedMode(status.suggestedMode!)}
              >
                Переключить на {status.suggestedMode.toUpperCase()}
              </TactileButton>
            )}
          </div>
        </div>
      )}

      {error && (
        <div className="px-3.5 py-2 rounded-lg bg-[#EF4444]/10 border border-[#EF4444]/40 text-[#FCA5A5] font-mono text-[11px]">
          {error}
        </div>
      )}
      {notice && (
        <div className="px-3.5 py-2 rounded-lg bg-[#10B981]/10 border border-[#10B981]/35 text-[#34D399] font-mono text-[11px] flex items-center gap-1.5">
          <CheckCircle2 className="w-3.5 h-3.5" strokeWidth={1.6} />
          <span>{notice}</span>
        </div>
      )}

      {/* 6 Modes Sculpted Radio List */}
      <div className="vt-panel rounded-xl divide-y divide-white/[0.07] overflow-hidden">
        {(status.modes || []).map((m) => {
          const allowed = isModeAllowed(m.id)
          const selected = draft.mode === m.id
          const isMixedSelected = selected && m.id === TunnelMode.ModeMixed
          return (
            <div key={m.id} className={!allowed ? 'opacity-45' : ''}>
              <button
                type="button"
                disabled={!allowed}
                onClick={() => handleSelectMode(m.id)}
                className={`w-full px-4 py-3 flex items-start gap-3 text-left transition-colors duration-150 ${
                  allowed ? 'cursor-pointer hover:bg-white/[0.03]' : 'cursor-not-allowed'
                } ${selected ? 'bg-valtis-cyan/[0.06]' : ''}`}
              >
                <RadioDot checked={selected} disabled={!allowed} />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <span className="font-medium text-[#F8FAFC]">{m.shortLabel}</span>
                      <span className="text-[11px] text-[#94A3B8]">{m.name}</span>
                    </div>
                    <div className="flex items-center gap-1.5 shrink-0 font-mono text-[10px]">
                      {!allowed && (
                        <span className="inline-flex items-center gap-1 text-[#FCA5A5]">
                          <Lock className="w-3 h-3" strokeWidth={1.6} />
                          Заблокировано
                        </span>
                      )}
                      {m.requiresAdmin && (
                        <span className="px-1.5 py-0.5 rounded bg-white/[0.05] text-[#94A3B8]">Admin</span>
                      )}
                      <span
                        className={
                          m.killSwitchSupport === KillSwitchSupportLevel.KillSwitchFull
                            ? 'text-[#34D399]'
                            : m.killSwitchSupport === KillSwitchSupportLevel.KillSwitchPartial
                              ? 'text-[#FBBF24]'
                              : 'text-[#64748B]'
                        }
                      >
                        {m.killSwitchSupport === KillSwitchSupportLevel.KillSwitchFull
                          ? 'KS: ON'
                          : m.killSwitchSupport === KillSwitchSupportLevel.KillSwitchPartial
                            ? 'KS: Partial'
                            : 'KS: OFF'}
                      </span>
                    </div>
                  </div>
                  <p className="text-[11px] text-[#94A3B8] mt-0.5">{m.description}</p>
                </div>
              </button>

              {/* Inline Mixed Sub-Switches */}
              {isMixedSelected && (
                <div className="px-4 py-3 pl-11 border-t border-white/[0.06] bg-[#0B0E13] grid grid-cols-1 sm:grid-cols-2 gap-3">
                  {(
                    [
                      { key: 'enableTun', label: 'TUN интерфейс (Admin, Kill Switch)' },
                      { key: 'enableSocks5', label: `SOCKS5 вход (:${draft.socks5Port})` },
                      { key: 'enableHttp', label: `HTTP Proxy (:${draft.httpPort})` },
                      { key: 'enableSystemProxy', label: 'Windows System Proxy (WinINET)' },
                    ] as const
                  ).map((opt) => (
                    <div key={opt.key} className="flex items-center justify-between gap-2">
                      <span className="text-[11px] text-[#CBD5E1]">{opt.label}</span>
                      <ToggleSwitch
                        checked={Boolean(draft.mixed?.[opt.key])}
                        disabled={Boolean(status.providerLocked && opt.key === 'enableTun' && status.config.mixed?.enableTun)}
                        ariaLabel={opt.label}
                        onChange={(checked) =>
                          setDraft(
                            TunnelConfig.createFrom({
                              ...draft,
                              mixed: { ...draft.mixed, [opt.key]: checked },
                            }),
                          )
                        }
                      />
                    </div>
                  ))}
                </div>
              )}
            </div>
          )
        })}
      </div>

      {/* Ports & Network Flat Rows */}
      <div className="space-y-2">
        <h3 className="text-[11px] font-semibold text-[#94A3B8] uppercase tracking-wider">Порты и доступ</h3>
        <div className="vt-panel rounded-xl divide-y divide-white/[0.07]">
          <div className="px-4 py-3 grid grid-cols-2 sm:grid-cols-4 gap-3">
            <label className="space-y-1">
              <span className="text-[11px] text-[#94A3B8]">SOCKS5 порт</span>
              <input
                type="text"
                inputMode="numeric"
                value={numInputs.socks5}
                onChange={(e) => {
                  const v = e.target.value.replace(/[^\d]/g, '').slice(0, 5)
                  setNumInputs((s) => ({ ...s, socks5: v }))
                }}
                className="vt-input w-full px-2.5 py-1.5 font-mono"
              />
            </label>
            <label className="space-y-1">
              <span className="text-[11px] text-[#94A3B8]">HTTP порт</span>
              <input
                type="text"
                inputMode="numeric"
                value={numInputs.http}
                onChange={(e) => {
                  const v = e.target.value.replace(/[^\d]/g, '').slice(0, 5)
                  setNumInputs((s) => ({ ...s, http: v }))
                }}
                className="vt-input w-full px-2.5 py-1.5 font-mono"
              />
            </label>
            <label className="space-y-1">
              <span className="text-[11px] text-[#94A3B8]">TProxy порт</span>
              <input
                type="text"
                inputMode="numeric"
                value={numInputs.tproxy}
                onChange={(e) => {
                  const v = e.target.value.replace(/[^\d]/g, '').slice(0, 5)
                  setNumInputs((s) => ({ ...s, tproxy: v }))
                }}
                className="vt-input w-full px-2.5 py-1.5 font-mono"
              />
            </label>
            <label className="space-y-1">
              <span className="text-[11px] text-[#94A3B8]">TUN MTU</span>
              <input
                type="text"
                inputMode="numeric"
                value={numInputs.mtu}
                onChange={(e) => {
                  const v = e.target.value.replace(/[^\d]/g, '').slice(0, 4)
                  setNumInputs((s) => ({ ...s, mtu: v }))
                }}
                className="vt-input w-full px-2.5 py-1.5 font-mono"
              />
            </label>
          </div>

          <div className="px-4 py-3 grid grid-cols-1 sm:grid-cols-3 gap-3">
            <label className="space-y-1">
              <span className="text-[11px] text-[#94A3B8]">Bind адрес</span>
              <input
                value={draft.allowLan ? '0.0.0.0' : draft.bindAddr}
                disabled={draft.allowLan}
                onChange={(e) => setDraft(TunnelConfig.createFrom({ ...draft, bindAddr: e.target.value }))}
                className="vt-input w-full px-2.5 py-1.5 font-mono disabled:opacity-50"
              />
            </label>
            <label className="space-y-1">
              <span className="text-[11px] text-[#94A3B8]">
                {draft.allowLan ? 'Логин LAN (обязателен, автогенерация)' : 'Логин (опционально)'}
              </span>
              <input
                value={draft.username || ''}
                onChange={(e) => setDraft(TunnelConfig.createFrom({ ...draft, username: e.target.value }))}
                placeholder={draft.allowLan ? 'будет сгенерирован автоматически' : 'без авторизации'}
                className="vt-input w-full px-2.5 py-1.5 font-mono placeholder-[#64748B]"
              />
            </label>
            <label className="space-y-1">
              <span className="text-[11px] text-[#94A3B8]">
                {draft.allowLan ? 'Пароль LAN (обязателен, автогенерация)' : 'Пароль (опционально)'}
              </span>
              <input
                type="password"
                value={draft.password || ''}
                onChange={(e) => setDraft(TunnelConfig.createFrom({ ...draft, password: e.target.value }))}
                placeholder={draft.allowLan ? 'автогенерация если пусто' : '********'}
                className="vt-input w-full px-2.5 py-1.5 font-mono placeholder-[#64748B]"
              />
            </label>
          </div>

          <div className="px-4 py-3 flex flex-wrap items-center justify-between gap-3">
            <div>
              <div className="text-[#F8FAFC] font-medium">Разрешить подключения из LAN / Wi-Fi</div>
              <div className="text-[11px] text-[#94A3B8]">Слушать на 0.0.0.0 вместо 127.0.0.1 и раздавать VPN на телефон, PS5, Smart TV</div>
            </div>
            <div className="flex items-center gap-3">
              <TactileButton
                variant="secondary"
                size="xs"
                onClick={() => setShowLanWizard(true)}
                icon={<Wifi className="w-3.5 h-3.5 text-[#00FFFF]" strokeWidth={1.6} />}
              >
                <span>Мастер Wi-Fi / LAN</span>
              </TactileButton>
              <ToggleSwitch
                checked={Boolean(draft.allowLan)}
                ariaLabel="Разрешить LAN"
                onChange={(checked) => setDraft(TunnelConfig.createFrom({ ...draft, allowLan: checked }))}
              />
            </div>
          </div>
        </div>
      </div>

      <LANShareModal
        open={showLanWizard}
        onClose={() => {
          setShowLanWizard(false)
          void load()
        }}
      />

      {/* 9-Step Live VPN Connection Diagnostics */}
      <div className="space-y-2">
        <div className="flex items-center justify-between gap-2">
          <div>
            <h3 className="text-[11px] font-semibold text-[#94A3B8] uppercase tracking-wider">
              Диагностика подключения (9 шагов)
            </h3>
            <p className="text-[11px] text-[#64748B] mt-0.5">
              Проверка Happ/xray, TUN-адаптеров, портов, ядра sing-box, SOCKS5, HTTP, WinINET, внешнего IP и логов.
            </p>
          </div>
          <TactileButton
            variant="accent"
            size="sm"
            loading={diagBusy}
            onClick={() => void runDiag()}
            icon={<Activity className="w-3.5 h-3.5" strokeWidth={1.6} />}
          >
            <span>{diagBusy ? 'Проверка...' : 'Запустить диагностику'}</span>
          </TactileButton>
        </div>

        {diagReport && (
          <div className="vt-panel rounded-xl overflow-hidden">
            <div className="px-4 py-2.5 border-b border-white/[0.07] flex flex-wrap items-center gap-4 text-[11px] font-mono text-[#94A3B8]">
              <span>Время: {diagReport.timestamp}</span>
              {diagReport.directIp && (
                <span>
                  Прямой IP: <strong className="text-[#F8FAFC]">{diagReport.directIp}</strong>
                </span>
              )}
              {diagReport.socksIp && (
                <span>
                  SOCKS5 IP: <strong className="text-[#34D399]">{diagReport.socksIp}</strong>
                </span>
              )}
              {diagReport.httpProxyIp && (
                <span>
                  HTTP IP: <strong className="text-[#34D399]">{diagReport.httpProxyIp}</strong>
                </span>
              )}
            </div>
            <div className="divide-y divide-white/[0.06]">
              {(diagReport.steps || []).map((stp) => (
                <div key={stp.step} className="px-4 py-2.5 flex items-start gap-2.5 text-[11px]">
                  {stp.status === 'ok' ? (
                    <CheckCircle2 className="w-4 h-4 text-[#10B981] shrink-0 mt-0.5" strokeWidth={1.6} />
                  ) : stp.status === 'warn' ? (
                    <AlertTriangle className="w-4 h-4 text-[#F59E0B] shrink-0 mt-0.5" strokeWidth={1.6} />
                  ) : (
                    <XCircle className="w-4 h-4 text-[#EF4444] shrink-0 mt-0.5" strokeWidth={1.6} />
                  )}
                  <div className="min-w-0 flex-1">
                    <div className="font-medium text-[#F8FAFC]">
                      {stp.step}/9. {stp.title}
                    </div>
                    <div className="font-mono text-[10px] text-[#94A3B8] break-words mt-0.5">{stp.detail}</div>
                  </div>
                </div>
              ))}
            </div>
            {diagReport.singBoxLogTail && diagReport.singBoxLogTail.length > 0 && (
              <pre className="p-3 border-t border-white/[0.07] bg-[#0B0E13] font-mono text-[10px] text-[#94A3B8] max-h-40 overflow-y-auto whitespace-pre-wrap">
                {diagReport.singBoxLogTail.join('\n')}
              </pre>
            )}
          </div>
        )}
      </div>
    </div>
  )
}
