import React, { useEffect, useRef, useState } from 'react'
import { Info, X } from 'lucide-react'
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
  const wrapRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    if (!open) return
    const onOutside = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setOpen(false)
      }
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    window.addEventListener('mousedown', onOutside)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('mousedown', onOutside)
      window.removeEventListener('keydown', onKey)
    }
  }, [open])

  const toneClass =
    tone === 'warn'
      ? 'text-[#F59E0B] border-[#F59E0B]/35 bg-[#F59E0B]/10 hover:bg-[#F59E0B]/20'
      : tone === 'accent'
        ? 'text-[#00FFFF] border-[#00FFFF]/35 bg-[#00FFFF]/10 hover:bg-[#00FFFF]/20'
        : 'text-[#94A3B8] border-white/15 bg-white/[0.04] hover:text-[#F8FAFC] hover:border-white/30'

  const btnDim = size === 'sm' ? 'w-5 h-5' : 'w-4 h-4'
  const iconDim = size === 'sm' ? 'w-3 h-3' : 'w-2.5 h-2.5'

  return (
    <div ref={wrapRef} className="relative inline-flex items-center">
      <Tooltip content={hint || heading} side={side}>
        <button
          type="button"
          aria-label={`Информация: ${heading}`}
          aria-expanded={open}
          onClick={(e) => {
            e.stopPropagation()
            setOpen((v) => !v)
          }}
          className={`inline-flex items-center justify-center rounded-full border transition-colors shrink-0 ${btnDim} ${toneClass}`}
        >
          <Info className={iconDim} strokeWidth={2} />
        </button>
      </Tooltip>

      {open && (
        <div
          role="dialog"
          aria-label={heading}
          onClick={(e) => e.stopPropagation()}
          className="absolute right-0 top-full mt-1.5 z-50 w-72 max-w-[82vw] rounded-xl bg-[#11151C] border border-white/15 shadow-[0_12px_36px_rgba(0,0,0,0.75)] p-3 text-left space-y-1.5 vt-modal-enter"
        >
          <div className="flex items-start justify-between gap-2">
            <span className="text-[11px] font-semibold text-[#F8FAFC] leading-snug">{heading}</span>
            <button
              type="button"
              aria-label="Закрыть подсказку"
              onClick={() => setOpen(false)}
              className="p-0.5 rounded text-[#64748B] hover:text-[#F8FAFC]"
            >
              <X className="w-3 h-3" strokeWidth={1.8} />
            </button>
          </div>
          <p className="text-[11px] text-[#CBD5E1] leading-relaxed whitespace-pre-line">{body}</p>
        </div>
      )}
    </div>
  )
}
