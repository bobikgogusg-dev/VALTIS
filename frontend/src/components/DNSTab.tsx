import React, { useCallback, useEffect, useState } from 'react'
import { Globe, Lock, Save, ShieldCheck } from 'lucide-react'
import { GetDNSConfig, UpdateDNSConfig } from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { Config as DNSConfig } from '../../wailsjs/valtis-next/backend/dnsconfig/models'
import { DoHPreset, Mode as DNSMode } from '../../wailsjs/valtis-next/backend/dnsconfig/models'

const DNS_MODES = [
  { id: DNSMode.ModeDefault, label: 'Default (OS)', desc: 'Системный DNS без перехвата' },
  { id: DNSMode.ModeDoH, label: 'DoH (HTTPS)', desc: 'Шифрованный DNS-over-HTTPS через туннель' },
  { id: DNSMode.ModeFakeDNS, label: 'FakeDNS', desc: 'Быстрый fakeip для TUN без поломки Split Tunneling' },
  { id: DNSMode.ModeCustom, label: 'Custom', desc: 'Свой DoH / DoT / UDP DNS-сервер' },
]

export const DNSTab: React.FC = () => {
  const [cfg, setCfg] = useState<DNSConfig | null>(null)
  const [msg, setMsg] = useState('')
  const [msgErr, setMsgErr] = useState(false)
  const [loadErr, setLoadErr] = useState('')
  const [saving, setSaving] = useState(false)

  const load = useCallback(async () => {
    setLoadErr('')
    try {
      setCfg(await GetDNSConfig())
    } catch (e: unknown) {
      setLoadErr(e instanceof Error ? e.message : String(e))
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const handleSave = async () => {
    if (!cfg || saving) return
    const needsCustom = cfg.mode === DNSMode.ModeCustom || (cfg.mode !== DNSMode.ModeDefault && cfg.dohPreset === DoHPreset.DoHCustom)
    if (needsCustom && !(cfg.customUrl || '').trim()) {
      setMsgErr(true)
      setMsg('Укажите адрес Custom DNS (например https://1.1.1.1/dns-query или 9.9.9.9).')
      return
    }
    setSaving(true)
    setMsg('')
    setMsgErr(false)
    try {
      const updated = await UpdateDNSConfig(cfg)
      setCfg(updated)
      setMsg('Настройки DNS и AdBlock sinkhole применены (Hot Reload).')
    } catch (e: unknown) {
      setMsgErr(true)
      setMsg(e instanceof Error ? e.message : String(e))
    } finally {
      setSaving(false)
    }
  }

  if (!cfg) {
    if (loadErr) {
      return (
        <div className="vt-panel rounded-xl p-4 space-y-2 text-xs">
          <div className="text-rose-300 font-mono">Не удалось загрузить DNS-настройки: {loadErr}</div>
          <button type="button" onClick={() => void load()} className="vt-btn vt-btn-secondary px-3 py-1.5">
            Повторить
          </button>
        </div>
      )
    }
    return <div className="py-6 text-xs text-[#94A3B8]">Загрузка настроек DNS...</div>
  }

  return (
    <div className="space-y-4 text-xs">
      <section className="vt-panel rounded-xl p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm font-semibold text-valtis-cyan">
            <Globe className="w-4 h-4" />
            <span>Конфигурация DNS и блокировка рекламы</span>
            {cfg.locked && (
              <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-amber-500/15 border border-amber-400/35 text-amber-200 text-[10px] font-mono">
                <Lock className="w-3 h-3" /> Provider locked
              </span>
            )}
          </div>
          <button
            type="button"
            disabled={cfg.locked || saving}
            onClick={() => void handleSave()}
            className="vt-btn vt-btn-primary px-3.5 py-1.5"
          >
            <Save className="w-3.5 h-3.5" />
            <span>{saving ? 'Сохранение...' : 'Сохранить'}</span>
          </button>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-2">
          {DNS_MODES.map((m) => (
            <button
              key={m.id}
              type="button"
              disabled={cfg.locked}
              onClick={() => setCfg({ ...cfg, mode: m.id })}
              className={`text-left p-3 rounded-xl border transition-all disabled:opacity-40 ${
                cfg.mode === m.id
                  ? 'bg-valtis-cyan/15 border-valtis-cyan/50 text-white'
                  : 'bg-black/45 border-white/10 hover:border-valtis-cyan/30 text-slate-300'
              }`}
            >
              <div className="font-semibold text-white">{m.label}</div>
              <div className="text-[10px] text-slate-400 mt-0.5">{m.desc}</div>
            </button>
          ))}
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 gap-2">
          <label className="space-y-1">
            <span className="text-slate-400">DoH Провайдер</span>
            <select
              disabled={cfg.locked || cfg.mode === DNSMode.ModeDefault}
              value={cfg.dohPreset}
              onChange={(e) => setCfg({ ...cfg, dohPreset: e.target.value as DoHPreset })}
              className="w-full p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 text-white disabled:opacity-40"
            >
              <option value={DoHPreset.DoHCloudflare}>Cloudflare (1.1.1.1)</option>
              <option value={DoHPreset.DoHGoogle}>Google (8.8.8.8)</option>
              <option value={DoHPreset.DoHQuad9}>Quad9 (9.9.9.9)</option>
              <option value={DoHPreset.DoHCustom}>Custom URL</option>
            </select>
          </label>

          <label className="space-y-1">
            <span className="text-slate-400">Custom DNS URL / IP</span>
            <input
              disabled={cfg.locked || (cfg.mode !== DNSMode.ModeCustom && cfg.dohPreset !== DoHPreset.DoHCustom)}
              value={cfg.customUrl}
              onChange={(e) => setCfg({ ...cfg, customUrl: e.target.value })}
              placeholder="https://1.1.1.1/dns-query или 9.9.9.9"
              className="w-full p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 font-mono text-white disabled:opacity-40"
            />
          </label>

          <label className="space-y-1">
            <span className="text-slate-400">Локальный DNS для РФ-доменов</span>
            <input
              disabled={cfg.locked}
              value={cfg.localDirectDns}
              onChange={(e) => setCfg({ ...cfg, localDirectDns: e.target.value })}
              placeholder="77.88.8.8"
              className="w-full p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 font-mono text-white disabled:opacity-40"
            />
          </label>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-2">
          <label className="flex items-center justify-between gap-2 px-3 py-2.5 rounded-xl bg-black/45 border border-white/10 cursor-pointer">
            <div>
              <div className="flex items-center gap-1.5 text-white font-medium">
                <ShieldCheck className="w-3.5 h-3.5 text-valtis-mint" />
                <span>Блокировать рекламу через DNS (Sinkhole)</span>
              </div>
              <div className="text-[10px] text-slate-400">Отсекает doubleclick, googlesyndication, mc.yandex, adfox на уровне DNS</div>
            </div>
            <input
              type="checkbox"
              disabled={cfg.locked}
              checked={cfg.blockAds}
              onChange={(e) => setCfg({ ...cfg, blockAds: e.target.checked })}
              className="accent-valtis-mint w-4 h-4"
            />
          </label>

          <label className="flex items-center justify-between gap-2 px-3 py-2.5 rounded-xl bg-black/45 border border-white/10 cursor-pointer">
            <div>
              <div className="text-white font-medium">РФ-домены через локальный DNS</div>
              <div className="text-[10px] text-slate-400">Банки и Госуслуги резолвятся локально, остальное через туннель</div>
            </div>
            <input
              type="checkbox"
              disabled={cfg.locked}
              checked={cfg.ruDirectDns}
              onChange={(e) => setCfg({ ...cfg, ruDirectDns: e.target.checked })}
              className="accent-valtis-cyan w-4 h-4"
            />
          </label>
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
    </div>
  )
}
