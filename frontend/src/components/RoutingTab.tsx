import React, { useCallback, useEffect, useState } from 'react'
import { Check, Download, Globe, Layers, Link2, Lock, Plus, RefreshCw, Route, Search, Shield, Trash2 } from 'lucide-react'
import {
  DeleteCustomRuleSet,
  EvaluateRoute,
  GetCustomRuleSetPresets,
  GetCustomRuleSets,
  GetProfiles,
  GetRoutingState,
  GetRuleSetSnapshot,
  GetSettings,
  GetSubscriptions,
  ImportCustomRuleSet,
  RefreshCustomRuleSet,
  SaveUserRoutingRules,
  SetDefaultChainEntry,
  SetRoutingProfile,
  SetServiceRoutingToggles,
  SetSubscriptionRoutingProfile,
  SyncGeoDatabases,
  SyncSingBoxRuleSets,
  ToggleCustomRuleSet,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { Profile, RoutingSnapshot, SRSSyncSnapshot, Subscription } from '../../wailsjs/valtis-next/backend/core/models'
import type {
  CustomRuleSet,
  CustomRuleSetPreset,
  Decision,
  Rule,
  ServiceRoutingToggles,
} from '../../wailsjs/valtis-next/backend/routing/models'
import { Action, RuleType } from '../../wailsjs/valtis-next/backend/routing/models'
import { ToggleSwitch } from './ui/Controls'

export const RoutingTab: React.FC = () => {
  const [snap, setSnap] = useState<RoutingSnapshot | null>(null)
  const [srsSnap, setSrsSnap] = useState<SRSSyncSnapshot | null>(null)
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [subs, setSubs] = useState<Subscription[]>([])
  const [defaultChainId, setDefaultChainId] = useState('')
  const [msg, setMsg] = useState('')
  const [msgErr, setMsgErr] = useState(false)
  const [loadErr, setLoadErr] = useState('')
  const [busy, setBusy] = useState(false)
  const [busySrs, setBusySrs] = useState(false)

  // Custom remote routing rule-sets (GitHub / HTTPS / Happ / .srs / JSON / domain lists)
  const [customSets, setCustomSets] = useState<CustomRuleSet[]>([])
  const [customPresets, setCustomPresets] = useState<CustomRuleSetPreset[]>([])
  const [customInput, setCustomInput] = useState('')
  const [customName, setCustomName] = useState('')
  const [customAction, setCustomAction] = useState<Action>(Action.ActionProxy)
  const [busyCustomImport, setBusyCustomImport] = useState(false)
  const [busyCustomId, setBusyCustomId] = useState('')

  // Add user rule draft
  const [ruleType, setRuleType] = useState<RuleType>(RuleType.RuleDomainSuffix)
  const [ruleValue, setRuleValue] = useState('')
  const [ruleAction, setRuleAction] = useState<Action>(Action.ActionDirect)

  // Live route evaluator
  const [testDomain, setTestDomain] = useState('online.sberbank.ru')
  const [testIP, setTestIP] = useState('')
  const [testProc, setTestProc] = useState('')
  const [testResult, setTestResult] = useState<Decision | null>(null)

  const load = useCallback(async () => {
    setLoadErr('')
    try {
      const [rt, srs, profs, subList, cfg, cSets, cPresets] = await Promise.all([
        GetRoutingState(),
        GetRuleSetSnapshot().catch(() => null),
        GetProfiles().catch(() => []),
        GetSubscriptions().catch(() => []),
        GetSettings().catch(() => null),
        GetCustomRuleSets().catch(() => []),
        GetCustomRuleSetPresets().catch(() => []),
      ])
      setSnap(rt)
      if (srs) setSrsSnap(srs)
      setProfiles(profs || [])
      setSubs(subList || [])
      setDefaultChainId(cfg?.defaultChainEntryId || '')
      setCustomSets(cSets || [])
      setCustomPresets(cPresets || [])
    } catch (e: unknown) {
      setLoadErr(e instanceof Error ? e.message : String(e))
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const handleSelectProfile = async (id: string) => {
    setMsg('')
    setMsgErr(false)
    try {
      const next = await SetRoutingProfile(id)
      setSnap(next)
      setMsg(`Профиль маршрутизации "${id}" применен (Hot Reload).`)
    } catch (e: unknown) {
      setMsgErr(true)
      setMsg(e instanceof Error ? e.message : String(e))
      void load()
    }
  }

  const handleAddRule = async () => {
    if (!snap || snap.locked || !ruleValue.trim()) return
    setMsg('')
    setMsgErr(false)
    const nextRules: Rule[] = [
      ...(snap.userRules || []),
      {
        id: `user-${Date.now()}`,
        type: ruleType,
        value: ruleValue.trim(),
        action: ruleAction,
      },
    ]
    try {
      const updated = await SaveUserRoutingRules(nextRules)
      setSnap(updated)
      setRuleValue('')
      setMsg('Правило сохранено в user-rules.json (Hot Reload).')
    } catch (e: unknown) {
      setMsgErr(true)
      setMsg(e instanceof Error ? e.message : String(e))
      void load()
    }
  }

  const handleDeleteRule = async (idx: number) => {
    if (!snap || snap.locked) return
    setMsgErr(false)
    const nextRules = (snap.userRules || []).filter((_, i) => i !== idx)
    try {
      const updated = await SaveUserRoutingRules(nextRules)
      setSnap(updated)
      setMsg('Правило удалено (Hot Reload).')
    } catch (e: unknown) {
      setMsgErr(true)
      setMsg(e instanceof Error ? e.message : String(e))
      void load()
    }
  }

  const handleEvaluate = async () => {
    try {
      const dec = await EvaluateRoute(testDomain, testIP, testProc, 0)
      setTestResult(dec)
    } catch (e: unknown) {
      setMsgErr(true)
      setMsg(e instanceof Error ? e.message : String(e))
    }
  }

  const handleSyncGeo = async () => {
    setBusy(true)
    setMsg('')
    setMsgErr(false)
    try {
      const updated = await SyncGeoDatabases()
      setSnap(updated)
      setMsg('Базы geosite.dat и geoip.dat (Loyalsoldier) обновлены и закэшированы.')
    } catch (e: unknown) {
      setMsgErr(true)
      setMsg(`Geo sync: ${e instanceof Error ? e.message : String(e)} (работает оффлайн-база РФ)`)
    } finally {
      setBusy(false)
    }
  }

  const handleSyncSRS = async () => {
    setBusySrs(true)
    setMsg('')
    setMsgErr(false)
    try {
      const updated = await SyncSingBoxRuleSets()
      setSrsSnap(updated)
      const cnt = (updated.entries || []).filter((e) => e.downloaded).length
      setMsg(`Бинарные .srs базы sing-box обновлены: ${cnt}/${updated.entries?.length || 0} (Hot Reload).`)
    } catch (e: unknown) {
      setMsgErr(true)
      setMsg(`SRS sync: ${e instanceof Error ? e.message : String(e)}`)
    } finally {
      setBusySrs(false)
    }
  }

  const handleToggleService = async (key: keyof ServiceRoutingToggles) => {
    if (!srsSnap?.toggles || snap?.locked) return
    setMsgErr(false)
    const next: ServiceRoutingToggles = {
      ...srsSnap.toggles,
      [key]: !srsSnap.toggles[key],
    }
    try {
      const updated = await SetServiceRoutingToggles(next)
      setSrsSnap(updated)
      setMsg('Правила сервисов применены в sing-box (Hot Reload).')
    } catch (e: unknown) {
      setMsgErr(true)
      setMsg(e instanceof Error ? e.message : String(e))
      void load()
    }
  }

  const handleChainChange = async (entryId: string) => {
    setMsg('')
    setMsgErr(false)
    try {
      const next = await SetDefaultChainEntry(entryId)
      setDefaultChainId(next.defaultChainEntryId || '')
      setMsg(entryId ? 'Multi-Hop цепочка (Entry -> Exit) активирована (Hot Reload).' : 'Multi-Hop цепочка отключена.')
    } catch (e: unknown) {
      setMsgErr(true)
      setMsg(e instanceof Error ? e.message : String(e))
      void load()
    }
  }

  const handleSubRoutingChange = async (subId: string, rp: string) => {
    setMsg('')
    setMsgErr(false)
    try {
      const next = await SetSubscriptionRoutingProfile(subId, rp)
      setSubs(next || [])
      setMsg('Персональный профиль маршрутизации для подписки сохранен.')
    } catch (e: unknown) {
      setMsgErr(true)
      setMsg(e instanceof Error ? e.message : String(e))
      void load()
    }
  }

  const handleImportCustomSet = async (raw?: string, nameOverride?: string, actOverride?: Action) => {
    if (snap?.locked) return
    const src = (raw ?? customInput).trim()
    if (!src) return
    setBusyCustomImport(true)
    setMsg('')
    setMsgErr(false)
    try {
      const next = await ImportCustomRuleSet(src, (nameOverride ?? customName).trim(), String(actOverride ?? customAction))
      setCustomSets(next || [])
      if (raw === undefined) {
        setCustomInput('')
        setCustomName('')
      }
      setMsg('Список маршрутизации загружен, скомпилирован и применен в sing-box (Hot Reload).')
    } catch (e: unknown) {
      setMsgErr(true)
      setMsg(e instanceof Error ? e.message : String(e))
    } finally {
      setBusyCustomImport(false)
    }
  }

  const handleToggleCustomSet = async (id: string, enabled: boolean) => {
    if (snap?.locked) return
    setBusyCustomId(id)
    setMsgErr(false)
    try {
      const next = await ToggleCustomRuleSet(id, enabled)
      setCustomSets(next || [])
      setMsg(enabled ? 'Список маршрутизации включен (Hot Reload).' : 'Список маршрутизации выключен (Hot Reload).')
    } catch (e: unknown) {
      setMsgErr(true)
      setMsg(e instanceof Error ? e.message : String(e))
      void load()
    } finally {
      setBusyCustomId('')
    }
  }

  const handleRefreshCustomSet = async (id: string) => {
    if (snap?.locked) return
    setBusyCustomId(id)
    setMsg('')
    setMsgErr(false)
    try {
      const next = await RefreshCustomRuleSet(id)
      setCustomSets(next || [])
      setMsg('Удаленный список маршрутизации обновлен (Hot Reload).')
    } catch (e: unknown) {
      setMsgErr(true)
      setMsg(e instanceof Error ? e.message : String(e))
      void load()
    } finally {
      setBusyCustomId('')
    }
  }

  const handleDeleteCustomSet = async (id: string) => {
    if (snap?.locked) return
    setBusyCustomId(id)
    setMsgErr(false)
    try {
      const next = await DeleteCustomRuleSet(id)
      setCustomSets(next || [])
      setMsg('Список маршрутизации удален (Hot Reload).')
    } catch (e: unknown) {
      setMsgErr(true)
      setMsg(e instanceof Error ? e.message : String(e))
      void load()
    } finally {
      setBusyCustomId('')
    }
  }

  if (!snap) {
    if (loadErr) {
      return (
        <div className="vt-panel rounded-xl p-4 space-y-2 text-xs">
          <div className="text-rose-300 font-mono">Не удалось загрузить настройки маршрутизации: {loadErr}</div>
          <button type="button" onClick={() => void load()} className="vt-btn vt-btn-secondary px-3 py-1.5">
            Повторить
          </button>
        </div>
      )
    }
    return <div className="py-6 text-xs text-[#94A3B8]">Загрузка маршрутизации...</div>
  }

  return (
    <div className="space-y-4 text-xs">
      {/* Presets grid */}
      <section className="vt-panel rounded-xl p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm font-semibold text-valtis-cyan">
            <Route className="w-4 h-4" />
            <span>Профили умной маршрутизации</span>
            {snap.locked && (
              <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-amber-500/15 border border-amber-400/35 text-amber-200 text-[10px] font-mono">
                <Lock className="w-3 h-3" /> Provider locked
              </span>
            )}
          </div>
          <div className="flex items-center gap-2">
            <span className="text-[10px] font-mono text-slate-400">LRU cache: {snap.cacheSize}/1000</span>
            <button
              type="button"
              disabled={busy}
              onClick={() => void handleSyncGeo()}
              className="flex items-center gap-1 px-2.5 py-1 rounded-lg bg-white/5 hover:bg-valtis-cyan/15 border border-white/10 text-slate-200 hover:text-valtis-cyan disabled:opacity-40"
            >
              <Download className="w-3.5 h-3.5" />
              <span>{busy ? 'Загрузка Geo...' : 'Обновить GeoSite/GeoIP'}</span>
            </button>
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 lg:grid-cols-5 gap-2">
          {(snap.profiles || []).map((prof) => {
            const active = snap.activeProfile === prof.id
            return (
              <button
                key={prof.id}
                type="button"
                disabled={snap.locked && !active}
                onClick={() => void handleSelectProfile(prof.id)}
                className={`text-left p-3 rounded-xl border transition-all disabled:opacity-40 ${
                  active
                    ? 'bg-[#1E1E1E] border-[#00FFFF] text-[#EDEDED]'
                    : 'bg-black/45 border-white/10 hover:border-valtis-cyan/30 text-slate-300'
                }`}
              >
                <div className="flex items-center justify-between gap-1">
                  <span className="font-semibold text-xs text-white">{prof.name}</span>
                  {prof.provider && (
                    <span className="text-[9px] font-mono px-1.5 py-0.5 rounded bg-valtis-mint/15 text-valtis-mint">ISP</span>
                  )}
                </div>
                <p className="text-[10px] text-slate-400 mt-1 leading-snug">{prof.description}</p>
              </button>
            )
          })}
        </div>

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

      {/* Real sing-box binary .srs Rule-Sets + 1-click Service Toggles */}
      {srsSnap && (
        <section className="vt-panel rounded-xl p-4 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-sm font-semibold text-valtis-mint">
              <Shield className="w-4 h-4" />
              <span>Быстрые правила сервисов и .srs базы sing-box</span>
            </div>
            <div className="flex items-center gap-2">
              <span className="text-[10px] font-mono text-slate-400">
                .srs в кэше: {(srsSnap.entries || []).filter((e) => e.downloaded).length}/{srsSnap.entries?.length || 0}
              </span>
              <button
                type="button"
                disabled={busySrs}
                onClick={() => void handleSyncSRS()}
                className="flex items-center gap-1 px-2.5 py-1 rounded-lg bg-valtis-cyan/10 hover:bg-valtis-cyan/20 border border-valtis-cyan/30 text-valtis-cyan disabled:opacity-40"
              >
                <Download className="w-3.5 h-3.5" />
                <span>{busySrs ? 'Загрузка .srs...' : 'Обновить .srs базы'}</span>
              </button>
            </div>
          </div>

          <div className="grid grid-cols-2 md:grid-cols-3 lg:grid-cols-7 gap-2">
            {(
              [
                { k: 'ruDirect', label: 'РФ напрямую', sub: 'Банки, Госуслуги' },
                { k: 'youtubeProxy', label: 'YouTube', sub: 'Всегда через VPN' },
                { k: 'discordProxy', label: 'Discord', sub: 'Голос и чат' },
                { k: 'aiProxy', label: 'ChatGPT / AI', sub: 'OpenAI, Claude' },
                { k: 'telegramProxy', label: 'Telegram', sub: 'API и звонки' },
                { k: 'blockAds', label: 'Блок рекламы', sub: 'Баннеры и ads' },
                { k: 'blockSpyware', label: 'Анти-шпион', sub: 'Телеметрия, трекеры' },
              ] as const
            ).map((item) => {
              const on = Boolean(srsSnap.toggles?.[item.k])
              return (
                <button
                  key={item.k}
                  type="button"
                  disabled={snap.locked}
                  onClick={() => void handleToggleService(item.k)}
                  className={`text-left p-2.5 rounded-xl border transition-all disabled:opacity-40 ${
                    on
                      ? 'bg-[#142024] border-[#00FFFF]/50 text-[#EDEDED]'
                      : 'bg-black/40 border-white/10 text-slate-400 hover:border-white/25'
                  }`}
                >
                  <div className="flex items-center justify-between gap-1">
                    <span className="font-semibold text-[11px]">{item.label}</span>
                    <span
                      className={`w-4 h-4 rounded-full flex items-center justify-center border ${
                        on ? 'bg-[#00FFFF]/20 border-[#00FFFF] text-[#00FFFF]' : 'border-white/20 text-transparent'
                      }`}
                    >
                      <Check className="w-2.5 h-2.5" />
                    </span>
                  </div>
                  <div className="text-[10px] text-slate-400 mt-0.5">{item.sub}</div>
                </button>
              )
            })}
          </div>
        </section>
      )}

      {/* Multi-Hop Chain (Entry -> Exit detour) + Per-Subscription Routing */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <section className="vt-panel rounded-xl p-4 space-y-2.5">
          <div className="flex items-center gap-2 text-sm font-semibold text-valtis-cyan">
            <Link2 className="w-4 h-4" />
            <span>Multi-Hop / Двойная цепочка (Entry -&gt; Exit)</span>
          </div>
          <p className="text-[11px] text-slate-400 leading-relaxed">
            Выберите промежуточный Entry-сервер (например, российский мост или белый список): любой выбранный Exit-сервер пойдет через него по sing-box <span className="font-mono text-slate-200">detour</span>.
          </p>
          <select
            aria-label="Промежуточный Entry-сервер для Multi-Hop"
            value={defaultChainId}
            onChange={(e) => void handleChainChange(e.target.value)}
            className="w-full p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 text-white font-mono text-[11px]"
          >
            <option value="">Выкл (прямое подключение к выбранной локации)</option>
            {profiles.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
                {p.address && !p.address.includes('скрыт') ? ` (${p.address})` : ''}
              </option>
            ))}
          </select>
        </section>

        <section className="vt-panel rounded-xl p-4 space-y-2.5">
          <div className="flex items-center gap-2 text-sm font-semibold text-valtis-mint">
            <Layers className="w-4 h-4" />
            <span>Маршрутизация по подпискам</span>
          </div>
          {subs.length === 0 ? (
            <div className="text-[11px] text-slate-500">Добавьте подписку, чтобы назначить ей отдельный профиль маршрутизации.</div>
          ) : (
            <div className="space-y-1.5 max-h-36 overflow-y-auto pr-1">
              {subs.map((sub) => {
                const subLocked = Boolean(snap.locked || sub.ownerPolicy?.lockRouting)
                const effectiveVal = sub.ownerPolicy?.lockRouting
                  ? sub.ownerPolicy.routingProfile || 'smart'
                  : sub.policy?.routingProfile || sub.routingProfile || ''
                return (
                  <div
                    key={sub.id}
                    className="flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-lg bg-black/40 border border-white/10"
                  >
                    <div className="flex items-center gap-1.5 min-w-0">
                      <span className="text-[11px] text-slate-200 truncate">{sub.name}</span>
                      {subLocked && (
                        <span className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded bg-amber-500/15 border border-amber-400/35 text-amber-200 text-[9px] font-mono shrink-0">
                          <Lock className="w-2.5 h-2.5" /> Замок
                        </span>
                      )}
                    </div>
                    <select
                      aria-label={`Профиль маршрутизации для ${sub.name}`}
                      disabled={subLocked}
                      value={effectiveVal}
                      onChange={(e) => void handleSubRoutingChange(sub.id, e.target.value)}
                      className="px-2 py-1 rounded-lg bg-valtis-bg border border-valtis-cyan/25 text-[11px] font-mono text-white disabled:opacity-45"
                    >
                      <option value="">Глобальный ({snap.activeProfile})</option>
                      <option value="smart">Smart</option>
                      <option value="ru_direct">RU Direct</option>
                      <option value="global">Global (весь трафик)</option>
                      <option value="direct">Direct (без прокси)</option>
                    </select>
                  </div>
                )
              })}
            </div>
          )}
        </section>
      </div>

      {/* Custom Remote Routing Rule-Sets (GitHub / HTTPS / Happ / .srs / JSON / domain lists) */}
      <section className="vt-panel rounded-xl p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm font-semibold text-valtis-cyan">
            <Globe className="w-4 h-4" />
            <span>Свои списки маршрутизации (GitHub / HTTPS / Happ / .srs / JSON)</span>
          </div>
          <span className="text-[10px] font-mono text-slate-400">
            Активно: {customSets.filter((c) => c.enabled).length}/{customSets.length}
          </span>
        </div>

        <p className="text-[11px] text-slate-400 leading-relaxed">
          Поддерживаются прямые и blob-ссылки GitHub, любые HTTPS-серверы (.srs, sing-box JSON, Clash/AdGuard/AntiFilter списки доменов и CIDR), ссылки{' '}
          <code className="text-slate-200">happ://routing/onadd/...</code> и вставка правил текстом. Файлы кэшируются локально и работают даже оффлайн.
        </p>

        <div className="grid grid-cols-1 lg:grid-cols-[minmax(0,1fr)_180px_135px_auto] gap-2 items-start">
          <textarea
            rows={2}
            value={customInput}
            onChange={(e) => setCustomInput(e.target.value)}
            placeholder="https://github.com/.../.srs  или  happ://routing/onadd/...  или список доменов/IP построчно"
            className="p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 font-mono text-white text-[11px] select-text resize-y"
          />
          <input
            value={customName}
            onChange={(e) => setCustomName(e.target.value)}
            placeholder="Название (опционально)"
            className="p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 text-white text-[11px]"
          />
          <select
            value={customAction}
            onChange={(e) => setCustomAction(e.target.value as Action)}
            className="p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 text-white text-[11px]"
          >
            <option value={Action.ActionProxy}>Через VPN (Proxy)</option>
            <option value={Action.ActionDirect}>Напрямую (Direct)</option>
            <option value={Action.ActionReject}>Блокировать (Reject)</option>
          </select>
          <button
            type="button"
            disabled={snap.locked || busyCustomImport || !customInput.trim()}
            onClick={() => void handleImportCustomSet()}
            className="inline-flex items-center justify-center gap-1.5 px-3 py-2 rounded-xl bg-valtis-cyan/20 hover:bg-valtis-cyan/30 border border-valtis-cyan/40 text-valtis-cyan font-medium disabled:opacity-40"
          >
            <Download className="w-3.5 h-3.5" />
            <span>{busyCustomImport ? 'Загрузка...' : 'Загрузить'}</span>
          </button>
        </div>

        {/* 1-Click Curated GitHub Routing Packs */}
        {customPresets.length > 0 && (
          <div className="space-y-1.5">
            <div className="text-[10px] font-mono uppercase tracking-wider text-slate-400">
              Быстрое добавление с GitHub / Community (1 клик)
            </div>
            <div className="flex flex-wrap gap-1.5">
              {customPresets.map((pr) => {
                const already = customSets.some((c) => c.url === pr.url)
                return (
                  <button
                    key={pr.id}
                    type="button"
                    disabled={snap.locked || busyCustomImport}
                    onClick={() => void handleImportCustomSet(pr.url, pr.name, pr.action)}
                    className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg border text-[11px] transition-colors disabled:opacity-40 ${
                      already
                        ? 'bg-valtis-mint/10 border-valtis-mint/35 text-valtis-mint'
                        : 'bg-black/45 border-white/10 hover:border-valtis-cyan/40 text-slate-200 hover:text-valtis-cyan'
                    }`}
                  >
                    {already ? <Check className="w-3 h-3" /> : <Plus className="w-3 h-3" />}
                    <span>{pr.name}</span>
                  </button>
                )
              })}
            </div>
          </div>
        )}

        {/* Active Imported Custom Rule-Sets List */}
        {customSets.length > 0 && (
          <div className="divide-y divide-white/[0.06] rounded-xl border border-white/[0.08] bg-black/35">
            {customSets.map((cs) => (
              <div key={cs.id} className="px-3 py-2 flex flex-wrap items-center justify-between gap-2">
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="font-medium text-white truncate">{cs.name}</span>
                    <span className="px-1.5 py-0.5 rounded bg-white/[0.06] text-[10px] font-mono uppercase text-slate-300">
                      {cs.format}
                    </span>
                    <span
                      className={`px-1.5 py-0.5 rounded text-[10px] font-mono uppercase ${
                        cs.format === 'happ'
                          ? 'bg-purple-500/15 text-purple-300'
                          : cs.action === Action.ActionDirect
                            ? 'bg-valtis-mint/15 text-valtis-mint'
                            : cs.action === Action.ActionReject
                              ? 'bg-rose-500/15 text-rose-300'
                              : 'bg-valtis-cyan/15 text-valtis-cyan'
                      }`}
                    >
                      {cs.format === 'happ' ? 'multi' : cs.action}
                    </span>
                    <span className="text-[10px] font-mono text-slate-400">
                      {cs.format === 'srs' ? `${Math.max(1, Math.round(cs.sizeBytes / 1024))} КБ` : `${cs.ruleCount} правил`}
                    </span>
                  </div>
                  <div className="text-[10px] font-mono text-slate-500 truncate mt-0.5">{cs.url}</div>
                </div>
                <div className="flex items-center gap-2 shrink-0">
                  <ToggleSwitch
                    checked={Boolean(cs.enabled)}
                    disabled={snap.locked || busyCustomId === cs.id}
                    ariaLabel={`Включить список ${cs.name}`}
                    onChange={(v) => void handleToggleCustomSet(cs.id, v)}
                  />
                  {cs.url && cs.url !== 'inline' && !cs.url.toLowerCase().startsWith('happ://') && (
                    <button
                      type="button"
                      disabled={snap.locked || busyCustomId === cs.id}
                      onClick={() => void handleRefreshCustomSet(cs.id)}
                      className="p-1.5 rounded-lg bg-white/5 hover:bg-valtis-cyan/15 border border-white/10 text-slate-300 hover:text-valtis-cyan disabled:opacity-40"
                    >
                      <RefreshCw className={`w-3.5 h-3.5 ${busyCustomId === cs.id ? 'animate-spin' : ''}`} />
                    </button>
                  )}
                  <button
                    type="button"
                    disabled={snap.locked || busyCustomId === cs.id}
                    onClick={() => void handleDeleteCustomSet(cs.id)}
                    className="p-1.5 rounded-lg bg-white/5 hover:bg-rose-500/15 border border-white/10 text-slate-400 hover:text-rose-400 disabled:opacity-40"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </section>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        {/* User rules editor */}
        <section className="vt-panel rounded-xl p-4 space-y-3">
          <div className="text-sm font-semibold text-valtis-mint">Пользовательские правила (user-rules.json)</div>
          <div className="grid grid-cols-1 sm:grid-cols-[120px_minmax(0,1fr)_95px_auto] gap-1.5">
            <select
              value={ruleType}
              onChange={(e) => setRuleType(e.target.value as RuleType)}
              className="p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 text-white"
            >
              <option value={RuleType.RuleDomainSuffix}>DomainSuffix</option>
              <option value={RuleType.RuleFixedDomain}>Domain</option>
              <option value={RuleType.RuleProcess}>Process</option>
              <option value={RuleType.RuleCIDR}>IP-CIDR</option>
              <option value={RuleType.RulePort}>Port</option>
              <option value={RuleType.RuleGeosite}>GeoSite</option>
              <option value={RuleType.RuleGeoIP}>GeoIP</option>
            </select>
            <input
              value={ruleValue}
              onChange={(e) => setRuleValue(e.target.value)}
              placeholder="sberbank.ru / steam.exe / 10.0.0.0/8"
              className="p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 font-mono text-white"
            />
            <select
              value={ruleAction}
              onChange={(e) => setRuleAction(e.target.value as Action)}
              className="p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 text-white"
            >
              <option value={Action.ActionDirect}>Direct</option>
              <option value={Action.ActionProxy}>Proxy</option>
              <option value={Action.ActionReject}>Block</option>
            </select>
            <button
              type="button"
              disabled={snap.locked}
              onClick={() => void handleAddRule()}
              className="px-3 py-2 rounded-xl bg-valtis-cyan/20 hover:bg-valtis-cyan/30 border border-valtis-cyan/40 text-valtis-cyan disabled:opacity-40"
            >
              <Plus className="w-4 h-4" />
            </button>
          </div>

          <div className="max-h-48 overflow-y-auto divide-y divide-white/5 font-mono text-[11px]">
            {(snap.userRules || []).length === 0 ? (
              <div className="py-4 text-center text-slate-500">Пользовательских правил пока нет.</div>
            ) : (
              (snap.userRules || []).map((r, i) => (
                <div key={`${r.id}-${i}`} className="py-1.5 flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2 min-w-0">
                    <span className="px-1.5 py-0.5 rounded bg-white/5 text-slate-400">{r.type}</span>
                    <span className="text-white truncate">{r.value}</span>
                  </div>
                  <div className="flex items-center gap-2 shrink-0">
                    <span
                      className={`px-1.5 py-0.5 rounded uppercase text-[10px] ${
                        r.action === Action.ActionDirect
                          ? 'bg-valtis-mint/15 text-valtis-mint'
                          : r.action === Action.ActionReject
                            ? 'bg-rose-500/15 text-rose-300'
                            : 'bg-valtis-cyan/15 text-valtis-cyan'
                      }`}
                    >
                      {r.action}
                    </span>
                    <button
                      type="button"
                      disabled={snap.locked}
                      onClick={() => void handleDeleteRule(i)}
                      className="text-slate-400 hover:text-rose-400 disabled:opacity-40"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>
              ))
            )}
          </div>
        </section>

        {/* Live deterministic rule evaluator */}
        <section className="vt-panel rounded-xl p-4 space-y-3">
          <div className="text-sm font-semibold text-valtis-cyan">Проверка маршрута (Live Evaluate)</div>
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
            <input
              value={testDomain}
              onChange={(e) => setTestDomain(e.target.value)}
              placeholder="Домен (youtube.com)"
              className="p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 font-mono text-white"
            />
            <input
              value={testIP}
              onChange={(e) => setTestIP(e.target.value)}
              placeholder="IP (77.88.8.8)"
              className="p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 font-mono text-white"
            />
            <input
              value={testProc}
              onChange={(e) => setTestProc(e.target.value)}
              placeholder="Процесс (steam.exe)"
              className="p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 font-mono text-white"
            />
          </div>
          <button
            type="button"
            onClick={() => void handleEvaluate()}
            className="vt-btn vt-btn-accent-soft px-3.5 py-1.5"
          >
            <Search className="w-3.5 h-3.5" />
            <span>Проверить маршрут</span>
          </button>

          {testResult && (
            <div className="p-3 rounded-xl bg-black/55 border border-valtis-cyan/25 font-mono text-[11px] flex items-center justify-between">
              <span>
                Решение:{' '}
                <strong
                  className={
                    testResult.outbound === 'direct'
                      ? 'text-valtis-mint'
                      : testResult.outbound === 'block'
                        ? 'text-rose-400'
                        : 'text-valtis-cyan'
                  }
                >
                  {testResult.outbound.toUpperCase()}
                </strong>
              </span>
              <span className="text-slate-400">
                rule: {testResult.ruleId || 'default'} ({testResult.ruleType || 'default'}) {testResult.cached ? '· LRU hit' : ''}
              </span>
            </div>
          )}
        </section>
      </div>
    </div>
  )
}
