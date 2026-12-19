import { create } from 'zustand'

export type ToastKind = 'success' | 'error' | 'warn' | 'info' | 'copy'

export interface ToastAction {
  label: string
  onClick: () => void
}

export interface ToastItem {
  id: string
  kind: ToastKind
  title?: string
  message: string
  durationMs: number
  action?: ToastAction
  createdAt: number
}

interface ToastInput {
  kind: ToastKind
  title?: string
  message: string
  durationMs?: number
  action?: ToastAction
}

interface ToastStore {
  items: ToastItem[]
  push: (input: ToastInput) => string
  dismiss: (id: string) => void
  clear: () => void
}

let toastSeq = 0
const timers = new Map<string, number>()

function defaultDurationFor(kind: ToastKind): number {
  switch (kind) {
    case 'error':
      return 8000
    case 'copy':
      return 2000
    default:
      return 4000
  }
}

export const useToastStore = create<ToastStore>((set, get) => ({
  items: [],

  push: (input) => {
    toastSeq += 1
    const id = `vt-toast-${toastSeq}-${Date.now()}`
    const durationMs = input.durationMs ?? defaultDurationFor(input.kind)
    const item: ToastItem = {
      id,
      kind: input.kind,
      title: input.title,
      message: input.message,
      durationMs,
      action: input.action,
      createdAt: Date.now(),
    }

    set((s) => {
      // Keep max 3 stacked toasts; evict oldest when overflowed
      const next = [...s.items, item]
      while (next.length > 3) {
        const evicted = next.shift()
        if (evicted && timers.has(evicted.id)) {
          window.clearTimeout(timers.get(evicted.id))
          timers.delete(evicted.id)
        }
      }
      return { items: next }
    })

    if (durationMs > 0) {
      const t = window.setTimeout(() => {
        timers.delete(id)
        get().dismiss(id)
      }, durationMs)
      timers.set(id, t)
    }

    return id
  },

  dismiss: (id) => {
    if (timers.has(id)) {
      window.clearTimeout(timers.get(id))
      timers.delete(id)
    }
    set((s) => ({ items: s.items.filter((x) => x.id !== id) }))
  },

  clear: () => {
    for (const t of timers.values()) window.clearTimeout(t)
    timers.clear()
    set({ items: [] })
  },
}))

export function pushToast(input: ToastInput): string {
  return useToastStore.getState().push(input)
}
