import React, { useCallback, useEffect, useRef, useState } from 'react'
import { AlertTriangle, ArrowLeft, CheckCircle2, EyeOff, KeyRound, Lock, RefreshCw, RotateCcw, ShieldAlert, Sliders } from 'lucide-react'
import {
  GetPingModeCatalog,
  GetSubscriptionPolicyView,
  ResetSubscriptionPolicy,
  UpdateSubscriptionPolicy,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type {
  SubscriptionPolicyEntry,
  SubscriptionPolicyPatch,
  SubscriptionPolicyView,
} from '../../wailsjs/valtis-next/backend/core/models'
import type { PingModeInfo } from '../../wailsjs/valtis-next/backend/probe/models'
import { useServersStore } from '../stores/useServersStore'
import { pushToast } from '../stores/useToastStore'
import { TactileButton, ToggleSwitch } from './ui/Controls'
import { InfoButton } from './ui/InfoButton'

export type ScopedTabId = 'security' | 'tunnel' | 'routing' | 'dns' | 'auto' | 'ping'

interface SubscriptionScopeBarProps {
  activeTab: ScopedTabId
  selectedSubId: string
  onSelectSubId: (subId: string) => void
  onBackToMain?: () => void
}

function getLockStateForTab(entry: SubscriptionPolicyEntry, tab: ScopedTabId): { locked: boolean; reason: string } {
  const l = entry.locks
  switch (tab) {
    case 'ping':
      return { locked: Boolean(l.ping), reason: l.pingReason || '' }
    case 'routing':
      return { locked: Boolean(l.routing), reason: l.routingReason || '' }
    case 'dns':
      return { locked: Boolean(l.dns), reason: l.dnsReason || '' }
    case 'tunnel':
      return { locked: Boolean(l.tunnel), reason: l.tunnelReason || '' }
    case 'auto': {
      // M1 fix: auto-refresh and hideServerIp are independent locks; full-section gate ONLY if BOTH are locked!
      const bothLocked = Boolean(l.autoRefresh) && Boolean(l.hideServerIp)
      return {
        locked: bothLocked,
        reason: l.autoRefreshReason || l.hideServerIpReason || '',
      }
    }
    case 'security':
      return { locked: Boolean(l.tspu), reason: l.tspuReason || '' }
  }
}

const TAB_TITLES: Record<ScopedTabId, string> = {
  ping: 'Пинг и проверка локаций',
  routing: 'Маршрутизация',
  dns: 'DNS и обход блокировок',
  tunnel: 'Режим туннеля',
  auto: 'Автообновление и скрытие IP',
  security: 'Защита ТСПУ 16 КБ',
}

export const SubscriptionScopeBar: React.FC<SubscriptionScopeBarProps> = ({
  activeTab,
  selectedSubId,
  onSelectSubId,
  onBackToMain,
}) => {
  const [view, setView] = useState<SubscriptionPolicyView | null>(null)
  const [pingModes, setPingModes] = useState<PingModeInfo[]>([])
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [savingCount, setSavingCount] = useState(0)
  const saving = savingCount > 0
  const [confirmReset, setConfirmReset] = useState(false)
  // H1 fix: key drafts strictly by subId so switching A -> B NEVER leaks A's draft into B!
  const [pingDrafts, setPingDrafts] = useState<Record<string, string>>({})
  const [dnsDrafts, setDnsDrafts] = useState<Record<string, string>>({})
  const loadGenRef = useRef(0)

  const syncDraftsFromView = useCallback((v: SubscriptionPolicyView, targetOnlySubId?: string) => {
    setPingDrafts((prev) => {
      const next = { ...prev }
      for (const s of v.subscriptions || []) {
        if (targetOnlySubId && s.subId !== targetOnlySubId) continue
        if (!targetOnlySubId && s.subId in prev) continue
        next[s.subId] = s.userPolicy?.customPingUrl || ''
      }
      return next
    })
    setDnsDrafts((prev) => {
      const next = { ...prev }
      for (const s of v.subscriptions || []) {
        if (targetOnlySubId && s.subId !== targetOnlySubId) continue
        if (!targetOnlySubId && s.subId in prev) continue
        next[s.subId] = s.userPolicy?.customDns || ''
      }
      return next
    })
  }, [])

  const loadView = useCallback(async () => {
    const gen = ++loadGenRef.current
    setLoading(true)
    setLoadError('')
    setConfirmReset(false)
    try {
      const [v, modes] = await Promise.all([
        GetSubscriptionPolicyView(selectedSubId),
        GetPingModeCatalog().catch(() => [] as PingModeInfo[]),
      ])
      if (gen !== loadGenRef.current) return
      setView(v)
      if (modes && modes.length > 0) setPingModes(modes)
      if (v) syncDraftsFromView(v)
    } catch (e: unknown) {
      if (gen !== loadGenRef.current) return
      setLoadError(e instanceof Error ? e.message : 'Не удалось загрузить политики подписок')
    } finally {
      if (gen === loadGenRef.current) setLoading(false)
    }
  }, [selectedSubId, syncDraftsFromView])

  useEffect(() => {
    void loadView()
  }, [loadView])

  if (loadError) {
    return (
      <div className="mb-5 vt-panel rounded-xl p-3.5 border border-amber-500/35 flex flex-wrap items-center justify-between gap-2 text-xs">
        <div className="flex items-center gap-2 text-amber-200">
          <AlertTriangle className="w-4 h-4 shrink-0" strokeWidth={1.7} />
          <span>Не удалось загрузить настройки подписок: {loadError}</span>
        </div>
        <TactileButton
          variant="secondary"
          size="xs"
          onClick={() => void loadView()}
          icon={<RefreshCw className="w-3.5 h-3.5" strokeWidth={1.6} />}
        >
          <span>Повторить</span>
        </TactileButton>
      </div>
    )
  }

  if (!view || !view.subscriptions || view.subscriptions.length === 0) {
    return null
  }

  const selectedEntry = view.subscriptions.find((s) => s.subId === selectedSubId) || null
  const lockInfo = selectedEntry ? getLockStateForTab(selectedEntry, activeTab) : { locked: false, reason: '' }
  const unlockedAlternatives = view.subscriptions.filter(
    (s) => s.subId !== selectedSubId && !getLockStateForTab(s, activeTab).locked,
  )
  const controlsDisabled = saving || loading || Boolean(loadError)

  const applyPatch = async (patch: SubscriptionPolicyPatch, okMsg: string) => {
    if (!selectedEntry || controlsDisabled) return
    const targetSubId = selectedEntry.subId
    const gen = ++loadGenRef.current
    setSavingCount((c) => c + 1)
    try {
      const updated = await UpdateSubscriptionPolicy(targetSubId, patch)
      if (gen !== loadGenRef.current) return
      setView(updated)
      if (updated) syncDraftsFromView(updated, targetSubId)
      void useServersStore.getState().sync()
      pushToast({ kind: 'success', message: okMsg })
    } catch (e: unknown) {
      if (gen === loadGenRef.current) {
        pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
      }
    } finally {
      setSavingCount((c) => Math.max(0, c - 1))
    }
  }

  const handleResetSub = async () => {
    if (!selectedEntry || controlsDisabled || lockInfo.locked) return
    const targetSubId = selectedEntry.subId
    const gen = ++loadGenRef.current
    setSavingCount((c) => c + 1)
    try {
      const updated = await ResetSubscriptionPolicy(targetSubId)
      if (gen !== loadGenRef.current) return
      setView(updated)
      if (updated) syncDraftsFromView(updated, targetSubId)
      setConfirmReset(false)
      void useServersStore.getState().sync()
      pushToast({ kind: 'info', message: `Все переопределения подписки «${selectedEntry.subName}» сброшены к общим` })
    } catch (e: unknown) {
      if (gen === loadGenRef.current) {
        pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
      }
    } finally {
      setSavingCount((c) => Math.max(0, c - 1))
    }
  }

  const curPingDraft = selectedEntry ? (pingDrafts[selectedEntry.subId] ?? selectedEntry.userPolicy?.customPingUrl ?? '') : ''
  const curDnsDraft = selectedEntry ? (dnsDrafts[selectedEntry.subId] ?? selectedEntry.userPolicy?.customDns ?? '') : ''

  return (
    <div className="mb-5 space-y-3">
      {/* Sticky Scope Selector */}
      <div className="vt-panel rounded-xl p-3 space-y-2.5 border border-white/[0.09]">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-xs font-medium text-[#E2E8F0]">
            <KeyRound className="w-3.5 h-3.5 text-[var(--valtis-primary)] shrink-0" strokeWidth={1.7} />
            <span>Область настроек ({TAB_TITLES[activeTab]})</span>
            <InfoButton
              tone="accent"
              heading="Изоляция настроек по подпискам"
              body="Каждый ключ (подписка) хранит собственные настройки отдельно. Если вы добавите 2-й или 3-й ключ, настройки 1-го ключа НЕ сбросятся и НЕ сломаются. Приоритет: Замок владельца ключа -> Ваши настройки для этой подписки -> Общие настройки."
              side="bottom"
            />
          </div>
          {selectedEntry && selectedEntry.hasUserOverrides && !lockInfo.locked && (
            confirmReset ? (
              <div className="flex items-center gap-1.5 text-[11px]">
                <span className="text-amber-300">Сбросить все разделы этого ключа?</span>
                <button
                  type="button"
                  disabled={controlsDisabled}
                  onClick={() => void handleResetSub()}
                  className="px-2 py-0.5 rounded bg-red-500/20 border border-red-500/40 text-red-200 hover:bg-red-500/30"
                >
                  Да, сбросить
                </button>
                <button
                  type="button"
                  onClick={() => setConfirmReset(false)}
                  className="px-2 py-0.5 rounded bg-white/[0.05] border border-white/10 text-[#94A3B8]"
                >
                  Отмена
                </button>
              </div>
            ) : (
              <button
                type="button"
                disabled={controlsDisabled}
                onClick={() => setConfirmReset(true)}
                className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-white/[0.04] hover:bg-white/[0.09] border border-white/10 text-[11px] text-[#94A3B8] hover:text-[#F8FAFC] transition-colors"
              >
                <RotateCcw className="w-3 h-3" strokeWidth={1.6} />
                <span>Сбросить ключ к общим</span>
              </button>
            )
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onClick={() => onSelectSubId('')}
            className={`px-2.5 py-1.5 rounded-lg text-[11px] font-medium border transition-colors ${
              selectedSubId === ''
                ? 'bg-[var(--valtis-primary)]/15 border-[var(--valtis-primary)]/50 text-[#F8FAFC]'
                : 'bg-[#0C1016] border-white/[0.08] text-[#94A3B8] hover:text-[#F8FAFC] hover:bg-white/[0.04]'
            }`}
          >
            Общие (по умолчанию)
          </button>

          {view.subscriptions.map((sub) => {
            const active = sub.subId === selectedSubId
            const tabLock = getLockStateForTab(sub, activeTab)
            const hasPartialAutoLock =
              activeTab === 'auto' && !tabLock.locked && (sub.locks.autoRefresh || sub.locks.hideServerIp)
            return (
              <button
                key={sub.subId}
                type="button"
                onClick={() => onSelectSubId(sub.subId)}
                className={`inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg text-[11px] font-medium border transition-colors ${
                  active
                    ? 'bg-[var(--valtis-primary)]/15 border-[var(--valtis-primary)]/50 text-[#F8FAFC]'
                    : 'bg-[#0C1016] border-white/[0.08] text-[#94A3B8] hover:text-[#F8FAFC] hover:bg-white/[0.04]'
                }`}
              >
                <span className="max-w-[160px] truncate">{sub.subName}</span>
                {sub.ownerPolicy?.planLabel && (
                  <span className="px-1 py-0.5 rounded bg-[#00FFFF]/15 border border-[#00FFFF]/35 text-[9px] font-mono font-bold text-[#67E8F9] uppercase">
                    {sub.ownerPolicy.planLabel}
                  </span>
                )}
                {sub.hasUserOverrides && !tabLock.locked && (
                  <span className="w-1.5 h-1.5 rounded-full bg-[var(--valtis-primary)]" aria-label="Есть свои настройки" />
                )}
                {(tabLock.locked || hasPartialAutoLock) && (
                  <Lock className="w-3 h-3 text-amber-400 shrink-0" strokeWidth={1.8} />
                )}
              </button>
            )
          })}
        </div>

        {view.subscriptions.length >= 2 && (
          <div className="text-[11px] text-[#64748B]">
            У вас {view.subscriptions.length} подписки: выберите нужный ключ выше, чтобы настроить его отдельно без влияния на остальные ключи.
          </div>
        )}
      </div>

      {/* Per-Subscription Isolated Panel (for non-security tabs; SecurityTab has its own built-in gate) */}
      {selectedEntry && activeTab !== 'security' && (
        <div className="vt-panel rounded-xl p-4 space-y-3 border border-[var(--valtis-primary)]/25">
          {lockInfo.locked ? (
            <div className="space-y-3">
              <div className="flex items-start gap-3">
                <ShieldAlert className="w-5 h-5 text-amber-400 shrink-0 mt-0.5" strokeWidth={1.7} />
                <div className="space-y-1">
                  <div className="text-xs font-semibold text-amber-200">
                    Администратор подписки «{selectedEntry.subName}» заблокировал раздел «{TAB_TITLES[activeTab]}»
                  </div>
                  <div className="text-[11px] text-[#CBD5E1]">
                    {lockInfo.reason ||
                      'Владелец ключа зафиксировал оптимальные параметры для стабильной работы серверов этой подписки.'}
                  </div>
                </div>
              </div>

              <div className="flex flex-wrap items-center gap-2 pt-1">
                <TactileButton
                  variant="secondary"
                  size="xs"
                  onClick={() => onSelectSubId('')}
                  icon={<ArrowLeft className="w-3.5 h-3.5" strokeWidth={1.6} />}
                >
                  <span>Вернуться к общим настройкам</span>
                </TactileButton>

                {unlockedAlternatives.length > 0 ? (
                  unlockedAlternatives.map((alt) => (
                    <TactileButton
                      key={alt.subId}
                      variant="accent"
                      size="xs"
                      onClick={() => onSelectSubId(alt.subId)}
                    >
                      <span>Настроить «{alt.subName}»</span>
                    </TactileButton>
                  ))
                ) : view.subscriptions.length > 1 ? (
                  <span className="text-[11px] text-amber-300/80">
                    В остальных подписках этот раздел также заблокирован их владельцами.
                  </span>
                ) : null}

                {onBackToMain && (
                  <button
                    type="button"
                    onClick={onBackToMain}
                    className="px-2.5 py-1 rounded-lg bg-white/[0.04] hover:bg-white/[0.08] text-[11px] text-[#94A3B8]"
                  >
                    На главную
                  </button>
                )}
              </div>
            </div>
          ) : (
            <div className="space-y-3 text-xs">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <Sliders className="w-4 h-4 text-[var(--valtis-primary)]" strokeWidth={1.7} />
                  <span className="font-semibold text-[#F8FAFC]">
                    Индивидуальные настройки для «{selectedEntry.subName}»
                  </span>
                </div>
                <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-emerald-500/10 border border-emerald-500/25 text-[10px] font-mono text-emerald-300">
                  <CheckCircle2 className="w-3 h-3" strokeWidth={1.7} /> Изолировано от других ключей
                </span>
              </div>

              {activeTab === 'ping' && (
                <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                  <label htmlFor="sub-ping-mode" className="space-y-1">
                    <span className="text-[11px] text-[#94A3B8]">Режим пинга для этой подписки</span>
                    <select
                      id="sub-ping-mode"
                      disabled={controlsDisabled}
                      value={selectedEntry.userPolicy?.pingMode || ''}
                      onChange={(e) =>
                        void applyPatch(
                          { pingMode: e.target.value },
                          `Режим пинга для «${selectedEntry.subName}» сохранен`,
                        )
                      }
                      className="w-full px-2.5 py-1.5 rounded-lg bg-[#0B0E13] border border-white/10 text-xs text-[#F8FAFC]"
                    >
                      <option value="">
                        {selectedEntry.ownerPolicy?.pingMode
                          ? `По умолчанию владельца (${selectedEntry.ownerPolicy.pingMode})`
                          : `Наследовать общий (${view.global.pingMode})`}
                      </option>
                      {pingModes.map((m) => (
                        <option key={m.id} value={m.id}>
                          {m.topRank > 0 ? `Топ #${m.topRank} · ` : ''}
                          {m.name}
                        </option>
                      ))}
                    </select>
                  </label>
                  <div className="space-y-1">
                    <label htmlFor="sub-custom-ping-url" className="block text-[11px] text-[#94A3B8]">
                      Свой URL пинга (или пусто = {selectedEntry.ownerPolicy?.pingEndpoint || 'общий'})
                    </label>
                    <div className="flex gap-1.5">
                      <input
                        id="sub-custom-ping-url"
                        type="url"
                        disabled={controlsDisabled}
                        value={curPingDraft}
                        onChange={(e) =>
                          setPingDrafts((prev) => ({ ...prev, [selectedEntry.subId]: e.target.value }))
                        }
                        placeholder="https://my-ping.workers.dev/204"
                        className="flex-1 px-2.5 py-1.5 rounded-lg bg-[#0B0E13] border border-white/10 text-xs font-mono text-[#F8FAFC]"
                      />
                      <TactileButton
                        variant="accent"
                        size="xs"
                        disabled={controlsDisabled}
                        onClick={() =>
                          void applyPatch(
                            { customPingUrl: curPingDraft.trim() },
                            `URL пинга для «${selectedEntry.subName}» сохранен`,
                          )
                        }
                      >
                        <span>Сохранить</span>
                      </TactileButton>
                    </div>
                  </div>
                </div>
              )}

              {activeTab === 'routing' && (
                <div className="flex flex-wrap items-center gap-2">
                  {[
                    {
                      id: '',
                      label: selectedEntry.ownerPolicy?.routingProfile
                        ? `По умолчанию владельца (${selectedEntry.ownerPolicy.routingProfile})`
                        : `Наследовать общий (${view.global.routingProfile})`,
                    },
                    { id: 'global', label: 'Global (весь трафик в VPN)' },
                    { id: 'ru_direct', label: 'RU Direct (РФ банки напрямую)' },
                    { id: 'smart', label: 'Smart (умный обход)' },
                    { id: 'direct', label: 'Direct (всё напрямую, без VPN)' },
                  ].map((opt) => {
                    const active = (selectedEntry.userPolicy?.routingProfile || '') === opt.id
                    return (
                      <button
                        key={opt.id || 'inherit'}
                        type="button"
                        disabled={controlsDisabled}
                        onClick={() =>
                          void applyPatch(
                            { routingProfile: opt.id },
                            `Маршрутизация для «${selectedEntry.subName}» сохранена`,
                          )
                        }
                        className={`px-3 py-1.5 rounded-lg border text-[11px] transition-colors ${
                          active
                            ? 'bg-[var(--valtis-primary)]/15 border-[var(--valtis-primary)]/50 text-[#F8FAFC] font-medium'
                            : 'bg-[#0B0E13] border-white/10 text-[#94A3B8] hover:text-[#F8FAFC]'
                        }`}
                      >
                        {opt.label}
                      </button>
                    )
                  })}
                </div>
              )}

              {activeTab === 'dns' && (
                <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                  <label htmlFor="sub-dns-mode" className="space-y-1">
                    <span className="text-[11px] text-[#94A3B8]">Режим DNS для этой подписки</span>
                    <select
                      id="sub-dns-mode"
                      disabled={controlsDisabled}
                      value={selectedEntry.userPolicy?.dnsMode || ''}
                      onChange={(e) =>
                        void applyPatch(
                          { dnsMode: e.target.value },
                          `Режим DNS для «${selectedEntry.subName}» сохранен`,
                        )
                      }
                      className="w-full px-2.5 py-1.5 rounded-lg bg-[#0B0E13] border border-white/10 text-xs text-[#F8FAFC]"
                    >
                      <option value="">
                        {selectedEntry.ownerPolicy?.dnsMode
                          ? `По умолчанию владельца (${selectedEntry.ownerPolicy.dnsMode})`
                          : `Наследовать общий (${view.global.dnsMode})`}
                      </option>
                      <option value="doh">DoH (шифрованный HTTPS DNS)</option>
                      <option value="fakedns">FakeDNS (быстрый TUN-резолв)</option>
                      <option value="default">Системный / Default</option>
                      <option value="custom">Свой DNS-сервер</option>
                    </select>
                  </label>
                  <div className="space-y-1">
                    <label htmlFor="sub-custom-dns" className="block text-[11px] text-[#94A3B8]">
                      Свой DNS-адрес (DoH / IP)
                    </label>
                    <div className="flex gap-1.5">
                      <input
                        id="sub-custom-dns"
                        type="text"
                        disabled={controlsDisabled}
                        value={curDnsDraft}
                        onChange={(e) =>
                          setDnsDrafts((prev) => ({ ...prev, [selectedEntry.subId]: e.target.value }))
                        }
                        placeholder="https://1.1.1.1/dns-query"
                        className="flex-1 px-2.5 py-1.5 rounded-lg bg-[#0B0E13] border border-white/10 text-xs font-mono text-[#F8FAFC]"
                      />
                      <TactileButton
                        variant="accent"
                        size="xs"
                        disabled={controlsDisabled}
                        onClick={() =>
                          void applyPatch(
                            { customDns: curDnsDraft.trim() },
                            `DNS для «${selectedEntry.subName}» сохранен`,
                          )
                        }
                      >
                        <span>Сохранить</span>
                      </TactileButton>
                    </div>
                  </div>
                </div>
              )}

              {activeTab === 'tunnel' && (
                <div className="flex flex-wrap items-center gap-2">
                  {[
                    {
                      id: '',
                      label: selectedEntry.ownerPolicy?.tunnelMode
                        ? `По умолчанию владельца (${selectedEntry.ownerPolicy.tunnelMode})`
                        : `Наследовать общий (${view.global.tunnelMode})`,
                    },
                    { id: 'tun', label: 'TUN (весь ПК)' },
                    { id: 'system_proxy', label: 'System Proxy (браузеры)' },
                    { id: 'mixed', label: 'Mixed (HTTP + SOCKS5)' },
                    { id: 'socks5', label: 'SOCKS5 порт' },
                    { id: 'http', label: 'HTTP порт' },
                  ].map((opt) => {
                    const active = (selectedEntry.userPolicy?.tunnelMode || '') === opt.id
                    return (
                      <button
                        key={opt.id || 'inherit'}
                        type="button"
                        disabled={controlsDisabled}
                        onClick={() =>
                          void applyPatch(
                            { tunnelMode: opt.id },
                            `Режим туннеля для «${selectedEntry.subName}» сохранен`,
                          )
                        }
                        className={`px-3 py-1.5 rounded-lg border text-[11px] transition-colors ${
                          active
                            ? 'bg-[var(--valtis-primary)]/15 border-[var(--valtis-primary)]/50 text-[#F8FAFC] font-medium'
                            : 'bg-[#0B0E13] border-white/10 text-[#94A3B8] hover:text-[#F8FAFC]'
                        }`}
                      >
                        {opt.label}
                      </button>
                    )
                  })}
                </div>
              )}

              {activeTab === 'auto' && (
                <div className="space-y-3">
                  <div className="flex flex-wrap items-center justify-between gap-3 p-2.5 rounded-lg bg-[#0B0E13] border border-white/[0.07]">
                    <div>
                      <div className="text-[#F8FAFC] font-medium flex items-center gap-1.5">
                        <span>Фоновое автообновление этой подписки</span>
                        {selectedEntry.locks.autoRefresh && (
                          <Lock className="w-3 h-3 text-amber-400" strokeWidth={1.8} />
                        )}
                      </div>
                      <div className="text-[11px] text-[#64748B]">
                        {selectedEntry.locks.autoRefresh
                          ? selectedEntry.locks.autoRefreshReason || 'Заблокировано администратором подписки.'
                          : `Интервал сейчас: каждые ${selectedEntry.effective.updateIntervalHours || 6} ч`}
                      </div>
                    </div>
                    <div className="flex items-center gap-2">
                      <select
                        aria-label="Интервал автообновления подписки"
                        disabled={controlsDisabled || selectedEntry.locks.autoRefresh}
                        value={selectedEntry.userPolicy?.updateIntervalHours || 0}
                        onChange={(e) =>
                          void applyPatch(
                            { updateIntervalHours: Number(e.target.value) },
                            `Интервал автообновления для «${selectedEntry.subName}» сохранен`,
                          )
                        }
                        className="px-2 py-1 rounded bg-[#141922] border border-white/10 text-[11px] font-mono text-[#E2E8F0] disabled:opacity-45"
                      >
                        <option value={0}>Интервал: общий</option>
                        <option value={1}>1 ч</option>
                        <option value={3}>3 ч</option>
                        <option value={6}>6 ч</option>
                        <option value={12}>12 ч</option>
                        <option value={24}>24 ч</option>
                      </select>
                      <ToggleSwitch
                        checked={selectedEntry.effective.autoUpdateEnabled}
                        disabled={controlsDisabled || selectedEntry.locks.autoRefresh}
                        ariaLabel="Автообновление выбранной подписки"
                        onChange={(v) =>
                          void applyPatch(
                            { autoUpdateEnabled: v },
                            `Автообновление для «${selectedEntry.subName}»: ${v ? 'вкл' : 'выкл'}`,
                          )
                        }
                      />
                    </div>
                  </div>

                  <div className="flex items-center justify-between gap-3 p-2.5 rounded-lg bg-[#0B0E13] border border-white/[0.07]">
                    <div className="flex items-start gap-2">
                      <EyeOff className="w-4 h-4 text-[#94A3B8] shrink-0 mt-0.5" strokeWidth={1.6} />
                      <div>
                        <div className="text-[#F8FAFC] font-medium flex items-center gap-1.5">
                          <span>Скрывать IP серверов этой подписки</span>
                          {selectedEntry.locks.hideServerIp && (
                            <Lock className="w-3 h-3 text-amber-400" strokeWidth={1.8} />
                          )}
                        </div>
                        <div className="text-[11px] text-[#64748B]">
                          {selectedEntry.locks.hideServerIp
                            ? selectedEntry.locks.hideServerIpReason || 'Зафиксировано владельцем ключа (нельзя отключить).'
                            : 'Можно скрывать или показывать IP только для этого ключа.'}
                        </div>
                      </div>
                    </div>
                    <ToggleSwitch
                      checked={selectedEntry.effective.hideServerIp}
                      disabled={controlsDisabled || selectedEntry.locks.hideServerIp}
                      ariaLabel="Скрытие IP для выбранной подписки"
                      onChange={(v) =>
                        void applyPatch(
                          { userHideServerIp: v },
                          `Скрытие IP для «${selectedEntry.subName}»: ${v ? 'вкл' : 'выкл'}`,
                        )
                      }
                    />
                  </div>
                </div>
              )}

              <div className="text-[11px] text-[#64748B] font-mono">
                Активно для «{selectedEntry.subName}»: ping={selectedEntry.effective.pingMode} · route=
                {selectedEntry.effective.routingProfile} · dns={selectedEntry.effective.dnsMode} · tunnel=
                {selectedEntry.effective.tunnelMode}
              </div>
              {(() => {
                const l = selectedEntry.locks
                const paidLocks: string[] = []
                if (l.export) paidLocks.push('Экспорт/QR/JSON запрещен')
                if (l.speedTest) paidLocks.push('Speedtest запрещен')
                if (l.customization) paidLocks.push('Правка имен/иконок запрещена')
                if (l.autoSwitch) paidLocks.push('Авто-смена запрещена')
                if (l.splitTunneling) paidLocks.push('Split Tunneling запрещен')
                if (l.updatesHide) paidLocks.push('Скрытие объявлений запрещено')
                if (l.allowedProtocols && l.allowedProtocols.length > 0) {
                  paidLocks.push(`Протоколы: ${l.allowedProtocols.map((p) => p.toUpperCase()).join(', ')}`)
                }
                if (paidLocks.length === 0) return null
                const owner = selectedEntry.ownerPolicy?.ownerName || selectedEntry.subName
                return (
                  <div className="pt-2 border-t border-white/[0.06] space-y-1.5">
                    <div className="flex items-center gap-1.5 text-[10px] font-mono text-amber-300">
                      <Lock className="w-3 h-3 shrink-0" strokeWidth={1.8} />
                      <span>Дополнительные права владельца ключа «{owner}»:</span>
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      {paidLocks.map((item) => (
                        <span
                          key={item}
                          className="px-2 py-0.5 rounded bg-amber-500/10 border border-amber-500/30 text-[10px] font-mono text-amber-200"
                        >
                          {item}
                        </span>
                      ))}
                    </div>
                  </div>
                )
              })()}
            </div>
          )}
        </div>
      )}
    </div>
  )
}
