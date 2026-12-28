import React, { useCallback, useEffect, useMemo, useState } from 'react'
import { ArrowDown, ArrowUp, Pause, Play, Radio, Search, Trash2, X } from 'lucide-react'
import {
  CloseActiveConnection,
  CloseAllActiveConnections,
  GetTrafficSnapshot,
  QuickAddRoutingRule,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { ActiveConnection, TrafficSnapshot } from '../../wailsjs/valtis-next/backend/core/models'
import { pushToast } from '../stores/useToastStore'
import { TactileButton } from './ui/Controls'
import { Tooltip } from './ui/Tooltip'

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let v = bytes
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v >= 100 || i === 0 ? v.toFixed(0) : v.toFixed(1)} ${units[i]}`
}

function formatRate(bps: number): string {
  return `${formatBytes(bps)}/s`
}

export const ConnectionsTab: React.FC = () => {
  const [snap, setSnap] = useState<TrafficSnapshot | null>(null)
  const [paused, setPaused] = useState(false)
  const [query, setQuery] = useState('')
  const [outboundFilter, setOutboundFilter] = useState<'all' | 'proxy' | 'direct' | 'block'>('all')

  const poll = useCallback(async () => {
    try {
      const next = await GetTrafficSnapshot()
      setSnap(next)
    } catch {
      // Ignore outside Wails runtime
    }
  }, [])

  useEffect(() => {
    void poll()
    if (paused) return
    const timer = window.setInterval(() => {
      void poll()
    }, 1500)
    return () => window.clearInterval(timer)
  }, [poll, paused])

  const filtered = useMemo(() => {
    const list = snap?.connections || []
    const q = query.trim().toLowerCase()
    return list.filter((c) => {
      const ob = (c.outbound || '').toLowerCase()
      if (outboundFilter === 'proxy' && (ob === 'direct' || ob === 'block' || ob === 'reject' || ob === 'dns-out')) return false
      if (outboundFilter === 'direct' && ob !== 'direct') return false
      if (outboundFilter === 'block' && ob !== 'block' && ob !== 'reject') return false
      if (!q) return true
      return (
        c.host.toLowerCase().includes(q) ||
        c.destIp.toLowerCase().includes(q) ||
        c.process.toLowerCase().includes(q) ||
        c.rule.toLowerCase().includes(q)
      )
    })
  }, [snap?.connections, query, outboundFilter])

  const handleCloseOne = async (id: string) => {
    try {
      await CloseActiveConnection(id)
      void poll()
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось закрыть соединение' })
    }
  }

  const handleCloseAll = async () => {
    try {
      await CloseAllActiveConnections()
      pushToast({ kind: 'info', message: 'Все активные соединения закрыты' })
      void poll()
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось закрыть соединения' })
    }
  }

  const handleQuickRule = async (c: ActiveConnection, action: 'direct' | 'proxy' | 'block') => {
    const rawHost = (c.host || c.destIp || '').trim()
    const isIPv4 = /^\d{1,3}(?:\.\d{1,3}){3}$/.test(rawHost)
    const isIPv6 = rawHost.includes(':') && !rawHost.includes(' ')
    const isProc = Boolean(c.process && !rawHost)
    const ruleType = isProc ? 'process' : isIPv4 || isIPv6 ? 'ip_cidr' : 'domain'
    const target = isProc ? c.process : isIPv4 ? `${rawHost}/32` : isIPv6 && !rawHost.includes('/') ? `${rawHost}/128` : rawHost
    if (!target) {
      pushToast({ kind: 'warn', message: 'Не удалось определить адрес для правила' })
      return
    }
    try {
      await QuickAddRoutingRule(ruleType, target, action)
      pushToast({ kind: 'success', message: `Правило добавлено: ${target} -> ${action.toUpperCase()}` })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
    }
  }

  return (
    <div className="space-y-5 text-xs">
      {/* Header */}
      <div className="flex items-center justify-between gap-3 pb-3 border-b border-white/[0.08]">
        <div>
          <h2 className="text-sm font-semibold text-[#F8FAFC]">Активные соединения и трафик</h2>
          <p className="text-[#94A3B8] mt-0.5">
            Живой монитор потоков sing-box: скорость, процессы, правила и 1-клик добавление исключений.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <TactileButton
            variant="secondary"
            size="sm"
            onClick={() => setPaused((v) => !v)}
            icon={paused ? <Play className="w-3.5 h-3.5" /> : <Pause className="w-3.5 h-3.5" />}
          >
            <span>{paused ? 'Продолжить' : 'Пауза'}</span>
          </TactileButton>
          <TactileButton
            variant="secondary"
            size="sm"
            onClick={() => void handleCloseAll()}
            icon={<Trash2 className="w-3.5 h-3.5 text-[#F87171]" />}
          >
            <span>Закрыть все</span>
          </TactileButton>
        </div>
      </div>

      {/* Live Throughput KPI Strip */}
      <div className="grid grid-cols-2 md:grid-cols-4 gap-2.5">
        <div className="rounded-lg border border-white/[0.08] bg-[#11151C] px-3.5 py-2.5">
          <div className="text-[10px] font-mono uppercase text-[#64748B] flex items-center gap-1">
            <ArrowDown className="w-3 h-3 text-[#34D399]" />
            <span>Загрузка</span>
          </div>
          <div className="text-sm font-mono font-semibold text-[#34D399] mt-1 tabular-nums">
            {formatRate(snap?.downBps || 0)}
          </div>
        </div>
        <div className="rounded-lg border border-white/[0.08] bg-[#11151C] px-3.5 py-2.5">
          <div className="text-[10px] font-mono uppercase text-[#64748B] flex items-center gap-1">
            <ArrowUp className="w-3 h-3 text-valtis-cyan" />
            <span>Отдача</span>
          </div>
          <div className="text-sm font-mono font-semibold text-valtis-cyan mt-1 tabular-nums">
            {formatRate(snap?.upBps || 0)}
          </div>
        </div>
        <div className="rounded-lg border border-white/[0.08] bg-[#11151C] px-3.5 py-2.5">
          <div className="text-[10px] font-mono uppercase text-[#64748B]">Сессия (↓ / ↑)</div>
          <div className="text-xs font-mono font-semibold text-[#E2E8F0] mt-1.5 tabular-nums">
            {formatBytes(snap?.totalDownBytes || 0)} / {formatBytes(snap?.totalUpBytes || 0)}
          </div>
        </div>
        <div className="rounded-lg border border-white/[0.08] bg-[#11151C] px-3.5 py-2.5">
          <div className="text-[10px] font-mono uppercase text-[#64748B] flex items-center gap-1">
            <Radio className="w-3 h-3 text-valtis-cyan" />
            <span>Соединений</span>
          </div>
          <div className="text-sm font-mono font-semibold text-[#F8FAFC] mt-1 tabular-nums">
            {snap?.activeCount || 0}
          </div>
        </div>
      </div>

      {/* Search & Outbound Filters */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="relative flex-1 min-w-[200px]">
          <Search className="w-3.5 h-3.5 text-[#64748B] absolute left-2.5 top-1/2 -translate-y-1/2" />
          <input
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Поиск по домену, IP, процессу или правилу..."
            className="w-full pl-8 pr-3 py-1.5 rounded-lg bg-[#0D1016] border border-white/10 text-xs text-[#F1F5F9] placeholder-[#64748B] focus:outline-none focus:border-valtis-cyan/50"
          />
        </div>
        <div className="flex items-center gap-1">
          {(['all', 'proxy', 'direct', 'block'] as const).map((f) => (
            <button
              key={f}
              type="button"
              onClick={() => setOutboundFilter(f)}
              className={`px-2.5 py-1.5 rounded-md font-mono text-[11px] border transition-colors ${
                outboundFilter === f
                  ? 'bg-valtis-cyan/15 border-valtis-cyan/40 text-valtis-cyan'
                  : 'bg-[#11151C] border-white/[0.08] text-[#94A3B8] hover:text-[#F8FAFC]'
              }`}
            >
              {f === 'all' ? 'Все' : f.toUpperCase()}
            </button>
          ))}
        </div>
      </div>

      {/* Active Connections Table */}
      <div className="rounded-xl border border-white/[0.08] bg-[#0D1016] overflow-hidden">
        <div className="grid grid-cols-[1.6fr_0.9fr_0.75fr_0.8fr_auto] gap-2 px-3 py-2 border-b border-white/[0.06] text-[10px] font-mono uppercase text-[#64748B]">
          <span>Хост / Процесс</span>
          <span>Правило</span>
          <span>Канал</span>
          <span className="text-right">Трафик ↓ / ↑</span>
          <span className="text-right">Действия</span>
        </div>

        {filtered.length === 0 ? (
          <div className="px-4 py-10 text-center text-[#64748B] font-mono text-[11px]">
            Нет активных соединений. Подключитесь к серверу и откройте любой сайт или приложение.
          </div>
        ) : (
          <div className="divide-y divide-white/[0.05] max-h-[420px] overflow-y-auto">
            {filtered.map((c) => {
              const obLow = (c.outbound || '').toLowerCase()
              const badgeCls =
                obLow === 'direct'
                  ? 'bg-[#10B981]/15 text-[#34D399] border-[#10B981]/30'
                  : obLow === 'block' || obLow === 'reject'
                    ? 'bg-[#EF4444]/15 text-[#F87171] border-[#EF4444]/30'
                    : 'bg-valtis-cyan/15 text-valtis-cyan border-valtis-cyan/30'
              return (
                <div
                  key={c.id}
                  className="grid grid-cols-[1.6fr_0.9fr_0.75fr_0.8fr_auto] gap-2 px-3 py-2 items-center hover:bg-white/[0.02]"
                >
                  <div className="min-w-0">
                    <div className="font-mono text-[#F1F5F9] truncate">
                      {c.host}
                      {c.destPort > 0 ? `:${c.destPort}` : ''}
                    </div>
                    <div className="text-[10px] font-mono text-[#64748B] truncate">
                      {c.network}
                      {c.process ? ` · ${c.process}` : ''}
                      {c.destIp && c.destIp !== c.host ? ` · ${c.destIp}` : ''}
                    </div>
                  </div>

                  <div className="font-mono text-[11px] text-[#94A3B8] truncate">{c.rule || 'final'}</div>

                  <div>
                    <span className={`inline-block px-1.5 py-0.5 rounded border text-[10px] font-mono uppercase ${badgeCls}`}>
                      {c.outbound || 'proxy'}
                    </span>
                  </div>

                  <div className="text-right font-mono text-[11px] text-[#CBD5E1] tabular-nums">
                    {formatBytes(c.downloadBytes)} / {formatBytes(c.uploadBytes)}
                  </div>

                  <div className="flex items-center justify-end gap-1">
                    <Tooltip content={`Отправить ${c.host} напрямую (Direct)`} side="left">
                      <button
                        type="button"
                        onClick={() => void handleQuickRule(c, 'direct')}
                        className="px-1.5 py-0.5 rounded bg-[#141922] border border-white/10 text-[10px] font-mono text-[#34D399] hover:border-[#34D399]/50"
                      >
                        Direct
                      </button>
                    </Tooltip>
                    <Tooltip content={`Отправить ${c.host} через VPN (Proxy)`} side="left">
                      <button
                        type="button"
                        onClick={() => void handleQuickRule(c, 'proxy')}
                        className="px-1.5 py-0.5 rounded bg-[#141922] border border-white/10 text-[10px] font-mono text-valtis-cyan hover:border-valtis-cyan/50"
                      >
                        VPN
                      </button>
                    </Tooltip>
                    <Tooltip content="Разорвать соединение" side="left">
                      <button
                        type="button"
                        aria-label="Закрыть соединение"
                        onClick={() => void handleCloseOne(c.id)}
                        className="p-1 rounded bg-[#141922] border border-white/10 text-[#94A3B8] hover:text-[#F87171] hover:border-[#F87171]/40"
                      >
                        <X className="w-3 h-3" />
                      </button>
                    </Tooltip>
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}
