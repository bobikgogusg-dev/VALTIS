import React, { useEffect, useRef } from 'react'
import { AlertTriangle } from 'lucide-react'
import { TactileButton } from './ui/Controls'

interface ConfirmModalProps {
  open: boolean
  heading: string
  description: string
  confirmLabel: string
  cancelLabel?: string
  danger?: boolean
  onConfirm: () => void
  onCancel: () => void
}

export const ConfirmModal: React.FC<ConfirmModalProps> = ({
  open,
  heading,
  description,
  confirmLabel,
  cancelLabel = 'Отмена',
  danger = true,
  onConfirm,
  onCancel,
}) => {
  const cancelRef = useRef<HTMLButtonElement | null>(null)

  useEffect(() => {
    if (!open) return
    const raf = window.requestAnimationFrame(() => cancelRef.current?.focus())
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        onCancel()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => {
      window.cancelAnimationFrame(raf)
      window.removeEventListener('keydown', onKey)
    }
  }, [open, onCancel])

  if (!open) return null

  return (
    <div
      className="fixed inset-0 z-[94] bg-black/70 flex items-center justify-center p-4"
      onClick={onCancel}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={heading}
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-[400px] rounded-xl bg-[#141414] border border-[#262626] shadow-[0_20px_54px_rgba(0,0,0,0.85)] p-5 space-y-4 vt-modal-enter"
      >
        <div className="flex items-start gap-3">
          <div className="w-8 h-8 rounded-lg bg-[#EF4444]/10 border border-[#EF4444]/35 flex items-center justify-center shrink-0">
            <AlertTriangle className="w-4 h-4 text-[#EF4444]" strokeWidth={1.7} />
          </div>
          <div className="space-y-1 min-w-0">
            <h3 className="text-sm font-semibold text-[#F8FAFC]">{heading}</h3>
            <p className="text-xs text-[#94A3B8] leading-relaxed">{description}</p>
          </div>
        </div>

        <div className="flex items-center justify-end gap-2 pt-1">
          <TactileButton ref={cancelRef} variant="secondary" size="sm" onClick={onCancel}>
            {cancelLabel}
          </TactileButton>
          <TactileButton variant={danger ? 'danger' : 'primary'} size="sm" onClick={onConfirm}>
            {confirmLabel}
          </TactileButton>
        </div>
      </div>
    </div>
  )
}
