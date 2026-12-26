import React from 'react'
import { AlertTriangle, Check, CheckCircle2, Info, X, XCircle } from 'lucide-react'
import { useToastStore, type ToastKind, type ToastPosition } from '../stores/useToastStore'

function renderIcon(kind: ToastKind) {
  switch (kind) {
    case 'success':
      return <CheckCircle2 className="w-4 h-4 text-[#22C55E] shrink-0 mt-0.5" strokeWidth={1.7} />
    case 'error':
      return <XCircle className="w-4 h-4 text-[#EF4444] shrink-0 mt-0.5" strokeWidth={1.7} />
    case 'warn':
      return <AlertTriangle className="w-4 h-4 text-[#F59E0B] shrink-0 mt-0.5" strokeWidth={1.7} />
    case 'copy':
      return <Check className="w-4 h-4 text-[var(--valtis-primary)] shrink-0 mt-0.5" strokeWidth={1.9} />
    default:
      return <Info className="w-4 h-4 text-[var(--valtis-primary)] shrink-0 mt-0.5" strokeWidth={1.7} />
  }
}

function positionClasses(pos: ToastPosition): string {
  switch (pos) {
    case 'top-right':
      return 'top-14 right-4'
    case 'top-left':
      return 'top-14 left-4'
    case 'bottom-left':
      return 'bottom-8 left-4'
    default:
      return 'bottom-8 right-4'
  }
}

export const Toaster: React.FC = () => {
  const items = useToastStore((s) => s.items)
  const position = useToastStore((s) => s.position)
  const dismiss = useToastStore((s) => s.dismiss)

  if (items.length === 0) return null

  return (
    <div
      aria-live="polite"
      aria-atomic="false"
      className={`fixed ${positionClasses(position)} z-[85] flex flex-col gap-2 w-[348px] max-w-[calc(100vw-2rem)] pointer-events-none`}
    >
      {items.map((item) => (
        <div
          key={item.id}
          role="status"
          className="pointer-events-auto vt-toast-enter rounded-lg bg-[#1E1E1E] border border-[#262626] shadow-[0_12px_32px_rgba(0,0,0,0.65)] px-3 py-2.5 flex items-start gap-2.5 text-xs text-[#EDEDED]"
        >
          {renderIcon(item.kind)}

          <div className="min-w-0 flex-1 space-y-1">
            {item.title && <div className="font-semibold text-[#F8FAFC] leading-tight">{item.title}</div>}
            <div className="text-[#CBD5E1] leading-snug break-words">{item.message}</div>
            {item.action && (
              <div className="pt-0.5">
                <button
                  type="button"
                  onClick={() => {
                    item.action?.onClick()
                    dismiss(item.id)
                  }}
                  className="px-2 py-0.5 rounded bg-[#141414] hover:bg-[#262626] border border-[#262626] text-[var(--valtis-primary)] font-mono text-[11px] transition-colors"
                >
                  {item.action.label}
                </button>
              </div>
            )}
          </div>

          <button
            type="button"
            aria-label="Закрыть уведомление"
            onClick={() => dismiss(item.id)}
            className="p-0.5 rounded text-[#8A8A8A] hover:text-[#EDEDED] hover:bg-[#262626] transition-colors shrink-0"
          >
            <X className="w-3.5 h-3.5" strokeWidth={1.6} />
          </button>
        </div>
      ))}
    </div>
  )
}
