import { create } from 'zustand'

export type ToastKind = 'success' | 'error' | 'warn' | 'info' | 'copy'
export type ToastPosition = 'bottom-right' | 'top-right' | 'bottom-left' | 'top-left'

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
  position: ToastPosition
  defaultDurationSec: number
  setPreferences: (position?: string, durationSec?: number) => void
  push: (input: ToastInput) => string
  dismiss: (id: string) => void
  clear: () => void
}

let toastSeq = 0
const timers = new Map<string, number>()

function normalizePosition(raw?: string): ToastPosition {
  switch ((raw || '').toLowerCase()) {
    case 'top-right':
    case 'bottom-left':
    case 'top-left':
    case 'bottom-right':
      return raw!.toLowerCase() as ToastPosition
    default:
      return 'bottom-right'
  }
}

function defaultDurationFor(kind: ToastKind, baseSec: number): number {
  const clamped = Math.max(2, Math.min(10, baseSec || 4)) * 1000
  switch (kind) {
    case 'error':
      return Math.max(6000, clamped * 2)
    case 'copy':
      return 2000
    default:
      return clamped
  }
}

export const useToastStore = create<ToastStore>((set, get) => ({
  items: [],
  position: 'bottom-right',
  defaultDurationSec: 4,

  setPreferences: (position, durationSec) => {
    set((s) => ({
      position: position ? normalizePosition(position) : s.position,
      defaultDurationSec:
        typeof durationSec === 'number' && durationSec >= 2 && durationSec <= 10
          ? Math.round(durationSec)
          : s.defaultDurationSec,
    }))
  },

  push: (input) => {
    toastSeq += 1
    const id = `vt-toast-${toastSeq}-${Date.now()}`
    const durationMs = input.durationMs ?? defaultDurationFor(input.kind, get().defaultDurationSec)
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
