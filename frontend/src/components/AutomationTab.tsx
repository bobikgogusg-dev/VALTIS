import React, { useCallback, useEffect, useRef, useState } from 'react'
import { Bell, Lock, Power, RefreshCw, Save, Sparkles, Wifi } from 'lucide-react'
import {
  GetAutoProtocolState,
  GetAutoSwitchConfig,
  GetAutomationConfig,
  GetBackgroundRefreshStatus,
  GetSwitchCount,
  SetAutoProtocolPolicy,
  TriggerBackgroundSubRefreshNow,
  UpdateAutoSwitchConfig,
  UpdateAutomationConfig,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { BackgroundRefreshStatus } from '../../wailsjs/valtis-next/backend/core/models'
import { useServersStore } from '../stores/useServersStore'
import { InfoButton } from './ui/InfoButton'
import type { Config as AutomationConfig } from '../../wailsjs/valtis-next/backend/automation/models'
import { AutoConnectMode } from '../../wailsjs/valtis-next/backend/automation/models'
import type { Config as AutoSwitchConfig } from '../../wailsjs/valtis-next/backend/autoswitch/models'
import { SwitchMode } from '../../wailsjs/valtis-next/backend/autoswitch/models'
import type { SelectionResult as NetSelectResult } from '../../wailsjs/valtis-next/backend/netselect/models'

const SWITCH_MODES = [
  { id: SwitchMode.ModeOff, label: 'Off', desc: 'Не переключать и не уведомлять' },
  { id: SwitchMode.ModePush, label: 'Push only', desc: 'Только уведомление о деградации' },
  { id: SwitchMode.ModeSwitch, label: 'Auto-switch', desc: 'Тихое переключение (session resumption)' },
  { id: SwitchMode.ModeSwitchPush, label: 'Switch + Push', desc: 'Авто-переключение + уведомление' },
]

export const AutomationTab: React.FC = () => {
  const [cfg, setCfg] = useState<AutoSwitchConfig | null>(null)
  const [autoCfg, setAutoCfg] = useState<AutomationConfig | null>(null)
  const [bgStatus, setBgStatus] = useState<BackgroundRefreshStatus | null>(null)
  const [busyBg, setBusyBg] = useState(false)
  const [protoSel, setProtoSel] = useState<NetSelectResult | null>(null)
  const [switches, setSwitches] = useState(0)
  const [msg, setMsg] = useState('')
  const [msgErr, setMsgErr] = useState(false)
  const switchSliderRef = useRef<number | null>(null)
  const intervalSliderRef = useRef<number | null>(null)

  useEffect(() => {
    return () => {
      if (switchSliderRef.current !== null) window.clearTimeout(switchSliderRef.current)
      if (intervalSliderRef.current !== null) window.clearTimeout(intervalSliderRef.current)
    }
  }, [])

  const load = useCallback(async () => {
    try {
      const [c, ac, ps, cnt, bg] = await Promise.all([
        GetAutoSwitchConfig(),
        GetAutomationConfig(),
        GetAutoProtocolState(),
        GetSwitchCount(),
        GetBackgroundRefreshStatus().catch(() => null),
      ])
      setCfg(c)
      setAutoCfg(ac)
      setProtoSel(ps)
      setSwitches(cnt || 0)
      if (bg) setBgStatus(bg)
    } catch {}
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const saveAutoSwitch = async (next: AutoSwitchConfig) => {
    const prev = cfg
    setCfg(next)
    setMsg('')
    setMsgErr(false)
    try {
      const updated = await UpdateAutoSwitchConfig(next)
      setCfg(updated)
    } catch (e: unknown) {
      if (prev) setCfg(prev)
      setMsgErr(true)
      setMsg(e instanceof Error ? e.message : String(e))
    }
  }

  const saveAutomation = async (next: AutomationConfig, toastMsg?: string) => {
    const prev = autoCfg
    setAutoCfg(next)
    setMsg('')
    setMsgErr(false)
    try {
      const upAuto = await UpdateAutomationConfig(next)
      setAutoCfg(upAuto)
      if (toastMsg) setMsg(toastMsg)
    } catch (e: unknown) {
      if (prev) setAutoCfg(prev)
      setMsgErr(true)
      setMsg(e instanceof Error ? e.message : String(e))
    }
  }

  const handleSave = async () => {
    if (!cfg) return
    setMsg('')
    try {
      if (!cfg.locked) {
        const updated = await UpdateAutoSwitchConfig(cfg)
        setCfg(updated)
      }
      if (autoCfg && !autoCfg.locked) {
        const upAuto = await UpdateAutomationConfig(autoCfg)
        setAutoCfg(upAuto)
      }
      setMsg('Все настройки автоматизации, автозагрузки и подписок сохранены.')
    } catch (e: unknown) {
      setMsg(e instanceof Error ? e.message : String(e))
    }
  }

  if (!cfg) return null

  return (
    <div className="space-y-4 text-xs">
      <section className="vt-panel rounded-xl p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm font-semibold text-valtis-cyan">
            <Sparkles className="w-4 h-4" />
            <span>Auto-Select и Auto-Switch серверов</span>
            {cfg.locked && (
              <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-amber-500/15 border border-amber-400/35 text-amber-200 text-[10px] font-mono">
                <Lock className="w-3 h-3" /> Provider locked
              </span>
            )}
          </div>
          <div className="flex items-center gap-2">
            <span className="text-[10px] font-mono text-slate-400">Переключений за сессию: {switches}</span>
            <button
              type="button"
              disabled={cfg.locked && Boolean(autoCfg?.locked)}
              onClick={() => void handleSave()}
              className="vt-btn vt-btn-primary px-3.5 py-1.5"
            >
              <Save className="w-3.5 h-3.5" />
              <span>Сохранить</span>
            </button>
          </div>
        </div>

        <label className="flex items-center justify-between gap-2 px-3 py-2.5 rounded-xl bg-black/45 border border-white/10 cursor-pointer">
          <div>
            <div className="text-white font-medium">Auto-select внутри активной подписки (без авто-LTE)</div>
            <div className="text-[10px] text-slate-400">Автоматически выбирать лучший обычный сервер по health, latency и jitter (изменения сохраняются сразу)</div>
          </div>
          <input
            type="checkbox"
            disabled={cfg.locked}
            checked={cfg.autoSelect}
            onChange={(e) => void saveAutoSwitch({ ...cfg, autoSelect: e.target.checked })}
            className="accent-valtis-cyan w-4 h-4"
          />
        </label>

        <div className="space-y-1.5">
          <div className="text-slate-400">Режим Auto-switch при деградации (YELLOW/RED):</div>
          <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-2">
            {SWITCH_MODES.map((m) => (
              <button
                key={m.id}
                type="button"
                disabled={cfg.locked}
                onClick={() => void saveAutoSwitch({ ...cfg, switchMode: m.id })}
                className={`text-left p-3 rounded-xl border transition-all disabled:opacity-40 ${
                  cfg.switchMode === m.id
                    ? 'bg-valtis-cyan/15 border-valtis-cyan/50 text-white'
                    : 'bg-black/45 border-white/10 hover:border-valtis-cyan/30 text-slate-300'
                }`}
              >
                <div className="font-semibold text-white">{m.label}</div>
                <div className="text-[10px] text-slate-400 mt-0.5">{m.desc}</div>
              </button>
            ))}
          </div>
        </div>

        <label className="block space-y-1">
          <div className="flex justify-between text-slate-400">
            <span>Таймаут триггера деградации (1..20с)</span>
            <span className="font-mono text-valtis-cyan">{cfg.triggerTimeoutSec}s</span>
          </div>
          <input
            type="range"
            min={1}
            max={20}
            disabled={cfg.locked}
            value={cfg.triggerTimeoutSec}
            onChange={(e) => {
              const next = { ...cfg, triggerTimeoutSec: Number(e.target.value) }
              setCfg(next)
              if (switchSliderRef.current !== null) window.clearTimeout(switchSliderRef.current)
              switchSliderRef.current = window.setTimeout(() => {
                switchSliderRef.current = null
                void saveAutoSwitch(next)
              }, 240)
            }}
            className="w-full accent-valtis-cyan"
          />
        </label>

        {msg && (
          <div
            className={`p-2 rounded-xl border font-mono text-[11px] ${
              msgErr
                ? 'bg-rose-500/10 border-rose-500/40 text-rose-300'
                : 'bg-black/50 border-white/10 text-valtis-mint'
            }`}
          >
            {msg}
          </div>
        )}
      </section>

      {autoCfg && (
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
          {/* Auto-start with OS + Auto-connect + Startup auto-tasks */}
          <section className="vt-panel rounded-xl p-4 space-y-3">
            <div className="flex items-center gap-2 text-sm font-semibold text-valtis-mint">
              <Power className="w-4 h-4" />
              <span>Автозапуск ОС, автоподключение и действия при открытии</span>
            </div>

            <div className="space-y-2">
              <label className="flex items-center justify-between gap-2 px-3 py-2 rounded-xl bg-black/45 border border-white/10 cursor-pointer">
                <div>
                  <div className="text-white font-medium">Запускать VALTIS вместе с системой</div>
                  <div className="text-[10px] text-slate-400">Автозагрузка Windows (HKCU Run) / Linux (.desktop) / macOS (LaunchAgent)</div>
                </div>
                <input
                  type="checkbox"
                  disabled={autoCfg.locked}
                  checked={Boolean(autoCfg.launchOnOsStart || autoCfg.autoConnect === AutoConnectMode.AutoConnectOnOSStart)}
                  onChange={(e) =>
                    void saveAutomation(
                      {
                        ...autoCfg,
                        launchOnOsStart: e.target.checked,
                        autoConnect:
                          !e.target.checked && autoCfg.autoConnect === AutoConnectMode.AutoConnectOnOSStart
                            ? AutoConnectMode.AutoConnectOff
                            : autoCfg.autoConnect,
                      },
                      e.target.checked ? 'Автозагрузка с системой включена.' : 'Автозагрузка с системой отключена.',
                    )
                  }
                  className="accent-valtis-mint w-4 h-4"
                />
              </label>

              <label className="flex items-center justify-between gap-2 px-3 py-2 rounded-xl bg-black/45 border border-white/10 cursor-pointer">
                <div>
                  <div className="text-white font-medium">Запускать свернутым в системный трей</div>
                  <div className="text-[10px] text-slate-400">Тихий старт в фоне без открытия главного окна</div>
                </div>
                <input
                  type="checkbox"
                  disabled={autoCfg.locked}
                  checked={Boolean(autoCfg.startMinimized)}
                  onChange={(e) => void saveAutomation({ ...autoCfg, startMinimized: e.target.checked })}
                  className="accent-valtis-mint w-4 h-4"
                />
              </label>

              <label className="flex items-center justify-between gap-2 px-3 py-2 rounded-xl bg-black/45 border border-white/10 cursor-pointer">
                <div>
                  <div className="text-white font-medium">Обновлять подписки при открытии приложения</div>
                  <div className="text-[10px] text-slate-400">Автоматически подтягивает свежие локации сразу при запуске VALTIS</div>
                </div>
                <input
                  type="checkbox"
                  disabled={autoCfg.locked}
                  checked={Boolean(autoCfg.autoRefreshOnOpen)}
                  onChange={(e) => void saveAutomation({ ...autoCfg, autoRefreshOnOpen: e.target.checked })}
                  className="accent-valtis-cyan w-4 h-4"
                />
              </label>

              <label className="flex items-center justify-between gap-2 px-3 py-2 rounded-xl bg-black/45 border border-white/10 cursor-pointer">
                <div>
                  <div className="text-white font-medium">Автоматический тест пинга при открытии</div>
                  <div className="text-[10px] text-slate-400">Сразу замеряет пинг локаций после запуска программы</div>
                </div>
                <input
                  type="checkbox"
                  disabled={autoCfg.locked}
                  checked={Boolean(autoCfg.autoPingOnOpen)}
                  onChange={(e) => void saveAutomation({ ...autoCfg, autoPingOnOpen: e.target.checked })}
                  className="accent-valtis-cyan w-4 h-4"
                />
              </label>

              <label className="flex items-center justify-between gap-2 px-3 py-2 rounded-xl bg-black/45 border border-white/10 cursor-pointer">
                <div>
                  <div className="text-white font-medium">Авто-тест пинга после обновления ключа</div>
                  <div className="text-[10px] text-slate-400">Запускает быстрый пинг сразу после обновления подписки (как в Happ / Karing)</div>
                </div>
                <input
                  type="checkbox"
                  disabled={autoCfg.locked}
                  checked={Boolean(autoCfg.autoPingAfterRefresh)}
                  onChange={(e) => void saveAutomation({ ...autoCfg, autoPingAfterRefresh: e.target.checked })}
                  className="accent-valtis-cyan w-4 h-4"
                />
              </label>
            </div>

            <div className="space-y-1.5 pt-1">
              <div className="text-slate-400">Автоподключение VPN:</div>
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
                {[
                  { id: AutoConnectMode.AutoConnectOff, label: 'Выкл', desc: 'Только вручную' },
                  { id: AutoConnectMode.AutoConnectOnLaunch, label: 'При открытии', desc: 'При запуске VALTIS' },
                  { id: AutoConnectMode.AutoConnectOnOSStart, label: 'С запуском ОС', desc: 'Автозапуск + VPN' },
                ].map((m) => (
                  <button
                    key={m.id}
                    type="button"
                    disabled={autoCfg.locked}
                    onClick={() =>
                      void saveAutomation({
                        ...autoCfg,
                        autoConnect: m.id,
                        launchOnOsStart: m.id === AutoConnectMode.AutoConnectOnOSStart ? true : autoCfg.launchOnOsStart,
                      })
                    }
                    className={`text-left p-2.5 rounded-xl border transition-all disabled:opacity-40 ${
                      autoCfg.autoConnect === m.id
                        ? 'bg-valtis-mint/15 border-valtis-mint/50 text-white'
                        : 'bg-black/45 border-white/10 text-slate-300'
                    }`}
                  >
                    <div className="font-semibold text-white">{m.label}</div>
                    <div className="text-[10px] text-slate-400 mt-0.5">{m.desc}</div>
                  </button>
                ))}
              </div>
            </div>
          </section>

          {/* Subscription auto-update + Notifications */}
          <section className="vt-panel rounded-xl p-4 space-y-3">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2 text-sm font-semibold text-valtis-cyan">
                <RefreshCw className="w-4 h-4" />
                <span>Фоновое авто-обновление подписок</span>
                <InfoButton
                  heading="Фоновое обновление при включенном VPN"
                  body={
                    'Подписки обновляются автоматически с джиттером +/-2ч (без фиксированного heartbeat) даже при активном VPN-туннеле.\n' +
                    'Запрос идет через активный туннель с умным откатом на прямой канал, соединение НЕ разрывается, а все ваши иконки, названия и теги сохраняются.'
                  }
                  side="bottom"
                />
              </div>
              <button
                type="button"
                disabled={busyBg}
                onClick={() =>
                  void (async () => {
                    setBusyBg(true)
                    setMsg('')
                    try {
                      const st = await TriggerBackgroundSubRefreshNow()
                      setBgStatus(st)
                      await useServersStore.getState().sync()
                      setMsg(
                        st.refreshedWhileVpnConnected
                          ? 'Подписки обновлены в фоне при активном VPN (без разрыва соединения).'
                          : 'Подписки успешно обновлены в фоне.',
                      )
                    } catch (e: unknown) {
                      setMsg(e instanceof Error ? e.message : String(e))
                    } finally {
                      setBusyBg(false)
                    }
                  })()
                }
                className="px-2.5 py-1 rounded-lg bg-valtis-cyan/10 hover:bg-valtis-cyan/20 border border-valtis-cyan/30 text-[10px] font-mono text-valtis-cyan disabled:opacity-40"
              >
                {busyBg ? 'Обновление...' : 'Обновить сейчас'}
              </button>
            </div>
            {bgStatus && (
              <div className="px-3 py-1.5 rounded-lg bg-black/40 border border-white/[0.07] font-mono text-[10px] text-slate-400 space-y-1">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span>
                    Фоновый цикл: {bgStatus.running ? 'активен' : 'ожидание'} · интервал ~{bgStatus.intervalHours}ч
                  </span>
                  {bgStatus.lastRunUnix ? (
                    <span className="text-valtis-mint">
                      Последний прогон: {new Date(bgStatus.lastRunUnix * 1000).toLocaleTimeString('ru-RU')}
                    </span>
                  ) : (
                    <span>Ожидает первого прогона</span>
                  )}
                </div>
                {(bgStatus.nextRunUnix || 0) > 0 && (
                  <div className="text-slate-500">
                    Следующее обновление: {new Date((bgStatus.nextRunUnix || 0) * 1000).toLocaleTimeString('ru-RU')}
                  </div>
                )}
                {bgStatus.lastError && <div className="text-amber-300">Ошибка: {bgStatus.lastError}</div>}
              </div>
            )}
            <label className="flex items-center justify-between gap-2 px-3 py-2 rounded-xl bg-black/45 border border-white/10 cursor-pointer">
              <span>Авто-обновление подписок (кэш + повтор 15м при ошибке)</span>
              <input
                type="checkbox"
                disabled={autoCfg.locked}
                checked={autoCfg.subAutoUpdate}
                onChange={(e) => void saveAutomation({ ...autoCfg, subAutoUpdate: e.target.checked })}
                className="accent-valtis-cyan w-4 h-4"
              />
            </label>
            <label className="block space-y-1">
              <div className="flex justify-between text-slate-400">
                <span>Интервал обновления (джиттер +/-2ч)</span>
                <span className="font-mono text-valtis-cyan">{autoCfg.subIntervalHours}h</span>
              </div>
              <input
                type="range"
                min={1}
                max={24}
                disabled={autoCfg.locked || !autoCfg.subAutoUpdate}
                value={autoCfg.subIntervalHours}
                onChange={(e) => {
                  const next = { ...autoCfg, subIntervalHours: Number(e.target.value) }
                  setAutoCfg(next)
                  if (intervalSliderRef.current !== null) window.clearTimeout(intervalSliderRef.current)
                  intervalSliderRef.current = window.setTimeout(() => {
                    intervalSliderRef.current = null
                    void saveAutomation(next)
                  }, 240)
                }}
                className="w-full accent-valtis-cyan"
              />
            </label>
            <div className="flex flex-wrap gap-3 text-[11px] text-slate-300 pt-1">
              <label className="flex items-center gap-1.5 cursor-pointer">
                <Bell className="w-3 h-3 text-valtis-mint" />
                <input
                  type="checkbox"
                  checked={autoCfg.notifyOnDegrade}
                  onChange={(e) => void saveAutomation({ ...autoCfg, notifyOnDegrade: e.target.checked })}
                  className="accent-valtis-mint"
                />
                <span>Деградация</span>
              </label>
              <label className="flex items-center gap-1.5 cursor-pointer">
                <input
                  type="checkbox"
                  checked={autoCfg.notifyOnSubUpdate}
                  onChange={(e) => void saveAutomation({ ...autoCfg, notifyOnSubUpdate: e.target.checked })}
                  className="accent-valtis-cyan"
                />
                <span>Подписки</span>
              </label>
              <label className="flex items-center gap-1.5 cursor-pointer">
                <input
                  type="checkbox"
                  checked={autoCfg.notifyOnConnectError}
                  onChange={(e) => void saveAutomation({ ...autoCfg, notifyOnConnectError: e.target.checked })}
                  className="accent-rose-400"
                />
                <span>Ошибки</span>
              </label>
            </div>
          </section>
        </div>
      )}

      {protoSel && (
        <section className="vt-panel rounded-xl p-4 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-sm font-semibold text-valtis-cyan">
              <Wifi className="w-4 h-4" />
              <span>Авто-выбор протокола под сеть (Auto-Protocol)</span>
            </div>
            <div className="flex items-center gap-2 font-mono text-[11px]">
              <span className="px-2 py-0.5 rounded bg-white/5 text-slate-300 uppercase">Сеть: {protoSel.networkType}</span>
              <span className="px-2 py-0.5 rounded bg-valtis-mint/15 text-valtis-mint uppercase">{protoSel.selectedProtocol}</span>
            </div>
          </div>
          <div className="grid grid-cols-2 md:grid-cols-4 gap-2">
            {[
              { id: 'auto', label: 'Auto (Aegis Smart)', desc: 'Wi-Fi -> XHTTP Anti-16KB, LTE/5G -> RU-Bridge (автосмена волн)' },
              { id: 'force-xhttp', label: 'Force XHTTP', desc: 'Всегда Gear 1: XHTTP + REALITY + ML-KEM' },
              { id: 'force-vision', label: 'Force Vision', desc: 'Всегда Gear 2: VLESS + REALITY + Vision' },
              { id: 'force-anytls', label: 'Force AnyTLS', desc: 'Всегда Gear 3: AnyTLS + Padding + Fragment' },
            ].map((item) => (
              <button
                key={item.id}
                type="button"
                disabled={protoSel.locked}
                onClick={() => {
                  void (async () => {
                    try {
                      const next = await SetAutoProtocolPolicy(item.id)
                      setProtoSel(next)
                      setMsg(`Политика протокола: ${next.policy} (${next.selectedProtocol}).`)
                    } catch (e: unknown) {
                      setMsg(e instanceof Error ? e.message : String(e))
                    }
                  })()
                }}
                className={`text-left p-2.5 rounded-xl border transition-all disabled:opacity-40 ${
                  protoSel.policy === item.id
                    ? 'bg-valtis-cyan/15 border-valtis-cyan/50 text-white'
                    : 'bg-black/45 border-white/10 text-slate-300'
                }`}
              >
                <div className="font-semibold text-white">{item.label}</div>
                <div className="text-[10px] text-slate-400 mt-0.5">{item.desc}</div>
              </button>
            ))}
          </div>
        </section>
      )}
    </div>
  )
}
