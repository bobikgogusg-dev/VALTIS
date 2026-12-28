import React, { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { X } from 'lucide-react'
import { Tooltip } from './Tooltip'

interface InfoButtonProps {
  heading: string
  body: string
  hint?: string
  side?: 'top' | 'bottom' | 'left' | 'right'
  tone?: 'default' | 'warn' | 'accent'
  size?: 'xs' | 'sm'
}

export const InfoButton: React.FC<InfoButtonProps> = ({
  heading,
  body,
  hint,
  side = 'top',
  tone = 'default',
  size = 'xs',
}) => {
  const [open, setOpen] = useState(false)
  const [pos, setPos] = useState<{ top: number; left: number; maxWidth: number; maxHeight: number }>({
    top: 0,
    left: 0,
    maxWidth: 288,
    maxHeight: 360,
  })
  const btnRef = useRef<HTMLButtonElement | null>(null)
  const dialogRef = useRef<HTMLDivElement | null>(null)

  const recalcPosition = () => {
    const btn = btnRef.current
    if (!btn) return
    const rect = btn.getBoundingClientRect()
    const vw = window.innerWidth
    const vh = window.innerHeight
    const margin = 12
    const popW = Math.min(288, Math.max(200, vw - margin * 2))
    const maxH = Math.max(120, vh - margin * 2)
    const measuredH = dialogRef.current?.offsetHeight || 160
    const estH = Math.min(measuredH, maxH)

    // Prefer right-aligned to the icon, flip cleanly if near left/right edge
    let left = rect.right - popW
    if (left < margin) {
      left = rect.left
    }
    if (left + popW > vw - margin) {
      left = Math.max(margin, vw - margin - popW)
    }

    let top = rect.bottom + 6
    if (top + estH > vh - margin && rect.top - estH - 6 >= margin) {
      top = rect.top - estH - 6
    } else if (top + estH > vh - margin) {
      top = Math.max(margin, vh - margin - estH)
    }

    setPos({ top, left, maxWidth: popW, maxHeight: maxH })
  }

  useLayoutEffect(() => {
    if (!open) return
    recalcPosition()
    const raf = window.requestAnimationFrame(() => recalcPosition())
    return () => window.cancelAnimationFrame(raf)
  }, [open])

  useEffect(() => {
    if (!open) return
    const onOutside = (e: MouseEvent) => {
      const t = e.target as Node
      if (btnRef.current?.contains(t)) return
      if (dialogRef.current?.contains(t)) return
      setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    const onRelayout = () => recalcPosition()
    window.addEventListener('mousedown', onOutside)
    window.addEventListener('keydown', onKey)
    window.addEventListener('resize', onRelayout)
    window.addEventListener('scroll', onRelayout, true)
    return () => {
      window.removeEventListener('mousedown', onOutside)
      window.removeEventListener('keydown', onKey)
      window.removeEventListener('resize', onRelayout)
      window.removeEventListener('scroll', onRelayout, true)
    }
  }, [open])

  const toneClass =
    tone === 'warn'
      ? 'text-[#F59E0B] border-[#F59E0B]/45 bg-[#F59E0B]/10 hover:bg-[#F59E0B]/20'
      : tone === 'accent'
        ? 'text-[#00FFFF] border-[#00FFFF]/45 bg-[#00FFFF]/10 hover:bg-[#00FFFF]/20'
        : 'text-[#94A3B8] border-[#475569]/60 bg-white/[0.03] hover:text-[#F8FAFC] hover:border-[#94A3B8]'

  const dimPx = size === 'sm' ? 20 : 17

  return (
    <div className="relative inline-flex items-center shrink-0">
      <Tooltip content={hint || heading} side={side}>
        <button
          ref={btnRef}
          type="button"
          aria-label={`Информация: ${heading}`}
          aria-expanded={open}
          onClick={(e) => {
            e.stopPropagation()
            setOpen((v) => !v)
          }}
          style={{ width: dimPx, height: dimPx }}
          className={`inline-flex items-center justify-center rounded-full border transition-colors shrink-0 p-0 leading-none ${toneClass}`}
        >
          {/* Single crisp pixel-aligned geometric "i" glyph (no nested circle-in-circle distortion) */}
          <svg
            viewBox="0 0 16 16"
            width={dimPx - 2}
            height={dimPx - 2}
            aria-hidden="true"
            className="block shrink-0"
          >
            <circle cx="8" cy="4.6" r="1.15" fill="currentColor" />
            <rect x="7.1" y="7.1" width="1.8" height="4.9" rx="0.9" fill="currentColor" />
          </svg>
        </button>
      </Tooltip>

      {open &&
        createPortal(
          <div
            ref={dialogRef}
            role="dialog"
            aria-label={heading}
            onClick={(e) => e.stopPropagation()}
            style={{ top: pos.top, left: pos.left, width: pos.maxWidth, maxHeight: pos.maxHeight }}
            className="fixed z-[120] overflow-y-auto rounded-xl bg-[#11151C] border border-white/15 shadow-[0_12px_36px_rgba(0,0,0,0.82)] p-3 text-left space-y-1.5 vt-modal-enter"
          >
            <div className="flex items-start justify-between gap-2">
              <span className="text-[11px] font-semibold text-[#F8FAFC] leading-snug">{heading}</span>
              <button
                type="button"
                aria-label="Закрыть подсказку"
                onClick={() => setOpen(false)}
                className="p-0.5 rounded text-[#64748B] hover:text-[#F8FAFC] shrink-0"
              >
                <X className="w-3 h-3" strokeWidth={1.8} />
              </button>
            </div>
            <p className="text-[11px] text-[#CBD5E1] leading-relaxed whitespace-pre-line">{body}</p>
          </div>,
          document.body,
        )}
    </div>
  )
}
