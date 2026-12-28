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

function exactQuotaPercent(bar: SubscriptionQuotaBar): number {
  if (bar.unlimited || bar.totalBytes <= 0) {
    return bar.usedBytes > 0 ? 18 : 0
  }
  const used = Math.max(0, Number(bar.usedBytes) || 0)
  if (used <= 0) return 0
  return Math.max(0, Math.min(100, (used / bar.totalBytes) * 100))
}

function formatQuotaPercent(bar: SubscriptionQuotaBar): string {
  const exact = exactQuotaPercent(bar)
  if (exact <= 0) return '0%'
  if (exact < 1) return '<1%'
  return `${Math.round(exact)}%`
}

function visualBarWidth(bar: SubscriptionQuotaBar): number {
  if (bar.unlimited || bar.totalBytes <= 0) {
    return bar.usedBytes > 0 ? 18 : 0
  }
  const exact = exactQuotaPercent(bar)
  if (exact <= 0) return 0
  return Math.max(1.5, Math.min(100, exact))
}

function barFillClass(bar: SubscriptionQuotaBar, pct: number): string {
  if (bar.kind === 'lte') {
    if (pct >= 85) return 'from-[#F59E0B]/62 via-[#F97316]/62 to-[#EF4444]/70 border-r-2 border-[#FCA5A5] shadow-[0_0_10px_rgba(239,68,68,0.42)]'
    return 'from-[#0284C7]/64 via-[#06B6D4]/64 to-[#22D3EE]/74 border-r-2 border-[#67E8F9] shadow-[0_0_10px_rgba(34,211,238,0.44)]'
  }
  if (!bar.unlimited && bar.totalBytes > 0) {
    if (pct >= 90) return 'from-[#DC2626]/64 via-[#EF4444]/66 to-[#FB7185]/72 border-r-2 border-[#FDA4AF] shadow-[0_0_10px_rgba(239,68,68,0.44)]'
    if (pct >= 75) return 'from-[#D97706]/60 via-[#F59E0B]/62 to-[#FBBF24]/70 border-r-2 border-[#FDE68A] shadow-[0_0_10px_rgba(245,158,11,0.40)]'
  }
  return 'from-[#4F46E5]/64 via-[#0EA5E9]/60 to-[#06E5E5]/70 border-r-2 border-[#67E8F9] shadow-[0_0_10px_rgba(6,229,229,0.42)]'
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
        const pctStr = !b.unlimited && b.totalBytes > 0 ? ` (${formatQuotaPercent(b)})` : ''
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
          const exactPct = exactQuotaPercent(bar)
          const widthPct = visualBarWidth(bar)
          const pctLabel = formatQuotaPercent(bar)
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
                className={`relative flex-1 h-[24px] rounded-full overflow-hidden border ${
                  isLTE
                    ? 'bg-[#071019]/78 border-[#38BDF8]/40'
                    : 'bg-[#090D16]/78 border-[#818CF8]/45'
                }`}
              >
                {widthPct > 0 && (
                  <div
                    className={`absolute inset-y-0 left-0 bg-gradient-to-r transition-all duration-300 ${barFillClass(bar, exactPct)}`}
                    style={{ width: `${widthPct}%` }}
                  >
                    <div className="absolute inset-x-0 top-0 h-[1px] bg-white/30" />
                  </div>
                )}
                <div className="relative z-10 h-full px-3 flex items-center justify-center">
                  <div className="inline-flex items-center justify-center gap-1.5 px-2 py-0.5 rounded-full bg-[#06090F]/55 text-[11px] font-mono font-semibold text-[#FFFFFF] tabular-nums drop-shadow-[0_1px_2px_rgba(0,0,0,0.95)] max-w-full">
                    {isLTE && (
                      <span className="text-[9px] px-1 py-0.5 rounded bg-[#0C1622]/85 border border-[#38BDF8]/50 text-[#7DD3FC] shrink-0">
                        LTE
                      </span>
                    )}
                    <span className="truncate">{barSummaryText(bar)}</span>
                    {!bar.unlimited && bar.totalBytes > 0 && (
                      <span className="text-[10px] text-[#E2E8F0] hidden sm:inline shrink-0">({pctLabel})</span>
                    )}
                  </div>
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
            const exactPct = exactQuotaPercent(bar)
            const widthPct = visualBarWidth(bar)
            const pctLabel = formatQuotaPercent(bar)
            const title = bar.label || (idx === 0 ? 'Основной' : bar.kind === 'lte' ? 'LTE' : `Лимит ${idx + 1}`)
            const used = bar.usedText || formatQuotaBytes(bar.usedBytes)
            const total = bar.unlimited || bar.totalBytes <= 0 ? '∞' : bar.totalText || formatQuotaBytes(bar.totalBytes)
            return (
              <div key={bar.id || idx} className="px-2.5 py-1.5 rounded-lg vt-panel-inset space-y-1">
                <div className="flex items-center justify-between gap-1 text-[10px] font-mono">
                  <span className="text-[#CBD5E1] font-medium truncate inline-flex items-center gap-1">
                    {bar.kind === 'lte' && <Signal className="w-3 h-3 text-[#38BDF8] shrink-0" />}
                    {title}
                  </span>
                  <span className="text-[#94A3B8] tabular-nums shrink-0">
                    {bar.unlimited || bar.totalBytes <= 0 ? '∞' : pctLabel}
                  </span>
                </div>
                <div className="h-2 rounded-full bg-white/[0.08] overflow-hidden">
                  {widthPct > 0 && (
                    <div
                      className={`h-full rounded-full bg-gradient-to-r ${barFillClass(bar, exactPct)}`}
                      style={{ width: `${widthPct}%` }}
                    />
                  )}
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
          const exactPct = exactQuotaPercent(bar)
          const widthPct = visualBarWidth(bar)
          return (
            <div
              key={bar.id || idx}
              className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md vt-panel-inset text-[10px] font-mono text-[#E2E8F0] tabular-nums"
            >
              {bar.kind === 'lte' && <Signal className="w-2.5 h-2.5 text-[#38BDF8]" />}
              <span>{barSummaryText(bar)}</span>
              {styleMode === 'compact' && (
                <span className="w-10 h-1.5 rounded-full bg-white/10 overflow-hidden inline-block">
                  {widthPct > 0 && (
                    <span
                      className={`block h-full bg-gradient-to-r ${barFillClass(bar, exactPct)}`}
                      style={{ width: `${widthPct}%` }}
                    />
                  )}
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
