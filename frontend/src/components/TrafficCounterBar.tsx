import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowDown,
  ArrowUp,
  Check,
  ChevronDown,
  ChevronUp,
  Edit3,
  Gauge,
  Pause,
  Play,
  Plus,
  RotateCcw,
  Trash2,
  X,
} from 'lucide-react'
import {
  CreateCustomTrafficCounter,
  DeleteCustomTrafficCounter,
  GetTrafficCounters,
  RenameCustomTrafficCounter,
  ResetTrafficCounter,
  ToggleCustomTrafficCounterPause,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { TrafficCountersState } from '../../wailsjs/valtis-next/backend/core/models'
import { pushToast } from '../stores/useToastStore'
import { InfoButton } from './ui/InfoButton'
import { Tooltip } from './ui/Tooltip'

interface TrafficCounterBarProps {
  connected: boolean
}

function fmtBytes(n: number): string {
  const v = Math.max(0, Number(n) || 0)
  if (v < 1024) return `${v.toFixed(0)} Б`
  if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} КБ`
  if (v < 1024 * 1024 * 1024) return `${(v / (1024 * 1024)).toFixed(1)} МБ`
  return `${(v / (1024 * 1024 * 1024)).toFixed(2)} ГБ`
}

function fmtRate(bps: number): string {
  const v = Math.max(0, Number(bps) || 0)
  if (v < 1024) return `${v.toFixed(0)} Б/с`
  if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} КБ/с`
  return `${(v / (1024 * 1024)).toFixed(2)} МБ/с`
}

function buildSparklinePoints(values: number[], w: number, h: number): string {
  if (!values || values.length === 0) return `0,${h - 1} ${w},${h - 1}`
  const peak = Math.max(1024, ...values)
  const step = values.length > 1 ? w / (values.length - 1) : w
  return values
    .map((val, i) => {
      const x = (i * step).toFixed(1)
      const y = (h - 2 - (Math.max(0, val) / peak) * (h - 4)).toFixed(1)
      return `${x},${y}`
    })
    .join(' ')
}

export const TrafficCounterBar: React.FC<TrafficCounterBarProps> = ({ connected }) => {
  const [data, setData] = useState<TrafficCountersState | null>(null)
  const [collapsed, setCollapsed] = useState(false)
  const [adding, setAdding] = useState(false)
  const [newName, setNewName] = useState('')
  const [editingId, setEditingId] = useState<string | null>(null)
  const [editDraft, setEditDraft] = useState('')
  const [confirmKey, setConfirmKey] = useState<string | null>(null)
  const [busyAction, setBusyAction] = useState(false)
  const mutationSeqRef = useRef(0)

  useEffect(() => {
    if (!confirmKey) return
    const id = window.setTimeout(() => setConfirmKey(null), 3500)
    return () => window.clearTimeout(id)
  }, [confirmKey])

  const sync = useCallback(async () => {
    const seq = mutationSeqRef.current
    try {
      const st = await GetTrafficCounters()
      if (st && seq === mutationSeqRef.current) setData(st)
    } catch {}
  }, [])

  useEffect(() => {
    if (!document.hidden) void sync()
    const intervalMs = connected ? 1500 : 6000
    const id = window.setInterval(() => {
      if (document.hidden) return
      void sync()
    }, intervalMs)
    const onVis = () => {
      if (!document.hidden) void sync()
    }
    document.addEventListener('visibilitychange', onVis)
    return () => {
      window.clearInterval(id)
      document.removeEventListener('visibilitychange', onVis)
    }
  }, [connected, sync])

  const customList = data?.custom || []
  const maxCustom = data?.maxCustom || 3
  const canAddMore = customList.length < maxCustom

  const hasLiveTraffic = useMemo(() => {
    const down = data?.downHistoryBps || []
    const up = data?.upHistoryBps || []
    return down.some((v) => v > 0) || up.some((v) => v > 0)
  }, [data?.downHistoryBps, data?.upHistoryBps])

  const downPoints = useMemo(() => buildSparklinePoints(data?.downHistoryBps || [], 96, 22), [data?.downHistoryBps])
  const upPoints = useMemo(() => buildSparklinePoints(data?.upHistoryBps || [], 96, 22), [data?.upHistoryBps])

  const handleCreate = async () => {
    const clean = newName.trim()
    if (!clean || busyAction) return
    setBusyAction(true)
    mutationSeqRef.current++
    try {
      const next = await CreateCustomTrafficCounter(clean)
      setData(next)
      setNewName('')
      setAdding(false)
      pushToast({ kind: 'success', message: `Счетчик «${clean}» создан` })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
    } finally {
      setBusyAction(false)
    }
  }

  const handleRename = async (id: string) => {
    const clean = editDraft.trim()
    setEditingId(null)
    if (!clean || busyAction) return
    setBusyAction(true)
    mutationSeqRef.current++
    try {
      const next = await RenameCustomTrafficCounter(id, clean)
      setData(next)
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
    } finally {
      setBusyAction(false)
    }
  }

  const handleReset = async (id: string, label: string) => {
    if (busyAction) return
    setBusyAction(true)
    mutationSeqRef.current++
    try {
      const next = await ResetTrafficCounter(id)
      setData(next)
      pushToast({ kind: 'info', message: `Счетчик «${label}» обнулен` })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось обнулить счетчик' })
    } finally {
      setBusyAction(false)
    }
  }

  const handleTogglePause = async (id: string) => {
    if (busyAction) return
    setBusyAction(true)
    mutationSeqRef.current++
    try {
      const next = await ToggleCustomTrafficCounterPause(id)
      setData(next)
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось изменить статус счетчика' })
    } finally {
      setBusyAction(false)
    }
  }

  const handleDelete = async (id: string, label: string) => {
    if (busyAction) return
    setBusyAction(true)
    mutationSeqRef.current++
    try {
      const next = await DeleteCustomTrafficCounter(id)
      setData(next)
      pushToast({ kind: 'info', message: `Счетчик «${label}» удален` })
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось удалить счетчик' })
    } finally {
      setBusyAction(false)
    }
  }

  const totalDown = data?.totalDownloadBytes || 0
  const totalUp = data?.totalUploadBytes || 0
  const totalSum = totalDown + totalUp

  return (
    <div className="shrink-0 px-3 lg:px-4 py-2 border-b border-white/[0.08] bg-[#0B0E14] space-y-2">
      {/* Main Happ/Incy-style Live + Cumulative Traffic Strip */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2.5 min-w-0">
          <div className="flex items-center gap-1.5">
            <Gauge className={`w-3.5 h-3.5 shrink-0 ${connected ? 'text-[#00FFFF]' : 'text-[#64748B]'}`} strokeWidth={1.7} />
            <span className="text-[11px] font-semibold text-[#E2E8F0]">Трафик</span>
            <InfoButton
              heading="Счетчики трафика VALTIS"
              body={
                'Показывает живую скорость туннеля и накопленный объем скачивания/отдачи.\n' +
                'Можно добавить до 3 своих счетчиков с любыми названиями (например: LTE, Работа, Месячный лимит).\n' +
                'Все счетчики сохраняются локально в зашифрованном DPAPI-хранилище.'
              }
              side="bottom"
            />
          </div>

          {/* Live Speed Pills */}
          <div className="flex items-center gap-2 px-2 py-0.5 rounded-md bg-[#111620] border border-white/[0.07] font-mono text-[10px] tabular-nums">
            <span className="inline-flex items-center gap-0.5 text-[#00FFFF]">
              <ArrowDown className="w-3 h-3" strokeWidth={1.8} />
              <span>{fmtRate(data?.downBps || 0)}</span>
            </span>
            <span className="text-white/15">|</span>
            <span className="inline-flex items-center gap-0.5 text-[#34D399]">
              <ArrowUp className="w-3 h-3" strokeWidth={1.8} />
              <span>{fmtRate(data?.upBps || 0)}</span>
            </span>
          </div>

          {/* Mini Live Sparkline (rendered cleanly only when active traffic is flowing) */}
          {(connected || hasLiveTraffic) && (
            <svg
              width="96"
              height="22"
              viewBox="0 0 96 22"
              aria-hidden="true"
              className="hidden lg:block shrink-0 rounded bg-[#0E131B] border border-white/[0.08] px-0.5"
            >
              <line x1="2" y1="11" x2="94" y2="11" stroke="rgba(148,163,184,0.12)" strokeWidth="0.7" strokeDasharray="2 3" />
              {hasLiveTraffic ? (
                <>
                  <polyline fill="none" stroke="#00FFFF" strokeWidth="1.35" strokeLinejoin="round" points={downPoints} />
                  <polyline fill="none" stroke="#34D399" strokeWidth="1.15" strokeLinejoin="round" strokeOpacity="0.8" points={upPoints} />
                </>
              ) : (
                <line x1="4" y1="18" x2="92" y2="18" stroke="rgba(100,116,139,0.28)" strokeWidth="1" />
              )}
            </svg>
          )}

          {/* Cumulative Lifetime Total */}
          <div className="flex items-center gap-1.5 font-mono text-[10px] text-[#94A3B8] tabular-nums">
            <span className="text-[#CBD5E1] font-medium">Всего: {fmtBytes(totalSum)}</span>
            <span className="hidden sm:inline text-[#64748B]">
              (↓{fmtBytes(totalDown)} / ↑{fmtBytes(totalUp)})
            </span>
            <Tooltip content={confirmKey === 'reset:total' ? 'Нажмите еще раз для обнуления' : 'Обнулить общий счетчик трафика'} side="bottom">
              <button
                type="button"
                aria-label="Сбросить общий счетчик трафика"
                onClick={() => {
                  if (confirmKey !== 'reset:total') {
                    setConfirmKey('reset:total')
                    return
                  }
                  setConfirmKey(null)
                  void handleReset('total', 'Всего')
                }}
                className={`inline-flex items-center gap-1 px-1 py-0.5 rounded transition-colors ${
                  confirmKey === 'reset:total'
                    ? 'bg-[#EF4444]/15 text-[#FCA5A5] border border-[#EF4444]/40'
                    : 'text-[#64748B] hover:text-[#00FFFF] hover:bg-white/[0.06]'
                }`}
              >
                <RotateCcw className="w-3 h-3" strokeWidth={1.6} />
                {confirmKey === 'reset:total' && <span className="text-[9px]">Сбросить?</span>}
              </button>
            </Tooltip>
          </div>
        </div>

        {/* Right Controls: Add Custom Counter (up to 3) + Collapse */}
        <div className="flex items-center gap-1.5 shrink-0">
          {canAddMore && !adding && (
            <Tooltip content={`Добавить свой счетчик трафика (${customList.length}/${maxCustom})`} side="bottom">
              <button
                type="button"
                onClick={() => {
                  setCollapsed(false)
                  setAdding(true)
                }}
                className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md bg-[#141A24] hover:bg-[#1B2432] border border-[#00FFFF]/30 text-[10px] font-mono text-[#00FFFF] transition-colors"
              >
                <Plus className="w-3 h-3" strokeWidth={1.8} />
                <span>Счетчик {customList.length}/{maxCustom}</span>
              </button>
            </Tooltip>
          )}
          <Tooltip content={collapsed ? 'Показать пользовательские счетчики' : 'Свернуть пользовательские счетчики'} side="bottom">
            <button
              type="button"
              aria-label={collapsed ? 'Развернуть счетчики' : 'Свернуть счетчики'}
              onClick={() => setCollapsed((v) => !v)}
              className="p-1 rounded text-[#64748B] hover:text-[#EDEDED] hover:bg-white/[0.06]"
            >
              {collapsed ? <ChevronDown className="w-3.5 h-3.5" strokeWidth={1.6} /> : <ChevronUp className="w-3.5 h-3.5" strokeWidth={1.6} />}
            </button>
          </Tooltip>
        </div>
      </div>

      {/* Custom User-Named Counters Row (up to 3) + Inline Creator */}
      {!collapsed && (adding || customList.length > 0) && (
        <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
          {customList.map((c) => {
            const sum = (c.downloadBytes || 0) + (c.uploadBytes || 0)
            const isEditing = editingId === c.id
            return (
              <div
                key={c.id}
                className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg border text-[10px] font-mono transition-colors ${
                  c.paused
                    ? 'bg-[#111318] border-white/[0.07] text-[#64748B]'
                    : 'bg-[#121822] border-[#00FFFF]/25 text-[#E2E8F0]'
                }`}
              >
                {isEditing ? (
                  <div className="flex items-center gap-1">
                    <input
                      autoFocus
                      value={editDraft}
                      maxLength={48}
                      onChange={(e) => setEditDraft(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') void handleRename(c.id)
                        if (e.key === 'Escape') setEditingId(null)
                      }}
                      aria-label="Новое название счетчика"
                      className="w-28 px-1.5 py-0.5 rounded bg-[#090B0E] border border-[#00FFFF] text-[10px] text-[#F8FAFC] focus:outline-none"
                    />
                    <button
                      type="button"
                      aria-label="Сохранить название"
                      onClick={() => void handleRename(c.id)}
                      className="text-[#34D399] hover:text-white"
                    >
                      <Check className="w-3 h-3" strokeWidth={1.8} />
                    </button>
                  </div>
                ) : (
                  <>
                    <span className="font-semibold text-[#F8FAFC] max-w-[120px] truncate">{c.name}</span>
                    <Tooltip content={`Скачано: ${fmtBytes(c.downloadBytes)} · Отдано: ${fmtBytes(c.uploadBytes)}`} side="bottom">
                      <span className={`tabular-nums ${c.paused ? 'text-[#64748B]' : 'text-[#00FFFF]'}`}>
                        {fmtBytes(sum)}
                      </span>
                    </Tooltip>
                    {c.paused && <span className="text-[9px] text-[#F59E0B]">пауза</span>}
                    <div className="flex items-center gap-0.5 pl-1 border-l border-white/10">
                      <Tooltip content={c.paused ? 'Возобновить подсчет' : 'Пауза подсчета'} side="bottom">
                        <button
                          type="button"
                          aria-label={c.paused ? 'Возобновить счетчик' : 'Приостановить счетчик'}
                          onClick={() => void handleTogglePause(c.id)}
                          className="p-0.5 rounded text-[#94A3B8] hover:text-[#F8FAFC]"
                        >
                          {c.paused ? <Play className="w-2.5 h-2.5" strokeWidth={1.8} /> : <Pause className="w-2.5 h-2.5" strokeWidth={1.8} />}
                        </button>
                      </Tooltip>
                      <Tooltip content="Переименовать счетчик" side="bottom">
                        <button
                          type="button"
                          aria-label={`Переименовать счетчик ${c.name}`}
                          onClick={() => {
                            setEditingId(c.id)
                            setEditDraft(c.name)
                          }}
                          className="p-0.5 rounded text-[#94A3B8] hover:text-[#F8FAFC]"
                        >
                          <Edit3 className="w-2.5 h-2.5" strokeWidth={1.8} />
                        </button>
                      </Tooltip>
                      <Tooltip content={confirmKey === `reset:${c.id}` ? 'Нажмите еще раз для обнуления' : 'Обнулить этот счетчик'} side="bottom">
                        <button
                          type="button"
                          disabled={busyAction}
                          aria-label={`Сбросить счетчик ${c.name}`}
                          onClick={() => {
                            const key = `reset:${c.id}`
                            if (confirmKey !== key) {
                              setConfirmKey(key)
                              return
                            }
                            setConfirmKey(null)
                            void handleReset(c.id, c.name)
                          }}
                          className={`inline-flex items-center gap-0.5 px-0.5 py-0.5 rounded transition-colors ${
                            confirmKey === `reset:${c.id}`
                              ? 'bg-[#EF4444]/15 text-[#FCA5A5]'
                              : 'text-[#94A3B8] hover:text-[#00FFFF]'
                          }`}
                        >
                          <RotateCcw className="w-2.5 h-2.5" strokeWidth={1.8} />
                          {confirmKey === `reset:${c.id}` && <span className="text-[9px]">Да</span>}
                        </button>
                      </Tooltip>
                      <Tooltip content={confirmKey === `del:${c.id}` ? 'Нажмите еще раз для удаления' : 'Удалить счетчик'} side="bottom">
                        <button
                          type="button"
                          aria-label={`Удалить счетчик ${c.name}`}
                          onClick={() => {
                            const key = `del:${c.id}`
                            if (confirmKey !== key) {
                              setConfirmKey(key)
                              return
                            }
                            setConfirmKey(null)
                            void handleDelete(c.id, c.name)
                          }}
                          className={`inline-flex items-center gap-0.5 px-1 py-0.5 rounded transition-colors ${
                            confirmKey === `del:${c.id}`
                              ? 'bg-[#EF4444]/20 text-[#FCA5A5]'
                              : 'text-[#94A3B8] hover:text-[#EF4444]'
                          }`}
                        >
                          <Trash2 className="w-2.5 h-2.5" strokeWidth={1.8} />
                          {confirmKey === `del:${c.id}` && <span className="text-[9px]">Да</span>}
                        </button>
                      </Tooltip>
                    </div>
                  </>
                )}
              </div>
            )
          })}

          {adding && (
            <div className="inline-flex items-center gap-1 px-2 py-0.5 rounded-lg bg-[#111620] border border-[#00FFFF]/50">
              <input
                autoFocus
                value={newName}
                maxLength={48}
                onChange={(e) => setNewName(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') void handleCreate()
                  if (e.key === 'Escape') {
                    setAdding(false)
                    setNewName('')
                  }
                }}
                placeholder="Название (напр. LTE, Работа)"
                aria-label="Название нового счетчика трафика"
                className="w-40 bg-transparent text-[11px] text-[#F8FAFC] placeholder-[#64748B] focus:outline-none"
              />
              <button
                type="button"
                disabled={busyAction}
                aria-label="Создать счетчик"
                onClick={() => void handleCreate()}
                className="p-0.5 rounded text-[#34D399] hover:text-white disabled:opacity-40"
              >
                <Check className="w-3.5 h-3.5" strokeWidth={1.8} />
              </button>
              <button
                type="button"
                aria-label="Отменить создание"
                onClick={() => {
                  setAdding(false)
                  setNewName('')
                }}
                className="p-0.5 rounded text-[#64748B] hover:text-[#F8FAFC]"
              >
                <X className="w-3.5 h-3.5" strokeWidth={1.8} />
              </button>
            </div>
          )}
        </div>
      )}
    </div>
  )
}
