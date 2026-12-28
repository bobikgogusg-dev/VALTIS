import React from 'react'
import { ExternalLink, LayoutGrid, Send, Signal, SlidersHorizontal } from 'lucide-react'
import type { QuickLink, SubscriptionQuotaBar } from '../../wailsjs/valtis-next/backend/core/models'
import { InfoButton } from './ui/InfoButton'
import { Tooltip } from './ui/Tooltip'

export type TrafficDisplayStyle = 'happ' | 'cards' | 'compact' | 'minimal'

export const TRAFFIC_STYLE_STORAGE_KEY = 'valtis_traffic_bar_style'

export function readTrafficDisplayStyle(): TrafficDisplayStyle {
  try {
    const raw = window.localStorage.getItem(TRAFFIC_STYLE_STORAGE_KEY)
    if (raw === 'happ' || raw === 'cards' || raw === 'compact' || raw === 'minimal') {
      return raw
    }
  } catch {}
  return 'happ'
}

export function saveTrafficDisplayStyle(next: TrafficDisplayStyle) {
  try {
    window.localStorage.setItem(TRAFFIC_STYLE_STORAGE_KEY, next)
  } catch {}
}

export const TRAFFIC_STYLE_LABELS: Record<TrafficDisplayStyle, string> = {
  happ: 'Happ (широкая шкала)',
  cards: 'Карточки (Incy)',
  compact: 'Компактный',
  minimal: 'Минимальный',
}

interface SubscriptionQuotaBarsProps {
  bars: SubscriptionQuotaBar[]
  styleMode: TrafficDisplayStyle
  onCycleStyle: () => void
  primaryLink?: QuickLink
  onOpenLink?: (url: string) => void
  expireText?: string
  updatedAt?: number
}

function formatQuotaBytes(bytes: number): string {
  const b = Math.max(0, Number(bytes) || 0)
  const kb = 1024
  const mb = kb * 1024
  const gb = mb * 1024
  const tb = gb * 1024
  if (b >= tb) return `${(b / tb).toFixed(2)} ТБ`
  if (b >= gb) return `${b >= 100 * gb ? Math.round(b / gb) : (b / gb).toFixed(1).replace('.', ',')} ГБ`
  if (b >= mb) return `${b >= 100 * mb ? Math.round(b / mb) : (b / mb).toFixed(1).replace('.', ',')} МБ`
  if (b >= kb) return `${Math.round(b / kb)} КБ`
  return `${Math.round(b)} Б`
}

function barSummaryText(bar: SubscriptionQuotaBar): string {
  const used = (bar.usedText || '').trim() || formatQuotaBytes(bar.usedBytes)
  const total = bar.unlimited || bar.totalBytes <= 0 ? '∞' : (bar.totalText || '').trim() || formatQuotaBytes(bar.totalBytes)
  const rawLabel = (bar.label || '').trim()
  if (bar.kind === 'lte') {
    // Avoid duplicating "LTE" next to the dedicated [LTE] pill badge (26m2)
    const stripped = rawLabel.replace(/^lte[\s:·-]*/i, '').trim()
    return stripped ? `${stripped}: ${used} / ${total}` : `${used} / ${total}`
  }
  if (rawLabel.length > 0 && bar.kind !== 'main') {
    return `${rawLabel}: ${used} / ${total}`
  }
  if (rawLabel.length > 0 && rawLabel.toLowerCase() !== 'основной') {
    return `${rawLabel}: ${used} / ${total}`
  }
  return `${used} / ${total}`
}

function barPercent(bar: SubscriptionQuotaBar): number {
  if (bar.unlimited || bar.totalBytes <= 0) {
    return bar.usedBytes > 0 ? 18 : 6
  }
  return Math.max(2, Math.min(100, Math.round((bar.usedBytes / bar.totalBytes) * 100)))
}

function barFillClass(bar: SubscriptionQuotaBar, pct: number): string {
  if (bar.kind === 'lte') {
    if (pct >= 85) return 'from-[#F59E0B]/24 to-[#EF4444]/30 border-r border-[#FB7185]/45'
    return 'from-[#38BDF8]/18 to-[#00FFFF]/22 border-r border-[#00FFFF]/45'
  }
  if (!bar.unlimited && bar.totalBytes > 0) {
    if (pct >= 90) return 'from-[#EF4444]/24 to-[#FB7185]/30 border-r border-[#FB7185]/45'
    if (pct >= 75) return 'from-[#F59E0B]/20 to-[#FBBF24]/26 border-r border-[#FBBF24]/45'
  }
  return 'from-[#6366F1]/22 to-[#06E5E5]/22 border-r border-[#22D3EE]/45'
}

export const SubscriptionQuotaBars: React.FC<SubscriptionQuotaBarsProps> = ({
  bars,
  styleMode,
  onCycleStyle,
  primaryLink,
  onOpenLink,
  expireText,
}) => {
  const visible = (bars || []).slice(0, 3)
  if (visible.length === 0) return null

  const infoBody =
    visible
      .map((b, idx) => {
        const title = b.label || (idx === 0 ? 'Основной трафик' : b.kind === 'lte' ? 'LTE трафик' : `Лимит #${idx + 1}`)
        const used = b.usedText || formatQuotaBytes(b.usedBytes)
        const total = b.unlimited || b.totalBytes <= 0 ? 'безлимит (∞)' : b.totalText || formatQuotaBytes(b.totalBytes)
        const pctStr = !b.unlimited && b.totalBytes > 0 ? ` (${barPercent(b)}%)` : ''
        return `• ${title}: ${used} / ${total}${pctStr}`
      })
      .join('\n') +
    (expireText ? `\n\nСрок действия: ${expireText}` : '') +
    `\n\nВид шкалы: ${TRAFFIC_STYLE_LABELS[styleMode]}. Владелец ключа может задать до 3 шкал (например Основной + LTE + доп. лимит) через заголовки подписки.`

  // Style 1 (Default): Happ-style full-width rounded bar(s) with (i) left & Telegram/link right
  if (styleMode === 'happ') {
    return (
      <div className="space-y-1.5 pt-1">
        {visible.map((bar, idx) => {
          const pct = barPercent(bar)
          const isMain = idx === 0
          const isLTE = bar.kind === 'lte'
          return (
            <div key={bar.id || idx} className="flex items-center gap-2">
              {isMain ? (
                <InfoButton tone="accent" heading="Лимиты трафика подписки" body={infoBody} side="bottom" />
              ) : (
                <span className="w-[17px] flex items-center justify-center shrink-0">
                  {isLTE ? (
                    <Signal className="w-3.5 h-3.5 text-[#38BDF8]" strokeWidth={1.9} />
                  ) : (
                    <SlidersHorizontal className="w-3 h-3 text-[#94A3B8]" strokeWidth={1.7} />
                  )}
                </span>
              )}

              <div
                className={`relative flex-1 h-[22px] rounded-full overflow-hidden border ${
                  isLTE
                    ? 'bg-[#0C1622] border-[#38BDF8]/40'
                    : 'bg-[#121621] border-[#818CF8]/45'
                }`}
              >
                <div
                  className={`absolute inset-y-0 left-0 bg-gradient-to-r transition-all duration-300 ${barFillClass(bar, pct)}`}
                  style={{ width: `${pct}%` }}
                />
                <div className="relative z-10 h-full px-3 flex items-center justify-center gap-1.5 text-[11px] font-mono font-semibold text-[#FFFFFF] tabular-nums drop-shadow-[0_1px_2px_rgba(0,0,0,0.9)]">
                  {isLTE && (
                    <span className="text-[9px] px-1 py-0.5 rounded bg-[#0C1622]/70 border border-[#38BDF8]/40 text-[#7DD3FC]">
                      LTE
                    </span>
                  )}
                  <span className="truncate">{barSummaryText(bar)}</span>
                  {!bar.unlimited && bar.totalBytes > 0 && (
                    <span className="text-[10px] text-[#E2E8F0]/90 hidden sm:inline">({pct}%)</span>
                  )}
                </div>
              </div>

              {isMain ? (
                <div className="flex items-center gap-1 shrink-0">
                  <Tooltip content={`Вид шкалы: ${TRAFFIC_STYLE_LABELS[styleMode]} (нажмите, чтобы переключить)`} side="left">
                    <button
                      type="button"
                      aria-label="Переключить стиль отображения трафика"
                      onClick={(e) => {
                        e.stopPropagation()
                        onCycleStyle()
                      }}
                      className="p-1 rounded text-[#64748B] hover:text-[#00FFFF] hover:bg-white/[0.06] transition-colors"
                    >
                      <LayoutGrid className="w-3.5 h-3.5" strokeWidth={1.6} />
                    </button>
                  </Tooltip>
                  {primaryLink && onOpenLink && (
                    <Tooltip content={`Открыть ${primaryLink.label} (${primaryLink.url})`} side="left">
                      <button
                        type="button"
                        aria-label={`Открыть ${primaryLink.label}`}
                        onClick={(e) => {
                          e.stopPropagation()
                          onOpenLink(primaryLink.url)
                        }}
                        className="p-1 rounded text-[#38BDF8] hover:text-[#7DD3FC] hover:bg-[#38BDF8]/10 transition-colors"
                      >
                        {primaryLink.kind === 'telegram' ? (
                          <Send className="w-3.5 h-3.5" strokeWidth={1.8} />
                        ) : (
                          <ExternalLink className="w-3.5 h-3.5" strokeWidth={1.8} />
                        )}
                      </button>
                    </Tooltip>
                  )}
                </div>
              ) : (
                <span className={`${primaryLink && onOpenLink ? 'w-[52px]' : 'w-[24px]'} shrink-0`} aria-hidden="true" />
              )}
            </div>
          )
        })}
      </div>
    )
  }

  // Style 2: Incy-style cards grid
  if (styleMode === 'cards') {
    return (
      <div className="pt-1 space-y-1.5">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-1.5 text-[10px] font-mono text-[#94A3B8]">
            <span>Лимиты ключа</span>
            <InfoButton heading="Лимиты трафика подписки" body={infoBody} side="bottom" />
          </div>
          <Tooltip content={`Стиль: ${TRAFFIC_STYLE_LABELS[styleMode]} (нажмите для смены)`} side="left">
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation()
                onCycleStyle()
              }}
              className="inline-flex items-center gap-1 text-[10px] font-mono text-[#64748B] hover:text-[#00FFFF]"
            >
              <LayoutGrid className="w-3 h-3" strokeWidth={1.6} />
              <span>Вид</span>
            </button>
          </Tooltip>
        </div>
        <div className={`grid gap-1.5 ${visible.length >= 3 ? 'grid-cols-1 sm:grid-cols-3' : visible.length === 2 ? 'grid-cols-1 sm:grid-cols-2' : 'grid-cols-1'}`}>
          {visible.map((bar, idx) => {
            const pct = barPercent(bar)
            const title = bar.label || (idx === 0 ? 'Основной' : bar.kind === 'lte' ? 'LTE' : `Лимит ${idx + 1}`)
            const used = bar.usedText || formatQuotaBytes(bar.usedBytes)
            const total = bar.unlimited || bar.totalBytes <= 0 ? '∞' : bar.totalText || formatQuotaBytes(bar.totalBytes)
            return (
              <div key={bar.id || idx} className="px-2.5 py-1.5 rounded-lg bg-[#0D1119] border border-white/[0.08] space-y-1">
                <div className="flex items-center justify-between gap-1 text-[10px] font-mono">
                  <span className="text-[#CBD5E1] font-medium truncate inline-flex items-center gap-1">
                    {bar.kind === 'lte' && <Signal className="w-3 h-3 text-[#38BDF8] shrink-0" />}
                    {title}
                  </span>
                  <span className="text-[#94A3B8] tabular-nums shrink-0">
                    {bar.unlimited || bar.totalBytes <= 0 ? '∞' : `${pct}%`}
                  </span>
                </div>
                <div className="h-1.5 rounded-full bg-white/[0.07] overflow-hidden">
                  <div
                    className={`h-full rounded-full bg-gradient-to-r ${barFillClass(bar, pct)}`}
                    style={{ width: `${pct}%` }}
                  />
                </div>
                <div className="text-[10px] font-mono text-[#E2E8F0] tabular-nums">
                  {used} <span className="text-[#64748B]">/ {total}</span>
                </div>
              </div>
            )
          })}
        </div>
      </div>
    )
  }

  // Style 3 & 4: Compact pills OR Minimal text-only
  return (
    <div className="pt-1 flex flex-wrap items-center justify-between gap-2">
      <div className="flex flex-wrap items-center gap-1.5">
        <InfoButton heading="Лимиты трафика подписки" body={infoBody} side="bottom" />
        {visible.map((bar, idx) => {
          const pct = barPercent(bar)
          return (
            <div
              key={bar.id || idx}
              className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md bg-[#0E131D] border border-white/[0.08] text-[10px] font-mono text-[#E2E8F0] tabular-nums"
            >
              {bar.kind === 'lte' && <Signal className="w-2.5 h-2.5 text-[#38BDF8]" />}
              <span>{barSummaryText(bar)}</span>
              {styleMode === 'compact' && (
                <span className="w-10 h-1 rounded-full bg-white/10 overflow-hidden inline-block">
                  <span
                    className={`block h-full bg-gradient-to-r ${barFillClass(bar, pct)}`}
                    style={{ width: `${pct}%` }}
                  />
                </span>
              )}
            </div>
          )
        })}
      </div>
      <Tooltip content={`Стиль: ${TRAFFIC_STYLE_LABELS[styleMode]} (нажмите для смены)`} side="left">
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation()
            onCycleStyle()
          }}
          className="inline-flex items-center gap-1 text-[10px] font-mono text-[#64748B] hover:text-[#00FFFF]"
        >
          <LayoutGrid className="w-3 h-3" strokeWidth={1.6} />
          <span>Вид</span>
        </button>
      </Tooltip>
    </div>
  )
}
