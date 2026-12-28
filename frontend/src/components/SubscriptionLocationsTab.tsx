import React, { useCallback, useEffect, useMemo, useState } from 'react'
import { CheckCircle2, Clock, Database, HelpCircle, KeyRound, RefreshCw, RotateCcw, Server, ShieldAlert, Trash2 } from 'lucide-react'
import {
  GetKeyAndLocationSummary,
  RefreshSubscriptions,
  RestoreDeletedLocations,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { KeyAndLocationSummary } from '../../wailsjs/valtis-next/backend/core/models'
import { useServersStore } from '../stores/useServersStore'
import { useSettingsStore } from '../stores/useSettingsStore'
import { stripFlagEmojis } from './ServerIcon'
import { Tooltip } from './ui/Tooltip'

function formatBytesGB(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 Б'
  const gb = bytes / (1024 * 1024 * 1024)
  if (gb >= 1) return `${gb.toFixed(2)} ГБ`
  const mb = bytes / (1024 * 1024)
  if (mb >= 1) return `${mb.toFixed(1)} МБ`
  return `${(bytes / 1024).toFixed(0)} КБ`
}

export const SubscriptionLocationsTab: React.FC = () => {
  const [summary, setSummary] = useState<KeyAndLocationSummary | null>(null)
  const [statusFilter, setStatusFilter] = useState<'all' | 'alive' | 'inconclusive' | 'dead' | 'unknown'>('all')
  const [busyRefresh, setBusyRefresh] = useState(false)
  const [busyRestoreId, setBusyRestoreId] = useState('')
  const [repingId, setRepingId] = useState('')
  const [notice, setNotice] = useState('')
  const syncServers = useServersStore((s) => s.sync)
  const startQuickPingForProfile = useServersStore((s) => s.startQuickPingForProfile)
  const hideServerIPs = useSettingsStore((s) => s.settings?.hideServerIps !== false)

  const load = useCallback(async () => {
    try {
      const data = await GetKeyAndLocationSummary()
      setSummary(data)
    } catch (e: unknown) {
      setNotice(e instanceof Error ? e.message : String(e))
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const handleRefresh = async () => {
    setBusyRefresh(true)
    setNotice('')
    try {
      await RefreshSubscriptions()
      await syncServers()
      await load()
      setNotice('Подписка и список локаций обновлены.')
    } catch (e: unknown) {
      setNotice(e instanceof Error ? e.message : String(e))
    } finally {
      setBusyRefresh(false)
    }
  }

  const handleRestore = async (id: string) => {
    setBusyRestoreId(id)
    setNotice('')
    try {
      await RestoreDeletedLocations([id])
      await syncServers()
      await load()
      setNotice('Локация восстановлена из архива.')
    } catch (e: unknown) {
      setNotice(e instanceof Error ? e.message : String(e))
    } finally {
      setBusyRestoreId('')
    }
  }

  const handleRepingOne = async (id: string) => {
    setRepingId(id)
    try {
      await startQuickPingForProfile(id, true)
      await load()
    } finally {
      setRepingId('')
    }
  }

  const filteredLocations = useMemo(() => {
    const list = summary?.locations || []
    if (statusFilter === 'all') return list
    return list.filter((loc) => loc.status === statusFilter)
  }, [summary, statusFilter])

  const keys = summary?.keys || []
  const deleted = summary?.deletedArchive || []

  return (
    <div className="space-y-4 text-xs">
      {/* Header & Refresh */}
      <div className="vt-panel rounded-xl p-4 flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2 text-sm font-semibold text-valtis-cyan">
            <KeyRound className="w-4 h-4" />
            <span>Информация о ключе и локациях</span>
          </div>
          <p className="text-slate-400 mt-0.5">
            Срок действия подписки, квота трафика, живые и недоступные узлы, восстановление удалённых локаций (кэш 7 дней).
          </p>
        </div>

        <button
          type="button"
          disabled={busyRefresh}
          onClick={() => void handleRefresh()}
          className="vt-btn vt-btn-primary px-3.5 py-2"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${busyRefresh ? 'animate-spin' : ''}`} />
          <span>{busyRefresh ? 'Обновление...' : 'Обновить подписку'}</span>
        </button>
      </div>

      {notice && (
        <div className="px-3 py-2 rounded-xl bg-valtis-cyan/10 border border-valtis-cyan/30 text-valtis-cyan font-mono text-[11px]">
          {notice}
        </div>
      )}

      {/* Subscription Keys Info */}
      <section className="vt-panel rounded-xl p-4 space-y-3">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2 text-sm font-semibold text-white">
            <Database className="w-4 h-4 text-valtis-mint" />
            <span>Активные ключи / подписки ({keys.length})</span>
          </div>
          {summary?.hwid && (
            <span className="font-mono text-[10px] text-slate-400">
              HWID: {summary.hwid.slice(0, 14)}... · {summary.deviceLabel}
            </span>
          )}
        </div>

        {keys.length === 0 ? (
          <div className="p-4 rounded-xl bg-black/40 border border-white/10 text-slate-400">
            Подписки по URL ещё не добавлены (используются прямые ключи). Вставьте ссылку подписки на главном экране, чтобы видеть срок действия и квоту трафика.
          </div>
        ) : (
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-3">
            {keys.map((k) => (
              <div
                key={k.id}
                className="p-3.5 rounded-xl bg-black/50 border border-valtis-cyan/20 space-y-2.5"
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="font-semibold text-white truncate">{stripFlagEmojis(k.name)}</div>
                    <div className="font-mono text-[10px] text-slate-400 truncate">{k.host}</div>
                  </div>
                  <span
                    className={`shrink-0 px-2 py-0.5 rounded-lg font-mono text-[10px] font-semibold ${
                      k.isExpired
                        ? 'bg-red-500/20 text-red-300 border border-red-400/40'
                        : 'bg-valtis-mint/15 text-valtis-mint border border-valtis-mint/30'
                    }`}
                  >
                    {k.isExpired
                      ? 'Истекла'
                      : k.daysRemaining >= 0
                        ? `до ${k.expireDate} (${k.daysRemaining} дн.)`
                        : 'Без срока'}
                  </span>
                </div>

                {k.totalBytes > 0 && (
                  <div className="space-y-1">
                    <div className="flex justify-between text-[11px] text-slate-300 font-mono">
                      <span>Трафик: {formatBytesGB(k.usedBytes)} / {formatBytesGB(k.totalBytes)}</span>
                      <span>{k.usedPercent.toFixed(1)}%</span>
                    </div>
                    <div className="w-full h-1.5 rounded-full bg-white/10 overflow-hidden">
                      {k.usedBytes > 0 && (
                        <div
                          className={`h-full rounded-full ${k.usedPercent > 85 ? 'bg-[#F59E0B]' : 'bg-[#00FFFF]'}`}
                          style={{ width: `${Math.min(100, Math.max(1.5, k.usedPercent))}%` }}
                        />
                      )}
                    </div>
                  </div>
                )}

                <div className="flex items-center justify-between text-[11px] text-slate-400 pt-1 border-t border-white/10">
                  <span className="flex items-center gap-1">
                    <Server className="w-3 h-3 text-valtis-cyan" />
                    Локаций: <strong className="text-white">{k.serverCount}</strong>
                  </span>
                  <span className="flex items-center gap-1">
                    <Clock className="w-3 h-3" />
                    Обновлено: {k.updatedAgoText}
                  </span>
                </div>
              </div>
            ))}
          </div>
        )}
      </section>

      {/* Location Health KPIs & Table */}
      <section className="vt-panel rounded-xl p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="text-sm font-semibold text-white">Статус локаций</div>
          <div className="flex flex-wrap gap-1.5">
            {(
              [
                { id: 'all', label: `Все (${summary?.totalLocations ?? 0})` },
                { id: 'alive', label: `Работают (${summary?.aliveLocations ?? 0})` },
                { id: 'inconclusive', label: `Таймаут / ? (${summary?.inconclusiveLocations ?? 0})` },
                { id: 'dead', label: `Недоступны (${summary?.deadLocations ?? 0})` },
                { id: 'unknown', label: `Не проверены (${summary?.unknownLocations ?? 0})` },
              ] as const
            ).map((f) => (
              <button
                key={f.id}
                type="button"
                onClick={() => setStatusFilter(f.id)}
                className={`px-2.5 py-1 rounded-lg font-medium border transition-colors ${
                  statusFilter === f.id
                    ? 'bg-valtis-cyan/20 text-valtis-cyan border-valtis-cyan/40'
                    : 'bg-white/5 text-slate-400 border-white/10 hover:text-white'
                }`}
              >
                {f.label}
              </button>
            ))}
          </div>
        </div>

        <div className="max-h-72 overflow-y-auto space-y-1.5 pr-1">
          {filteredLocations.length === 0 ? (
            <div className="p-3 rounded-xl bg-black/40 text-slate-400 text-center">
              Нет локаций в выбранной категории.
            </div>
          ) : (
            filteredLocations.map((loc) => (
              <div
                key={loc.id}
                className="flex items-center justify-between gap-3 px-3 py-2 rounded-xl bg-black/45 border border-white/10"
              >
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span
                      className={`inline-block w-2 h-2 rounded-full shrink-0 ${
                        loc.status === 'alive'
                          ? 'bg-valtis-mint'
                          : loc.status === 'inconclusive'
                            ? 'bg-amber-400'
                            : loc.status === 'dead'
                              ? 'bg-red-400'
                              : 'bg-slate-500'
                      }`}
                    />
                    <span className="font-medium text-white truncate">{stripFlagEmojis(loc.name)}</span>
                    {loc.group && (
                      <span className="px-1.5 py-0.5 rounded bg-white/10 text-[10px] text-slate-300">
                        {loc.group}
                      </span>
                    )}
                    {(loc.tags || []).map((tag) => (
                      <span
                        key={tag}
                        className="px-1.5 py-0.5 rounded bg-valtis-cyan/15 text-[10px] text-valtis-cyan"
                      >
                        {tag}
                      </span>
                    ))}
                  </div>
                  <div className="flex items-center gap-2 mt-0.5 font-mono text-[10px] text-slate-400 flex-wrap">
                    <span className="text-valtis-cyan/90 uppercase">{loc.protocol}</span>
                    <span>
                      {hideServerIPs && loc.address && !loc.address.includes('скрыт') ? 'IP скрыт' : loc.address || 'IP скрыт'}
                    </span>
                    {loc.lastWorkedText && (
                      <span className="text-valtis-mint/80">· {loc.lastWorkedText}</span>
                    )}
                    {loc.statusReason && loc.status !== 'alive' && (
                      <span className={loc.status === 'dead' ? 'text-red-300/90' : 'text-amber-300/90'}>
                        · {loc.statusReason}
                      </span>
                    )}
                  </div>
                </div>

                <div className="shrink-0 text-right font-mono text-[11px] flex items-center gap-2">
                  <div>
                    <div
                      className={
                        loc.status === 'alive'
                          ? 'text-valtis-mint flex items-center gap-1 justify-end'
                          : loc.status === 'inconclusive'
                            ? 'text-amber-300 flex items-center gap-1 justify-end'
                            : loc.status === 'dead'
                              ? 'text-red-400 flex items-center gap-1 justify-end'
                              : 'text-slate-400'
                      }
                    >
                      {loc.status === 'alive' && <CheckCircle2 className="w-3 h-3" />}
                      {loc.status === 'inconclusive' && <HelpCircle className="w-3 h-3" />}
                      {loc.status === 'dead' && <ShieldAlert className="w-3 h-3" />}
                      <span>{loc.statusLabel}</span>
                    </div>
                    <div className="text-[10px] text-slate-400">
                      {loc.latencyMs > 0 ? `${loc.latencyMs} ms` : '--'}
                    </div>
                  </div>
                  <Tooltip content="Перепроверить эту локацию прямо сейчас" side="left">
                    <button
                      type="button"
                      disabled={repingId === loc.id}
                      aria-label={`Перепроверить ${stripFlagEmojis(loc.name)}`}
                      onClick={() => void handleRepingOne(loc.id)}
                      className="p-1.5 rounded-lg bg-white/[0.05] hover:bg-white/[0.12] border border-white/10 text-slate-300 hover:text-white disabled:opacity-45"
                    >
                      <RefreshCw className={`w-3 h-3 ${repingId === loc.id ? 'animate-spin text-valtis-cyan' : ''}`} />
                    </button>
                  </Tooltip>
                </div>
              </div>
            ))
          )}
        </div>
      </section>

      {/* Deleted Archive (7-day recovery) */}
      <section className="vt-panel rounded-xl p-4 space-y-2.5">
        <div className="flex items-center gap-2 text-sm font-semibold text-amber-300">
          <Trash2 className="w-4 h-4" />
          <span>Удалённые локации (архив 7 дней: {deleted.length})</span>
        </div>
        {deleted.length === 0 ? (
          <div className="text-slate-400">
            Архив пуст. Если провайдер уберёт локацию при обновлении подписки, она появится здесь для восстановления в один клик.
          </div>
        ) : (
          <div className="space-y-1.5 max-h-40 overflow-y-auto">
            {deleted.map((d) => (
              <div
                key={d.id}
                className="flex items-center justify-between gap-2 px-3 py-2 rounded-xl bg-black/50 border border-amber-400/20"
              >
                <div className="min-w-0">
                  <div className="font-medium text-white truncate">{stripFlagEmojis(d.name)}</div>
                  <div className="font-mono text-[10px] text-slate-400">
                    {d.protocol} · {hideServerIPs && d.address && !d.address.includes('скрыт') ? 'IP скрыт' : d.address || 'IP скрыт'}
                  </div>
                </div>
                <button
                  type="button"
                  disabled={busyRestoreId === d.id}
                  onClick={() => void handleRestore(d.id)}
                  className="flex items-center gap-1 px-2.5 py-1 rounded-lg bg-valtis-cyan/20 text-valtis-cyan hover:bg-valtis-cyan/30 font-medium disabled:opacity-50"
                >
                  <RotateCcw className="w-3 h-3" />
                  <span>{busyRestoreId === d.id ? '...' : 'Восстановить'}</span>
                </button>
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  )
}
