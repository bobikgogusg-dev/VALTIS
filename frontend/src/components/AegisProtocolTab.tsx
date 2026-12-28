import React, { useCallback, useEffect, useState } from 'react'
import {
  Activity,
  Check,
  Copy,
  KeyRound,
  Layers,
  Lock,
  Network,
  Plus,
  RefreshCw,
  Save,
  Server,
  ShieldCheck,
  Trash2,
  Waves,
} from 'lucide-react'
import {
  ApplyMaximumPrivacyPreset,
  ConfigureRUEUBridge,
  CreateAegisProfile,
  DeleteAegisFeature,
  ExportAegisCompatBundle,
  GenerateAegisKeyPair,
  GetAegisAutopilotStatus,
  GetAegisConfig,
  GetProfileAnonymityMap,
  IsMaxAnonymityActive,
  ObserveAegisWave,
  ResetAegisDefaults,
  SetAegisAutopilotEnabled,
  SetPrivacyMode,
  ToggleAegisFeature,
  TriggerAegisAutopilotProbeNow,
  UpdateAegisConfig,
  UpsertAegisFeature,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type {
  AegisAutopilotStatus,
  AegisKeyPairBundle,
  MaxPrivacySummary,
} from '../../wailsjs/valtis-next/backend/core/models'
import type {
  CompatExportBundle,
  Config as AegisConfig,
  CustomFeature,
  FeatureCategory,
  GearID,
  ShiftDecision,
} from '../../wailsjs/valtis-next/backend/protocols/aegis/models'
import { useServersStore } from '../stores/useServersStore'
import { pushToast } from '../stores/useToastStore'
import { TactileButton, ToggleSwitch } from './ui/Controls'
import { Tooltip } from './ui/Tooltip'

async function copyTextWithToast(text: string, label: string) {
  try {
    await navigator.clipboard.writeText(text)
    pushToast({ kind: 'copy', message: `Скопировано: ${label}` })
  } catch {
    pushToast({ kind: 'error', message: `Не удалось скопировать: ${label}` })
  }
}

const GEARS: { id: GearID; title: string; badge: string; desc: string }[] = [
  {
    id: 'xhttp-reality' as GearID,
    title: 'Gear 1: XHTTP + REALITY + ML-KEM',
    badge: 'По умолчанию',
    desc: 'Анти-16 КБ ТСПУ + анти-ИИ ротация сессий xmux + Referer padding. Работает в VALTIS, Happ, v2rayN, V2RayTun, Shadowrocket.',
  },
  {
    id: 'vision-reality' as GearID,
    title: 'Gear 2: VLESS + REALITY + Vision',
    badge: 'Макс. скорость',
    desc: 'Минимальный пинг, без TLS-in-TLS. Работает абсолютно во всех популярных клиентах.',
  },
  {
    id: 'anytls-pad' as GearID,
    title: 'Gear 3: AnyTLS + Padding + Fragment',
    badge: 'Анти-GFW',
    desc: 'Нативный AnyTLS в sing-box 1.14 с динамической padding_scheme и фрагментацией ClientHello. Работает в VALTIS, Hiddify, Nekobox, Mihomo.',
  },
  {
    id: 'xhttp-cdn' as GearID,
    title: 'Gear 4: XHTTP + TLS 1.3 (CDN)',
    badge: 'Скрытый IP',
    desc: 'Трафик за Cloudflare / CDN / реальным веб-сайтом. Полностью скрывает IP VPS от ASN-банов и активного пробинга.',
  },
  {
    id: 'ru-bridge' as GearID,
    title: 'Gear 5: RU-мост -> EU-выход',
    badge: 'Белые списки',
    desc: 'Прозрачный каскад через российский IP из белого списка. Работает во всех клиентах через обычную vless:// ссылку.',
  },
]

const BRIDGE_ROUTE_PRESETS = [
  { label: 'Авто (РФ -> ЕС)', sni: 'vk.com', port: 443, pool: ['vk.com', 'ya.ru', 'ozon.ru', 'yandex.ru', 'max.ru', 'dzen.ru', 'mail.ru'] },
  { label: 'Москва -> Италия', sni: 'vk.com', port: 443, pool: ['vk.com', 'ya.ru', 'ozon.ru', 'yandex.ru'] },
  { label: 'Москва -> Германия', sni: 'yandex.ru', port: 443, pool: ['yandex.ru', 'vk.com', 'sberbank.ru', 'selectel.ru'] },
  { label: 'СПб -> Финляндия', sni: 'ozon.ru', port: 443, pool: ['ozon.ru', 'ya.ru', 'wildberries.ru', 'mts.ru'] },
  { label: 'Москва -> Польша', sni: 'ya.ru', port: 443, pool: ['ya.ru', 'vk.com', 'avito.ru', 'tbank.ru'] },
  { label: 'СПб -> Швеция', sni: 'max.ru', port: 443, pool: ['max.ru', 'dzen.ru', 'rutube.ru', 'cloud.yandex.ru'] },
]

const RU_WHITE_SNIS = [
  'vk.com',
  'ya.ru',
  'yandex.ru',
  'ozon.ru',
  'wildberries.ru',
  'max.ru',
  'mail.ru',
  'dzen.ru',
  'rutube.ru',
  'gosuslugi.ru',
  'sberbank.ru',
  'tbank.ru',
  'avito.ru',
  'kinopoisk.ru',
  'mts.ru',
  'megafon.ru',
  'selectel.ru',
  'cloud.yandex.ru',
]

const GLOBAL_REALITY_SNIS = [
  'www.microsoft.com',
  'cdn.jsdelivr.net',
  'www.apple.com',
  'aws.amazon.com',
  'www.cloudflare.com',
  'github.com',
  'www.samsung.com',
  'www.nvidia.com',
  'www.amd.com',
  'dl.google.com',
  'www.yahoo.com',
  'www.bing.com',
]

const FEATURE_CATEGORIES: { id: FeatureCategory; label: string; hintKey: string; hintVal: string }[] = [
  { id: 'header' as FeatureCategory, label: 'HTTP-заголовок', hintKey: 'X-Custom-Client', hintVal: 'Chrome/134' },
  { id: 'padding' as FeatureCategory, label: 'Паддинг / Анти-16КБ', hintKey: 'xPaddingBytes', hintVal: '120-950' },
  { id: 'xmux' as FeatureCategory, label: 'XMUX ротация (Анти-ИИ)', hintKey: 'hMaxReusableSecs', hintVal: '35-120' },
  { id: 'sni' as FeatureCategory, label: 'SNI-донор / Пул', hintKey: 'pool', hintVal: 'www.microsoft.com,cdn.jsdelivr.net' },
  { id: 'fragment' as FeatureCategory, label: 'TLS-фрагментация', hintKey: 'lengthRange', hintVal: '30-80' },
  { id: 'transport' as FeatureCategory, label: 'XHTTP транспорт', hintKey: 'xhttpPath', hintVal: '/api/v3/sync' },
  { id: 'split' as FeatureCategory, label: 'Асимметричный Split', hintKey: 'path', hintVal: '/api/v3/stream' },
]

export const AegisProtocolTab: React.FC = () => {
  const syncServers = useServersStore((s) => s.sync)
  const [cfg, setCfg] = useState<AegisConfig | null>(null)
  const [bundle, setBundle] = useState<CompatExportBundle | null>(null)
  const [apStatus, setApStatus] = useState<AegisAutopilotStatus | null>(null)
  const [waveDec, setWaveDec] = useState<ShiftDecision | null>(null)
  const [saving, setSaving] = useState(false)
  const [probingLive, setProbingLive] = useState(false)
  const [applyingPrivacy, setApplyingPrivacy] = useState(false)
  const [privacySummary, setPrivacySummary] = useState<MaxPrivacySummary | null>(null)
  const [generatedKeys, setGeneratedKeys] = useState<AegisKeyPairBundle | null>(null)
  const [configuringBridge, setConfiguringBridge] = useState(false)
  const [bridgeAutoMode, setBridgeAutoMode] = useState(true)
  const [serverAutoMode, setServerAutoMode] = useState(true)
  const [statusMsg, setStatusMsg] = useState('')
  const [showServerJson, setShowServerJson] = useState<'none' | 'xray' | 'singbox' | 'nginx443'>('none')

  // Custom feature creator state
  const [newFeatName, setNewFeatName] = useState('')
  const [newFeatCat, setNewFeatCat] = useState<FeatureCategory>('header' as FeatureCategory)
  const [newFeatKey, setNewFeatKey] = useState('X-Client-Profile')
  const [newFeatVal, setNewFeatVal] = useState('chrome-desktop')
  const [newFeatDesc, setNewFeatDesc] = useState('')

  const loadAll = useCallback(async () => {
    try {
      const c = await GetAegisConfig()
      if (c) {
        setCfg(c)
        const exp = await ExportAegisCompatBundle(c)
        if (exp) setBundle(exp)
      }
      const ap = await GetAegisAutopilotStatus()
      if (ap) setApStatus(ap)
      const [maxActive, anonMap] = await Promise.all([
        IsMaxAnonymityActive().catch(() => false),
        GetProfileAnonymityMap().catch((): Record<string, { allowed?: boolean } | undefined> => ({})),
      ])
      const entries = Object.values(anonMap || {}).filter(Boolean) as Array<{ allowed?: boolean }>
      setPrivacySummary({
        enabled: Boolean(maxActive),
        tunnelMode: '',
        killSwitch: false,
        routingProfile: maxActive ? 'global' : '',
        dnsMode: maxActive ? 'doh' : '',
        sendHwid: true,
        blockWebRtcStun: Boolean(maxActive),
        blockIpv6: Boolean(maxActive),
        splitMode: maxActive ? 'off' : '',
        blockedLocations: entries.filter((x) => !x.allowed).length,
        totalLocations: entries.length,
        summary: maxActive ? 'Режим максимальной анонимности активен' : '',
      })
    } catch {
      // Ignore outside Wails runtime
    }
  }, [])

  useEffect(() => {
    void loadAll()
  }, [loadAll])

  const handleSave = async (nextCfg?: AegisConfig) => {
    const target = nextCfg || cfg
    if (!target) return
    setSaving(true)
    setStatusMsg('')
    try {
      const updated = await UpdateAegisConfig(target)
      setCfg(updated)
      const exp = await ExportAegisCompatBundle(updated)
      setBundle(exp)
      setStatusMsg('Протокол VALTIS-Aegis сохранен и применен.')
      pushToast({ kind: 'success', message: 'Настройки VALTIS-Aegis сохранены' })
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e)
      setStatusMsg(msg)
      pushToast({ kind: 'error', message: msg })
    } finally {
      setSaving(false)
    }
  }

  const handleResetDefaults = async () => {
    try {
      const def = await ResetAegisDefaults()
      setCfg(def)
      const exp = await ExportAegisCompatBundle(def)
      setBundle(exp)
      setWaveDec(null)
      setStatusMsg('Восстановлен идеальный пресет VALTIS-Aegis по умолчанию.')
      pushToast({ kind: 'success', message: 'Восстановлен пресет по умолчанию' })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
    }
  }

  const handleToggleFeature = async (id: string, enabled: boolean) => {
    try {
      const updated = await ToggleAegisFeature(id, enabled)
      setCfg(updated)
      const exp = await ExportAegisCompatBundle(updated)
      setBundle(exp)
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
    }
  }

  const handleCreateFeature = async () => {
    if (!newFeatName.trim() || !newFeatKey.trim() || !newFeatVal.trim()) {
      pushToast({ kind: 'warn', message: 'Заполните название, параметр и значение фичи' })
      return
    }
    const slug =
      'custom-' +
      newFeatName
        .trim()
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, '-')
        .replace(/^-|-$/g, '') +
      '-' +
      String(Date.now()).slice(-4)
    const feat = {
      id: slug,
      name: newFeatName.trim(),
      category: newFeatCat,
      enabled: true,
      builtIn: false,
      description: newFeatDesc.trim() || `Пользовательская фича (${newFeatKey.trim()}=${newFeatVal.trim()})`,
      params: { [newFeatKey.trim()]: newFeatVal.trim() },
    } as CustomFeature
    try {
      const updated = await UpsertAegisFeature(feat)
      setCfg(updated)
      const exp = await ExportAegisCompatBundle(updated)
      setBundle(exp)
      setNewFeatName('')
      setNewFeatDesc('')
      pushToast({ kind: 'success', message: `Фича "${feat.name}" добавлена в VALTIS-Aegis` })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
    }
  }

  const handleDeleteFeature = async (id: string) => {
    try {
      const updated = await DeleteAegisFeature(id)
      setCfg(updated)
      const exp = await ExportAegisCompatBundle(updated)
      setBundle(exp)
      pushToast({ kind: 'info', message: 'Пользовательская фича удалена' })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
    }
  }

  const handleTestWave = async (kind: '16kb' | 'sni' | 'whitelist' | 'ml') => {
    try {
      const sample = {
        networkType: kind === 'whitelist' ? 'lte' : 'wifi',
        synTimeout: kind === 'whitelist',
        tlsHandshakeReset: kind === 'sni',
        stalledBytes: kind === '16kb' ? 16384 : 0,
        udpSilentDrop: false,
        lossRatio: 0,
        longFlowThrottled: kind === 'ml',
        rttMs: 55,
      }
      const dec = await ObserveAegisWave(sample)
      setWaveDec(dec)
      const latest = await GetAegisConfig()
      if (latest) {
        setCfg(latest)
        setBundle(await ExportAegisCompatBundle(latest))
      }
      pushToast({ kind: 'info', message: dec.reason })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
    }
  }

  const handleToggleAutopilot = async (enabled: boolean) => {
    try {
      const next = await SetAegisAutopilotEnabled(enabled)
      setApStatus(next)
      pushToast({ kind: 'info', message: enabled ? 'Автопилот волн ТСПУ включен' : 'Автопилот волн ТСПУ отключен' })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
    }
  }

  const handleLiveAutopilotProbe = async () => {
    setProbingLive(true)
    try {
      const dec = await TriggerAegisAutopilotProbeNow()
      setWaveDec(dec)
      const [ap, latest] = await Promise.all([GetAegisAutopilotStatus(), GetAegisConfig()])
      if (ap) setApStatus(ap)
      if (latest) {
        setCfg(latest)
        setBundle(await ExportAegisCompatBundle(latest))
      }
      pushToast({ kind: 'info', message: dec.reason })
    } catch (e: unknown) {
      pushToast({ kind: 'warn', message: e instanceof Error ? e.message : String(e) })
    } finally {
      setProbingLive(false)
    }
  }

  const handleAddToServerList = async () => {
    if (!cfg) return
    try {
      await CreateAegisProfile(cfg)
      await syncServers()
      pushToast({ kind: 'success', message: 'Профиль VALTIS-Aegis добавлен в список серверов' })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
    }
  }

  const handleApplyMaxPrivacy = async () => {
    setApplyingPrivacy(true)
    try {
      const nextMode = privacySummary?.enabled ? 'standard' : 'maximum'
      const res =
        nextMode === 'maximum' ? await ApplyMaximumPrivacyPreset() : await SetPrivacyMode('standard')
      setPrivacySummary(res)
      setStatusMsg(res.summary)
      await Promise.all([
        syncServers(),
        import('../stores/useSettingsStore').then((m) => m.useSettingsStore.getState().sync()),
        import('../stores/useAppearanceStore').then((m) => m.useAppearanceStore.getState().sync()),
      ])
      const latest = await GetAegisConfig().catch(() => null)
      if (latest) {
        setCfg(latest)
        setBundle(await ExportAegisCompatBundle(latest).catch(() => null))
      }
      pushToast({
        kind: nextMode === 'maximum' ? 'success' : 'info',
        message:
          nextMode === 'maximum'
            ? `Максимальная анонимность включена (серыми стали ${res.blockedLocations || 0} из ${res.totalLocations || 0} небезопасных локаций)`
            : 'Возвращен Стандартный режим приватности',
      })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
    } finally {
      setApplyingPrivacy(false)
    }
  }

  const handleGenerateKeys = async () => {
    if (!cfg) return
    try {
      const kp = await GenerateAegisKeyPair()
      setGeneratedKeys(kp)
      const nextCfg = {
        ...cfg,
        uuid: kp.uuid,
        public_key: kp.realityPublicKey,
        short_id: kp.shortId,
        anytls_password: kp.anytlsPassword,
        xhttp_path: kp.randomXhttpPath,
        padding_scheme: kp.randomPadding,
      } as AegisConfig
      const saved = await UpdateAegisConfig(nextCfg)
      setCfg(saved)
      const exp = await ExportAegisCompatBundle(saved)
      setBundle(exp)
      pushToast({ kind: 'success', message: 'Сгенерированы и сохранены уникальные ключи REALITY X25519 + AnyTLS + паддинг' })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
    }
  }

  const handleApplyRUEUBridge = async () => {
    if (!cfg) return
    const bAddr = (cfg.bridge_address || '').trim()
    if (!bAddr) {
      pushToast({ kind: 'warn', message: 'Укажите IP российского моста (например, Москва VDS)' })
      return
    }
    setConfiguringBridge(true)
    try {
      const updated = await ConfigureRUEUBridge(
        bAddr,
        (cfg.bridge_sni || 'vk.com').trim(),
        (cfg.server || '').trim(),
        Boolean(cfg.bridge_only),
      )
      setCfg(updated)
      const exp = await ExportAegisCompatBundle(updated)
      setBundle(exp)
      setStatusMsg('Мост РФ -> ЕС применен: трафик идет через российский SNI, выход через ЕС.')
      pushToast({ kind: 'success', message: 'Мост РФ -> ЕС настроен и сохранен' })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
    } finally {
      setConfiguringBridge(false)
    }
  }

  if (!cfg) {
    return <div className="text-xs text-[#8A8A8A]">Загрузка конфигурации VALTIS-Aegis...</div>
  }

  return (
    <div className="space-y-6 text-xs">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-3 pb-3 border-b border-[#262626]">
        <div>
          <div className="flex items-center gap-2">
            <ShieldCheck className="w-4 h-4 text-[#00FFFF]" strokeWidth={1.75} />
            <h2 className="text-sm font-semibold text-[#EDEDED]">Единый протокол VALTIS-Aegis</h2>
            <span className="px-1.5 py-0.5 rounded bg-[#00FFAA]/10 border border-[#00FFAA]/30 text-[10px] font-mono text-[#00FFAA]">
              5 передач · Xray + sing-box
            </span>
          </div>
          <p className="text-[#8A8A8A] mt-0.5">
            Идеальный пресет против ТСПУ (16 КБ, белые списки, UDP-блок), GFW и ИИ-анализа трафика. Совместим с Happ, v2rayN, Hiddify и V2RayTun.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Tooltip content="Сбросить все параметры на боевой пресет по умолчанию">
            <TactileButton
              variant="secondary"
              size="sm"
              onClick={() => void handleResetDefaults()}
              icon={<RefreshCw className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />}
            >
              <span>Идеальный пресет</span>
            </TactileButton>
          </Tooltip>
          <TactileButton
            variant="primary"
            size="sm"
            loading={saving}
            onClick={() => void handleSave()}
            icon={<Save className="w-3.5 h-3.5" strokeWidth={1.7} />}
          >
            <span>Сохранить</span>
          </TactileButton>
        </div>
      </div>

      {/* 0. 1-Click Maximum Privacy & Anonymity Hardening */}
      <div className="vt-panel rounded-xl border border-[#00FFFF]/30 p-4 space-y-2.5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <Lock className="w-4 h-4 text-[#00FFAA]" strokeWidth={1.75} />
              <span className="font-semibold text-[#EDEDED]">Максимальная защита и анонимность (1 клик)</span>
            </div>
            <p className="text-[11px] text-[#8A8A8A] mt-0.5">
              Включает Global-маршрут (0% трафика мимо туннеля), шифрованный DoH DNS, блок IPv6 / WebRTC / STUN / mDNS, скрывает IP серверов, отключает Split Tunneling и активирует TUN + WFP Kill Switch при доступной службе. Обязательная привязка HWID сохраняется.
            </p>
          </div>
          <Tooltip
            content={
              privacySummary?.enabled
                ? 'Выключить строгий режим и вернуть доступ ко всем локациям и авто-режимам'
                : 'Перевести весь клиент в строгий режим без утечек IP, DNS, IPv6 и WebRTC (небезопасные локации и авто-режимы станут серыми)'
            }
          >
            <TactileButton
              variant={privacySummary?.enabled ? 'secondary' : 'accent'}
              size="sm"
              loading={applyingPrivacy}
              onClick={() => void handleApplyMaxPrivacy()}
              icon={<ShieldCheck className="w-3.5 h-3.5" strokeWidth={1.75} />}
            >
              <span>{privacySummary?.enabled ? 'Вернуть Стандартный' : 'Максимум анонимности'}</span>
            </TactileButton>
          </Tooltip>
        </div>
        {privacySummary && (
          <div className="px-3 py-2 rounded bg-[#0A0A0A] border border-[#00FFAA]/30 font-mono text-[11px] text-[#00FFAA]">
            {privacySummary.summary}
          </div>
        )}
      </div>

      {/* 1. Adaptive 5-Gear Selector & Wave Detector */}
      <div className="vt-panel rounded-xl p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Layers className="w-4 h-4 text-[#00FFFF]" />
            <span className="font-semibold text-[#EDEDED]">Адаптивная коробка передач (Wave Detector)</span>
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => setCfg({ ...cfg, mode: 'auto' })}
              className={`px-2.5 py-1 rounded text-[11px] font-medium border ${
                cfg.mode !== 'pinned'
                  ? 'bg-[#00FFFF]/15 border-[#00FFFF]/50 text-[#00FFFF]'
                  : 'bg-[#0A0A0A] border-[#262626] text-[#8A8A8A]'
              }`}
            >
              Авто-обход волн
            </button>
            <button
              type="button"
              onClick={() => setCfg({ ...cfg, mode: 'pinned' })}
              className={`px-2.5 py-1 rounded text-[11px] font-medium border ${
                cfg.mode === 'pinned'
                  ? 'bg-[#00FFFF]/15 border-[#00FFFF]/50 text-[#00FFFF]'
                  : 'bg-[#0A0A0A] border-[#262626] text-[#8A8A8A]'
              }`}
            >
              Закрепить передачу
            </button>
          </div>
        </div>

        <div className="grid grid-cols-1 gap-2">
          {GEARS.map((g) => {
            const active = cfg.active_gear === g.id
            return (
              <button
                key={g.id}
                type="button"
                onClick={() => setCfg({ ...cfg, active_gear: g.id })}
                className={`text-left px-3 py-2.5 rounded-md border transition-colors ${
                  active
                    ? 'bg-[#00FFFF]/10 border-[#00FFFF]/50'
                    : 'bg-[#0A0A0A] border-[#262626] hover:border-white/20'
                }`}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className={`font-medium ${active ? 'text-[#00FFFF]' : 'text-[#EDEDED]'}`}>{g.title}</span>
                  <span className="px-1.5 py-0.5 rounded bg-white/5 font-mono text-[10px] text-[#94A3B8]">
                    {active ? 'АКТИВНА' : g.badge}
                  </span>
                </div>
                <div className="text-[11px] text-[#8A8A8A] mt-0.5">{g.desc}</div>
              </button>
            )
          })}
        </div>

        {/* Live Wave Detector Autopilot Bar */}
        {apStatus && (
          <div className="px-3 py-2.5 rounded-md bg-[#0A0A0A] border border-[#262626] flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2 min-w-0">
              <Activity className={`w-3.5 h-3.5 shrink-0 ${apStatus.running ? 'text-[#00FFAA]' : 'text-[#64748B]'}`} />
              <div className="min-w-0">
                <div className="flex items-center gap-2 flex-wrap">
                  <span className="font-medium text-[#EDEDED]">Живой автопилот волн ТСПУ</span>
                  <span
                    className={`px-1.5 py-0.5 rounded font-mono text-[10px] ${
                      apStatus.running
                        ? 'bg-[#00FFAA]/15 text-[#00FFAA]'
                        : apStatus.enabled
                          ? 'bg-[#00FFFF]/10 text-[#00FFFF]'
                          : 'bg-white/5 text-[#8A8A8A]'
                    }`}
                  >
                    {apStatus.running ? 'АКТИВЕН В ТУННЕЛЕ' : apStatus.enabled ? 'ОЖИДАЕТ ПОДКЛЮЧЕНИЯ' : 'ВЫКЛ'}
                  </span>
                  <span className="text-[10px] font-mono text-[#64748B]">
                    переключений: {apStatus.autoShiftCount} · волна: {apStatus.lastWave || 'none'}
                  </span>
                </div>
                <div className="text-[10px] text-[#8A8A8A] mt-0.5">
                  С случайным джиттером 90-240с проверяет активный туннель на 16 КБ обрыв / сброс TLS и сам меняет передачу.
                </div>
              </div>
            </div>
            <div className="flex items-center gap-2 shrink-0">
              <Tooltip content="Проверить активное подключение на волну 16 КБ / сброс TLS прямо сейчас">
                <TactileButton
                  variant="secondary"
                  size="xs"
                  loading={probingLive}
                  onClick={() => void handleLiveAutopilotProbe()}
                >
                  <span>Проверить туннель</span>
                </TactileButton>
              </Tooltip>
              <ToggleSwitch
                checked={apStatus.enabled}
                onChange={(v) => void handleToggleAutopilot(v)}
                ariaLabel="Живой автопилот волн ТСПУ"
              />
            </div>
          </div>
        )}

        {/* Live Wave Detector Check */}
        <div className="pt-2 border-t border-[#262626] space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="flex items-center gap-1.5 text-[11px] text-[#94A3B8]">
              <Waves className="w-3.5 h-3.5 text-[#00FFAA]" />
              Проверка реакции на волны ТСПУ / GFW:
            </span>
            <div className="flex flex-wrap gap-1.5">
              <button
                type="button"
                onClick={() => void handleTestWave('16kb')}
                className="px-2 py-1 rounded bg-[#1E1E1E] border border-[#262626] text-[11px] text-[#EDEDED] hover:border-[#00FFFF]/40"
              >
                Волна 16 КБ
              </button>
              <button
                type="button"
                onClick={() => void handleTestWave('sni')}
                className="px-2 py-1 rounded bg-[#1E1E1E] border border-[#262626] text-[11px] text-[#EDEDED] hover:border-[#00FFFF]/40"
              >
                Сброс SNI/TLS
              </button>
              <button
                type="button"
                onClick={() => void handleTestWave('whitelist')}
                className="px-2 py-1 rounded bg-[#1E1E1E] border border-[#262626] text-[11px] text-[#EDEDED] hover:border-[#00FFFF]/40"
              >
                Белые списки
              </button>
              <button
                type="button"
                onClick={() => void handleTestWave('ml')}
                className="px-2 py-1 rounded bg-[#1E1E1E] border border-[#262626] text-[11px] text-[#EDEDED] hover:border-[#00FFFF]/40"
              >
                ИИ-троттлинг
              </button>
            </div>
          </div>
          {waveDec && (
            <div className="px-3 py-2 rounded bg-[#0A0A0A] border border-[#00FFAA]/30 font-mono text-[11px] text-[#00FFAA]">
              [{waveDec.wave}] {waveDec.fromGear} -&gt; {waveDec.toGear} · SNI: {waveDec.sniDonor} · {waveDec.reason}
            </div>
          )}
        </div>
      </div>

      {/* 2. Custom Features Pipeline (Built-in + Create Your Own) */}
      <div className="vt-panel rounded-xl p-4 space-y-3">
        <div>
          <div className="font-semibold text-[#EDEDED]">Модули и свои фичи протокола</div>
          <div className="text-[11px] text-[#8A8A8A]">
            Базовые защиты уже включены по умолчанию. Можно добавлять свои заголовки, пулы SNI, правила паддинга, ротацию XMUX и split-пути.
          </div>
        </div>

        <div className="divide-y divide-[#262626] rounded-md border border-[#262626] bg-[#0A0A0A]">
          {(cfg.custom_features || []).map((f) => (
            <div key={f.id} className="px-3 py-2.5 flex items-center justify-between gap-3">
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <span className="font-medium text-[#EDEDED] truncate">{f.name}</span>
                  <span className="px-1.5 py-0.5 rounded bg-white/5 font-mono text-[10px] text-[#00FFFF]">
                    {f.category}
                  </span>
                  {!f.builtIn && (
                    <span className="px-1.5 py-0.5 rounded bg-[#00FFAA]/10 font-mono text-[10px] text-[#00FFAA]">
                      custom
                    </span>
                  )}
                </div>
                {f.description && <div className="text-[11px] text-[#8A8A8A] mt-0.5">{f.description}</div>}
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <ToggleSwitch
                  checked={Boolean(f.enabled)}
                  onChange={(v) => void handleToggleFeature(f.id, v)}
                  ariaLabel={f.name}
                />
                {!f.builtIn && (
                  <Tooltip content="Удалить пользовательскую фичу">
                    <button
                      type="button"
                      onClick={() => void handleDeleteFeature(f.id)}
                      className="p-1 rounded text-[#8A8A8A] hover:text-[#EF4444]"
                      aria-label={`Удалить ${f.name}`}
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </Tooltip>
                )}
              </div>
            </div>
          ))}
        </div>

        {/* Add Custom Feature Form */}
        <div className="pt-2 border-t border-[#262626] space-y-2">
          <div className="text-[11px] font-medium text-[#EDEDED]">Создать свою фичу</div>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
            <input
              type="text"
              value={newFeatName}
              onChange={(e) => setNewFeatName(e.target.value)}
              placeholder="Название (напр. Мобильный SNI пул)"
              className="px-2.5 py-1.5 rounded bg-[#0A0A0A] border border-[#262626] text-[#EDEDED] placeholder-[#5A5A5A]"
            />
            <select
              value={newFeatCat}
              onChange={(e) => {
                const cat = e.target.value as FeatureCategory
                setNewFeatCat(cat)
                const meta = FEATURE_CATEGORIES.find((x) => x.id === cat)
                if (meta) {
                  setNewFeatKey(meta.hintKey)
                  setNewFeatVal(meta.hintVal)
                }
              }}
              className="px-2.5 py-1.5 rounded bg-[#0A0A0A] border border-[#262626] text-[#EDEDED]"
            >
              {FEATURE_CATEGORIES.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.label}
                </option>
              ))}
            </select>
            <input
              type="text"
              value={newFeatKey}
              onChange={(e) => setNewFeatKey(e.target.value)}
              placeholder="Ключ параметра"
              className="px-2.5 py-1.5 rounded bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED] placeholder-[#5A5A5A]"
            />
            <input
              type="text"
              value={newFeatVal}
              onChange={(e) => setNewFeatVal(e.target.value)}
              placeholder="Значение"
              className="px-2.5 py-1.5 rounded bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED] placeholder-[#5A5A5A]"
            />
          </div>
          <div className="flex items-center justify-between gap-2">
            <input
              type="text"
              value={newFeatDesc}
              onChange={(e) => setNewFeatDesc(e.target.value)}
              placeholder="Краткое описание (необязательно)"
              className="flex-1 px-2.5 py-1.5 rounded bg-[#0A0A0A] border border-[#262626] text-[#EDEDED] placeholder-[#5A5A5A]"
            />
            <TactileButton
              variant="accent"
              size="sm"
              onClick={() => void handleCreateFeature()}
              icon={<Plus className="w-3.5 h-3.5" />}
            >
              <span>Добавить фичу</span>
            </TactileButton>
          </div>
        </div>
      </div>

      {/* 2.5 RU -> EU Bridge Quick Configurator (Auto + Wide Manual Choice for Users & Key Admins) */}
      <div className="vt-panel rounded-xl p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Network className="w-4 h-4 text-[var(--valtis-primary)]" />
            <span className="font-semibold text-[#EDEDED]">Мост РФ -&gt; ЕС (например, Москва -&gt; Италия)</span>
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <div className="inline-flex rounded-lg bg-[#0B0E13] border border-white/10 p-0.5 text-[10px]">
              <button
                type="button"
                onClick={() => {
                  setBridgeAutoMode(true)
                  setCfg({
                    ...cfg,
                    bridge_sni: cfg.bridge_sni || 'vk.com',
                    bridge_sni_pool: RU_WHITE_SNIS.slice(0, 8),
                    bridge_port: cfg.bridge_port || 443,
                  })
                }}
                className={`px-2 py-0.5 rounded font-medium transition-colors ${
                  bridgeAutoMode
                    ? 'bg-[rgb(var(--valtis-primary-rgb)/0.2)] text-[var(--valtis-primary)]'
                    : 'text-[#94A3B8] hover:text-white'
                }`}
              >
                Авто-подбор
              </button>
              <button
                type="button"
                onClick={() => setBridgeAutoMode(false)}
                className={`px-2 py-0.5 rounded font-medium transition-colors ${
                  !bridgeAutoMode
                    ? 'bg-[rgb(var(--valtis-primary-rgb)/0.2)] text-[var(--valtis-primary)]'
                    : 'text-[#94A3B8] hover:text-white'
                }`}
              >
                Ручной выбор
              </button>
            </div>
            <Tooltip content="Настроить Gear 5 на российский IP из белого списка и скрыть EU-выход">
              <TactileButton
                variant="secondary"
                size="xs"
                loading={configuringBridge}
                onClick={() => void handleApplyRUEUBridge()}
              >
                <span>Применить мост РФ -&gt; ЕС</span>
              </TactileButton>
            </Tooltip>
          </div>
        </div>
        <p className="text-[11px] text-[#94A3B8]">
          Провайдер и ТСПУ видят только обычный TLS 1.3 к российскому IP (Яндекс / VK / Selectel / Cloud) с доменом из белого списка, а сайты видят только IP выхода в ЕС. В режиме «Авто-подбор» пул белых SNI ротируется автоматически; в «Ручном» доступен выбор маршрута, порта и 18+ доменов.
        </p>

        {/* Quick Route Presets */}
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-[10px] text-[#94A3B8]">Маршруты:</span>
          {BRIDGE_ROUTE_PRESETS.map((rp) => (
            <button
              key={rp.label}
              type="button"
              onClick={() =>
                setCfg({
                  ...cfg,
                  bridge_sni: rp.sni,
                  bridge_sni_pool: rp.pool,
                  bridge_port: rp.port,
                })
              }
              className="px-2 py-0.5 rounded font-mono text-[10px] bg-white/[0.04] hover:bg-white/[0.09] border border-white/10 text-[#CBD5E1]"
            >
              {rp.label}
            </button>
          ))}
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-2">
          <label className="space-y-1">
            <span className="text-[11px] text-[#94A3B8]">IP моста в РФ (Москва / СПб)</span>
            <input
              type="text"
              value={cfg.bridge_address || ''}
              onChange={(e) => setCfg({ ...cfg, bridge_address: e.target.value })}
              placeholder="IP российского VDS"
              className="vt-input w-full px-2.5 py-1.5 font-mono text-[#EDEDED]"
            />
          </label>
          <label className="space-y-1">
            <span className="text-[11px] text-[#94A3B8]">Порт моста (443 / свой)</span>
            <input
              type="number"
              min={1}
              max={65535}
              value={cfg.bridge_port || 443}
              onChange={(e) => setCfg({ ...cfg, bridge_port: Number(e.target.value) || 443 })}
              className="vt-input w-full px-2.5 py-1.5 font-mono text-[#EDEDED]"
            />
          </label>
          <label className="space-y-1">
            <span className="text-[11px] text-[#94A3B8]">SNI-донор моста (РФ)</span>
            <input
              type="text"
              value={cfg.bridge_sni || 'vk.com'}
              onChange={(e) => {
                setBridgeAutoMode(false)
                setCfg({ ...cfg, bridge_sni: e.target.value })
              }}
              placeholder="vk.com"
              className="vt-input w-full px-2.5 py-1.5 font-mono text-[#EDEDED]"
            />
          </label>
          <label className="space-y-1">
            <span className="text-[11px] text-[#94A3B8]">IP выхода в ЕС (Италия / Польша)</span>
            <input
              type="text"
              value={cfg.server || ''}
              onChange={(e) => setCfg({ ...cfg, server: e.target.value })}
              placeholder="198.51.100.10"
              className="vt-input w-full px-2.5 py-1.5 font-mono text-[#EDEDED]"
            />
          </label>
        </div>
        <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="text-[10px] text-[#94A3B8]">Белые SNI ({RU_WHITE_SNIS.length}):</span>
            {(bridgeAutoMode ? RU_WHITE_SNIS.slice(0, 8) : RU_WHITE_SNIS).map((sni) => (
              <button
                key={sni}
                type="button"
                onClick={() => setCfg({ ...cfg, bridge_sni: sni })}
                className={`px-2 py-0.5 rounded font-mono text-[10px] border transition-colors ${
                  (cfg.bridge_sni || 'vk.com') === sni
                    ? 'bg-[rgb(var(--valtis-primary-rgb)/0.16)] border-[rgb(var(--valtis-primary-rgb)/0.55)] text-[var(--valtis-primary)]'
                    : 'bg-[#0A0E15]/80 border-white/10 text-[#94A3B8] hover:text-white'
                }`}
              >
                {sni}
              </button>
            ))}
            {bridgeAutoMode && (
              <button
                type="button"
                onClick={() => setBridgeAutoMode(false)}
                className="px-2 py-0.5 rounded font-mono text-[10px] border border-dashed border-white/20 text-[var(--valtis-primary)] hover:bg-white/[0.06]"
              >
                + ещё {RU_WHITE_SNIS.length - 8}
              </button>
            )}
          </div>
          <div className="flex items-center gap-2">
            <span className="text-[11px] text-[#EDEDED]">Скрывать EU IP в экспорте (BridgeOnly)</span>
            <ToggleSwitch
              checked={Boolean(cfg.bridge_only)}
              onChange={(v) => setCfg({ ...cfg, bridge_only: v })}
              ariaLabel="Скрывать EU IP в экспорте"
            />
          </div>
        </div>
      </div>

      {/* 3. Server Endpoint & Cross-Client Export (Auto + Wide Manual for Users & Key Admins) */}
      <div className="vt-panel rounded-xl p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Server className="w-4 h-4 text-[#00FFAA]" />
            <span className="font-semibold text-[#EDEDED]">Параметры сервера и экспорт в Happ / v2rayN / Hiddify</span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <div className="inline-flex rounded-lg bg-[#0B0E13] border border-white/10 p-0.5 text-[10px]">
              <button
                type="button"
                onClick={() => {
                  setServerAutoMode(true)
                  setCfg({
                    ...cfg,
                    xhttp_mode: 'auto',
                    fingerprint: 'chrome',
                    sni_pool: GLOBAL_REALITY_SNIS.slice(0, 6),
                  })
                }}
                className={`px-2 py-0.5 rounded font-medium transition-colors ${
                  serverAutoMode
                    ? 'bg-[rgb(var(--valtis-primary-rgb)/0.2)] text-[var(--valtis-primary)]'
                    : 'text-[#94A3B8] hover:text-white'
                }`}
              >
                Авто
              </button>
              <button
                type="button"
                onClick={() => setServerAutoMode(false)}
                className={`px-2 py-0.5 rounded font-medium transition-colors ${
                  !serverAutoMode
                    ? 'bg-[rgb(var(--valtis-primary-rgb)/0.2)] text-[var(--valtis-primary)]'
                    : 'text-[#94A3B8] hover:text-white'
                }`}
              >
                Ручной (все опции)
              </button>
            </div>
            <Tooltip content="Создать свежую пару X25519 REALITY, UUIDv4, пароль AnyTLS и случайный паддинг">
              <TactileButton
                variant="secondary"
                size="xs"
                onClick={() => void handleGenerateKeys()}
                icon={<KeyRound className="w-3 h-3 text-[#00FFAA]" />}
              >
                <span>Генератор ключей</span>
              </TactileButton>
            </Tooltip>
            <TactileButton
              variant="secondary"
              size="xs"
              onClick={() => void handleAddToServerList()}
              icon={<Plus className="w-3 h-3 text-[#00FFFF]" />}
            >
              <span>Добавить в список серверов</span>
            </TactileButton>
          </div>
        </div>

        {generatedKeys && (
          <div className="p-3 rounded bg-[#0A0A0A] border border-[#00FFAA]/35 space-y-1.5 font-mono text-[10px]">
            <div className="flex items-center justify-between gap-2">
              <span className="text-[#00FFAA] font-semibold">
                Приватный ключ REALITY (только для VPS, клиенту не отправляется):
              </span>
              <button
                type="button"
                onClick={() => void copyTextWithToast(generatedKeys.realityPrivateKey, 'REALITY Private Key')}
                className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-[#00FFAA]/15 text-[#00FFAA]"
              >
                <Copy className="w-3 h-3" /> Копировать Private Key
              </button>
            </div>
            <div className="text-[#EDEDED] break-all select-text">{generatedKeys.realityPrivateKey}</div>
            <div className="text-[#94A3B8]">
              AnyTLS password: <span className="text-[#EDEDED] select-text">{generatedKeys.anytlsPassword}</span>
            </div>
            <div className="text-[#8A8A8A]">Постквантовый ML-KEM-768: {generatedKeys.mlkemCommand}</div>
          </div>
        )}

        <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
          <label className="space-y-1">
            <span className="text-[11px] text-[#8A8A8A]">IP / Домен EU-сервера</span>
            <input
              type="text"
              value={cfg.server}
              onChange={(e) => setCfg({ ...cfg, server: e.target.value })}
              placeholder="198.51.100.10"
              className="w-full px-2.5 py-1.5 rounded bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED]"
            />
          </label>
          <label className="space-y-1">
            <span className="text-[11px] text-[#8A8A8A]">UUID</span>
            <input
              type="text"
              value={cfg.uuid}
              onChange={(e) => setCfg({ ...cfg, uuid: e.target.value })}
              className="w-full px-2.5 py-1.5 rounded bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED]"
            />
          </label>
          <label className="space-y-1">
            <span className="text-[11px] text-[#8A8A8A]">SNI-донор (REALITY)</span>
            <input
              type="text"
              value={cfg.sni || ''}
              onChange={(e) => setCfg({ ...cfg, sni: e.target.value })}
              className="w-full px-2.5 py-1.5 rounded bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED]"
            />
          </label>
          <label className="space-y-1">
            <span className="text-[11px] text-[#8A8A8A]">REALITY Public Key (pbk)</span>
            <input
              type="text"
              value={cfg.public_key || ''}
              onChange={(e) => setCfg({ ...cfg, public_key: e.target.value })}
              placeholder="Публичный ключ X25519"
              className="w-full px-2.5 py-1.5 rounded bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED]"
            />
          </label>
          <label className="space-y-1">
            <span className="text-[11px] text-[#8A8A8A]">CDN домен (Gear 4, опц.)</span>
            <input
              type="text"
              value={cfg.cdn_domain || ''}
              onChange={(e) => setCfg({ ...cfg, cdn_domain: e.target.value })}
              placeholder="cdn.example.com"
              className="w-full px-2.5 py-1.5 rounded bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED]"
            />
          </label>
          <label className="space-y-1">
            <span className="text-[11px] text-[#94A3B8]">RU-мост IP (Gear 5, опц.)</span>
            <input
              type="text"
              value={cfg.bridge_address || ''}
              onChange={(e) => setCfg({ ...cfg, bridge_address: e.target.value })}
              placeholder="IP российского моста"
              className="vt-input w-full px-2.5 py-1.5 font-mono text-[#EDEDED]"
            />
          </label>
        </div>

        {/* Wide Manual Controls & Global REALITY SNI Presets */}
        <div className="space-y-2.5 pt-2 border-t border-white/[0.07]">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="text-[10px] text-[#94A3B8]">REALITY SNI-доноры ({GLOBAL_REALITY_SNIS.length}):</span>
            {(serverAutoMode ? GLOBAL_REALITY_SNIS.slice(0, 6) : GLOBAL_REALITY_SNIS).map((sni) => (
              <button
                key={sni}
                type="button"
                onClick={() => setCfg({ ...cfg, sni })}
                className={`px-2 py-0.5 rounded font-mono text-[10px] border transition-colors ${
                  (cfg.sni || '') === sni
                    ? 'bg-[rgb(var(--valtis-primary-rgb)/0.16)] border-[rgb(var(--valtis-primary-rgb)/0.55)] text-[var(--valtis-primary)]'
                    : 'bg-[#0A0E15]/80 border-white/10 text-[#94A3B8] hover:text-white'
                }`}
              >
                {sni}
              </button>
            ))}
            {serverAutoMode && (
              <button
                type="button"
                onClick={() => setServerAutoMode(false)}
                className="px-2 py-0.5 rounded font-mono text-[10px] border border-dashed border-white/20 text-[var(--valtis-primary)] hover:bg-white/[0.06]"
              >
                + ещё {GLOBAL_REALITY_SNIS.length - 6}
              </button>
            )}
          </div>

          {!serverAutoMode && (
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-2">
              <label className="space-y-1">
                <span className="text-[10px] font-mono text-[#94A3B8]">Порт сервера</span>
                <input
                  type="number"
                  min={1}
                  max={65535}
                  value={cfg.server_port || 443}
                  onChange={(e) => setCfg({ ...cfg, server_port: Number(e.target.value) || 443 })}
                  className="vt-input w-full px-2.5 py-1.5 font-mono text-[#EDEDED]"
                />
              </label>
              <label className="space-y-1">
                <span className="text-[10px] font-mono text-[#94A3B8]">uTLS отпечаток</span>
                <select
                  value={cfg.fingerprint || 'chrome'}
                  onChange={(e) => setCfg({ ...cfg, fingerprint: e.target.value })}
                  className="vt-input w-full px-2 py-1.5 font-mono text-[#EDEDED] bg-[#0B0E13]"
                >
                  <option value="chrome">Chrome (рекомендуется)</option>
                  <option value="firefox">Firefox</option>
                  <option value="safari">Safari</option>
                  <option value="edge">Edge</option>
                  <option value="ios">iOS</option>
                  <option value="android">Android</option>
                  <option value="randomized">Randomized</option>
                </select>
              </label>
              <label className="space-y-1">
                <span className="text-[10px] font-mono text-[#94A3B8]">Режим XHTTP</span>
                <select
                  value={cfg.xhttp_mode || 'auto'}
                  onChange={(e) => setCfg({ ...cfg, xhttp_mode: e.target.value })}
                  className="vt-input w-full px-2 py-1.5 font-mono text-[#EDEDED] bg-[#0B0E13]"
                >
                  <option value="auto">Auto (адаптивный)</option>
                  <option value="packet-up">packet-up (анти-16КБ)</option>
                  <option value="stream-up">stream-up (высокая скорость)</option>
                  <option value="stream-one">stream-one (один H2-поток)</option>
                </select>
              </label>
              <label className="space-y-1">
                <span className="text-[10px] font-mono text-[#94A3B8]">XHTTP Path</span>
                <input
                  type="text"
                  value={cfg.xhttp_path || '/static/js/app'}
                  onChange={(e) => setCfg({ ...cfg, xhttp_path: e.target.value })}
                  placeholder="/api/v2/assets"
                  className="vt-input w-full px-2.5 py-1.5 font-mono text-[#EDEDED]"
                />
              </label>
            </div>
          )}
        </div>

        {bundle && (
          <div className="space-y-2 pt-2 border-t border-[#262626]">
            <div className="text-[11px] font-medium text-[#EDEDED]">Готовые ключи с одного сервера</div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
              {[
                { label: 'VALTIS-Aegis (все 5 передач)', uri: bundle.valtisUri },
                { label: 'Happ / v2rayN / V2RayTun (XHTTP Anti-16KB)', uri: bundle.xhttpRealityUri },
                { label: 'Универсальный (Vision REALITY, все клиенты)', uri: bundle.visionRealityUri },
                { label: 'Hiddify / Nekobox / Mihomo (AnyTLS)', uri: bundle.anytlsUri },
                ...(bundle.cdnUri ? [{ label: 'CDN XHTTP (все клиенты)', uri: bundle.cdnUri }] : []),
                ...(bundle.bridgeUri ? [{ label: 'RU-мост белые списки (все клиенты)', uri: bundle.bridgeUri }] : []),
              ].map((item) => (
                <button
                  key={item.label}
                  type="button"
                  onClick={() => void copyTextWithToast(item.uri, item.label)}
                  className="flex items-center justify-between gap-2 px-3 py-2 rounded bg-[#0A0A0A] border border-[#262626] hover:border-[#00FFFF]/40 text-left"
                >
                  <div className="min-w-0">
                    <div className="text-[11px] font-medium text-[#EDEDED] truncate">{item.label}</div>
                    <div className="text-[10px] font-mono text-[#64748B] truncate">{item.uri}</div>
                  </div>
                  <Copy className="w-3.5 h-3.5 text-[#00FFFF] shrink-0" />
                </button>
              ))}
            </div>

            {/* Honest Compatibility Table */}
            <div className="pt-2 space-y-1.5">
              <div className="text-[11px] font-medium text-[#EDEDED]">Честная таблица совместимости</div>
              <div className="rounded border border-[#262626] divide-y divide-[#262626] bg-[#0A0A0A]">
                {(bundle.compatMatrix || []).map((row) => (
                  <div key={row.client} className="px-3 py-2 flex flex-wrap items-center justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="font-medium text-[#EDEDED]">{row.client}</span>
                        <span className="text-[10px] font-mono text-[#64748B]">{row.engine}</span>
                        {row.nativeAdaptive && (
                          <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-[#00FFAA]/10 text-[10px] text-[#00FFAA]">
                            <Check className="w-2.5 h-2.5" /> авто-волны
                          </span>
                        )}
                      </div>
                      <div className="text-[10px] text-[#8A8A8A] mt-0.5">{row.notes}</div>
                    </div>
                    <div className="text-[10px] font-mono text-[#00FFFF]">{row.supportedGears.length}/5 передач</div>
                  </div>
                ))}
              </div>
            </div>

            {/* Ready VPS Server Configs */}
            <div className="flex flex-wrap items-center gap-2 pt-1">
              <button
                type="button"
                onClick={() => setShowServerJson(showServerJson === 'xray' ? 'none' : 'xray')}
                className="px-2.5 py-1 rounded bg-[#1E1E1E] border border-[#262626] text-[11px] text-[#EDEDED]"
              >
                {showServerJson === 'xray' ? 'Скрыть Xray-сервер JSON' : 'Показать Xray-сервер JSON'}
              </button>
              <button
                type="button"
                onClick={() => setShowServerJson(showServerJson === 'singbox' ? 'none' : 'singbox')}
                className="px-2.5 py-1 rounded bg-[#1E1E1E] border border-[#262626] text-[11px] text-[#EDEDED]"
              >
                {showServerJson === 'singbox' ? 'Скрыть sing-box сервер JSON' : 'Показать sing-box сервер JSON'}
              </button>
              <button
                type="button"
                onClick={() => setShowServerJson(showServerJson === 'nginx443' ? 'none' : 'nginx443')}
                className="px-2.5 py-1 rounded bg-[#1E1E1E] border border-[#262626] text-[11px] text-[#00FFAA]"
              >
                {showServerJson === 'nginx443' ? 'Скрыть Nginx :443 SNI-мультиплексор' : 'Один порт 443 (Nginx SNI-мультиплексор)'}
              </button>
            </div>
            {showServerJson !== 'none' && (
              <div className="space-y-1.5">
                <div className="flex justify-end">
                  <button
                    type="button"
                    onClick={() =>
                      void copyTextWithToast(
                        showServerJson === 'xray'
                          ? bundle.xrayServerJson
                          : showServerJson === 'singbox'
                            ? bundle.singBoxServerJson
                            : bundle.nginx443MuxConf,
                        showServerJson === 'xray'
                          ? 'Xray server JSON'
                          : showServerJson === 'singbox'
                            ? 'sing-box server JSON'
                            : 'Nginx 443 SNI mux config',
                      )
                    }
                    className="inline-flex items-center gap-1 px-2 py-1 rounded bg-[#00FFFF]/15 text-[#00FFFF] text-[11px]"
                  >
                    <Copy className="w-3 h-3" /> Копировать конфиг
                  </button>
                </div>
                <pre className="p-3 rounded bg-[#0A0A0A] border border-[#262626] font-mono text-[10px] text-[#EDEDED] max-h-56 overflow-y-auto whitespace-pre select-text">
                  {showServerJson === 'xray'
                    ? bundle.xrayServerJson
                    : showServerJson === 'singbox'
                      ? bundle.singBoxServerJson
                      : bundle.nginx443MuxConf}
                </pre>
              </div>
            )}
          </div>
        )}
      </div>

      {statusMsg && (
        <div className="px-3 py-2 rounded-md bg-[#141414] border border-[#262626] font-mono text-[11px] text-[#00FFAA]">
          {statusMsg}
        </div>
      )}
    </div>
  )
}
