import React, { useEffect, useState } from 'react'
import { AlertTriangle, Bell, CheckCircle2, ExternalLink, Flame, Megaphone, Shield, Sparkles, X } from 'lucide-react'
import { OpenExternalURL } from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { SubscriptionUpdateCard } from '../../wailsjs/valtis-next/backend/core/models'
import { pushToast } from '../stores/useToastStore'

interface AnnouncementModalProps {
  open: boolean
  subId: string
  subTitle: string
  ownerName?: string
  planLabel?: string
  cards: SubscriptionUpdateCard[]
  mandatory: boolean
  hasUnread: boolean
  onAcknowledge: (subId: string, hideAfter: boolean) => Promise<void>
  onClose: () => void
}

function renderCardIcon(icon?: string, colorStyle?: React.CSSProperties) {
  switch ((icon || '').toLowerCase()) {
    case 'exclamation':
      return <AlertTriangle className="w-4 h-4 shrink-0" style={colorStyle} strokeWidth={2} />
    case 'megaphone':
      return <Megaphone className="w-4 h-4 shrink-0" style={colorStyle} strokeWidth={1.9} />
    case 'sparkles':
      return <Sparkles className="w-4 h-4 shrink-0" style={colorStyle} strokeWidth={1.9} />
    case 'shield':
      return <Shield className="w-4 h-4 shrink-0" style={colorStyle} strokeWidth={1.9} />
    case 'flame':
      return <Flame className="w-4 h-4 shrink-0" style={colorStyle} strokeWidth={1.9} />
    default:
      return <Bell className="w-4 h-4 shrink-0" style={colorStyle} strokeWidth={1.9} />
  }
}

export const AnnouncementModal: React.FC<AnnouncementModalProps> = ({
  open,
  subId,
  subTitle,
  ownerName,
  planLabel,
  cards,
  mandatory,
  hasUnread,
  onAcknowledge,
  onClose,
}) => {
  const [activeIdx, setActiveIdx] = useState(0)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (open) setActiveIdx(0)
  }, [open, subId])

  useEffect(() => {
    if (!open || (mandatory && hasUnread)) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, mandatory, hasUnread, onClose])

  if (!open || !cards || cards.length === 0) return null

  const card = cards[Math.min(activeIdx, cards.length - 1)] || cards[0]
  const mustAck = mandatory && hasUnread
  const customHex = card.accentColor && /^#[0-9A-Fa-f]{6}$/.test(card.accentColor) ? card.accentColor : ''
  const defaultHex =
    card.tone === 'warn' || mustAck ? '#F59E0B' : card.tone === 'success' ? '#10B981' : '#00FFFF'
  const accentHex = customHex || defaultHex

  const handleAck = async (hideAfter: boolean) => {
    setBusy(true)
    try {
      await onAcknowledge(subId, hideAfter)
      onClose()
    } finally {
      setBusy(false)
    }
  }

  return (
    <div
      className="fixed inset-0 z-[75] flex items-center justify-center bg-black/75 p-4"
      onClick={() => {
        if (!mustAck) onClose()
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={`Объявление ключа ${subTitle}`}
        onClick={(e) => e.stopPropagation()}
        style={{ borderColor: `${accentHex}55` }}
        className="vt-panel vt-modal-enter w-full max-w-lg max-h-[calc(100vh-2rem)] flex flex-col rounded-2xl border overflow-hidden shadow-[0_24px_64px_rgba(0,0,0,0.75)]"
      >
        {/* Header */}
        <div
          className="shrink-0 px-5 py-3.5 border-b border-white/[0.08] flex items-center justify-between gap-3"
          style={{ background: `linear-gradient(135deg, ${accentHex}1A 0%, rgba(13,16,22,0.96) 65%)` }}
        >
          <div className="flex items-center gap-2.5 min-w-0">
            <div
              className="w-8 h-8 rounded-xl border flex items-center justify-center shrink-0"
              style={{
                borderColor: `${accentHex}55`,
                backgroundColor: `${accentHex}1F`,
              }}
            >
              {renderCardIcon(card.icon || (mustAck ? 'exclamation' : 'bell'), { color: accentHex })}
            </div>
            <div className="min-w-0">
              <div className="flex items-center gap-1.5 flex-wrap">
                <span className="text-[10px] font-mono uppercase tracking-wider" style={{ color: accentHex }}>
                  {mustAck ? 'Обязательное объявление' : 'Объявление от VPN-ключа'}
                </span>
                {planLabel && (
                  <span className="px-1.5 py-0.2 rounded bg-white/10 border border-white/15 text-[9px] font-mono text-[#F8FAFC]">
                    {planLabel}
                  </span>
                )}
              </div>
              <div className="text-sm font-semibold text-[#F8FAFC] truncate">
                {ownerName || subTitle}
              </div>
            </div>
          </div>

          {!mustAck && (
            <button
              type="button"
              aria-label="Закрыть объявление"
              onClick={onClose}
              className="p-1.5 rounded-lg text-[#94A3B8] hover:text-white hover:bg-white/10 transition-colors"
            >
              <X className="w-4 h-4" />
            </button>
          )}
        </div>

        {/* Multi-card switcher */}
        {cards.length > 1 && (
          <div className="shrink-0 px-5 py-2 border-b border-white/[0.06] bg-[#0B0E14] flex flex-wrap gap-1.5">
            {cards.map((c, idx) => (
              <button
                key={c.id || idx}
                type="button"
                onClick={() => setActiveIdx(idx)}
                className={`px-2.5 py-1 rounded-lg text-[11px] font-mono border transition-colors ${
                  idx === activeIdx
                    ? 'bg-white/[0.1] border-white/25 text-[#F8FAFC]'
                    : 'bg-transparent border-white/[0.07] text-[#94A3B8] hover:text-white'
                }`}
              >
                {c.badge ? `${c.badge} · ` : ''}
                {c.title.length > 28 ? `${c.title.slice(0, 28)}...` : c.title}
              </button>
            ))}
          </div>
        )}

        {/* Content */}
        <div className="p-5 overflow-y-auto space-y-3 text-xs">
          <div className="flex flex-wrap items-center gap-2">
            {card.badge && (
              <span
                className="px-2 py-0.5 rounded-md text-[10px] font-mono font-semibold uppercase border"
                style={{
                  borderColor: `${accentHex}55`,
                  backgroundColor: `${accentHex}22`,
                  color: accentHex,
                }}
              >
                {card.badge}
              </span>
            )}
            <h3 className="text-[15px] font-semibold text-[#F8FAFC] leading-snug">{card.title}</h3>
            {card.date && (
              <span className="text-[11px] font-mono text-[#64748B] ml-auto tabular-nums">{card.date}</span>
            )}
          </div>

          {card.body && (
            <div className="rounded-xl bg-[#0B0E14] border border-white/[0.07] p-3.5 text-[12px] text-[#CBD5E1] leading-relaxed whitespace-pre-line select-text">
              {card.body}
            </div>
          )}

          {card.url && (
            <button
              type="button"
              onClick={() =>
                void OpenExternalURL(card.url!).catch((e: unknown) =>
                  pushToast({ kind: 'error', message: e instanceof Error ? e.message : 'Не удалось открыть ссылку' }),
                )
              }
              style={{ borderColor: `${accentHex}45`, color: accentHex }}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-white/[0.04] hover:bg-white/[0.09] border text-xs font-medium transition-colors"
            >
              <ExternalLink className="w-3.5 h-3.5" strokeWidth={1.7} />
              <span>{card.buttonLabel || 'Подробнее'}</span>
            </button>
          )}

          {mustAck && (
            <div className="text-[11px] text-[#94A3B8] pt-1">
              Владелец ключа пометил это объявление как обязательное к прочтению. Нажмите кнопку ниже, чтобы подтвердить прочтение и закрыть окно.
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="shrink-0 px-5 py-3 border-t border-white/[0.08] bg-[#0B0E14] flex flex-wrap items-center justify-end gap-2">
          {!mustAck && (
            <button
              type="button"
              disabled={busy}
              onClick={() => void handleAck(true)}
              className="px-3 py-1.5 rounded-lg bg-white/[0.05] hover:bg-white/[0.1] border border-white/10 text-xs text-[#CBD5E1] transition-colors disabled:opacity-40"
            >
              Скрыть вкладку в списке
            </button>
          )}
          <button
            type="button"
            disabled={busy}
            onClick={() => void handleAck(false)}
            style={{ backgroundColor: accentHex, color: '#061014' }}
            className="inline-flex items-center gap-1.5 px-4 py-1.5 rounded-lg font-semibold text-xs hover:brightness-110 transition-all disabled:opacity-50"
          >
            <CheckCircle2 className="w-3.5 h-3.5" strokeWidth={2.2} />
            <span>{mustAck ? 'Ознакомился · Закрыть' : 'Понятно'}</span>
          </button>
        </div>
      </div>
    </div>
  )
}
