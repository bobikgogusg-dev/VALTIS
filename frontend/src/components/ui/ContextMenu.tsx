import React, { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'

export interface ContextMenuItem {
  id: string
  label?: string
  icon?: React.ReactNode
  shortcut?: string
  danger?: boolean
  disabled?: boolean
  separator?: boolean
  onSelect?: () => void
}

interface ContextMenuProps {
  open: boolean
  x: number
  y: number
  items: ContextMenuItem[]
  onClose: () => void
}

export const ContextMenu: React.FC<ContextMenuProps> = ({ open, x, y, items, onClose }) => {
  const menuRef = useRef<HTMLDivElement | null>(null)
  const [pos, setPos] = useState({ left: x, top: y })
  const [focusIdx, setFocusIdx] = useState(-1)

  const actionableIndices = useMemo(
    () => items.map((it, idx) => (!it.separator && !it.disabled ? idx : -1)).filter((i) => i >= 0),
    [items],
  )

  useEffect(() => {
    if (!open) return
    setFocusIdx(-1)
    const vw = window.innerWidth
    const vh = window.innerHeight
    const estW = 220
    const estH = Math.min(360, items.length * 32 + 12)
    setPos({
      left: Math.max(8, Math.min(x, vw - estW - 8)),
      top: Math.max(8, Math.min(y, vh - estH - 8)),
    })

    // Refine exact position after paint
    const raf = window.requestAnimationFrame(() => {
      const el = menuRef.current
      if (!el) return
      const rect = el.getBoundingClientRect()
      setPos({
        left: Math.max(8, Math.min(x, vw - rect.width - 8)),
        top: Math.max(8, Math.min(y, vh - rect.height - 8)),
      })
      el.focus()
    })
    return () => window.cancelAnimationFrame(raf)
  }, [open, x, y, items.length])

  useEffect(() => {
    if (!open) return
    const handlePointerDown = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        onClose()
      }
    }
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        onClose()
        return
      }
      if (e.key === 'ArrowDown') {
        e.preventDefault()
        if (actionableIndices.length === 0) return
        const cur = actionableIndices.indexOf(focusIdx)
        const next = actionableIndices[(cur + 1) % actionableIndices.length]
        setFocusIdx(next)
        return
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault()
        if (actionableIndices.length === 0) return
        const cur = actionableIndices.indexOf(focusIdx)
        const next = actionableIndices[(cur - 1 + actionableIndices.length) % actionableIndices.length]
        setFocusIdx(next)
        return
      }
      if (e.key === 'Enter' && focusIdx >= 0) {
        e.preventDefault()
        const item = items[focusIdx]
        if (item && !item.disabled && item.onSelect) {
          onClose()
          item.onSelect()
        }
      }
    }
    const handleScroll = (e: Event) => {
      if (menuRef.current && e.target instanceof Node && menuRef.current.contains(e.target)) return
      onClose()
    }
    window.addEventListener('mousedown', handlePointerDown, true)
    window.addEventListener('keydown', handleKeyDown)
    window.addEventListener('wheel', handleScroll, { passive: true })
    return () => {
      window.removeEventListener('mousedown', handlePointerDown, true)
      window.removeEventListener('keydown', handleKeyDown)
      window.removeEventListener('wheel', handleScroll)
    }
  }, [open, onClose, items, focusIdx, actionableIndices])

  if (!open) return null

  return createPortal(
    <div
      ref={menuRef}
      role="menu"
      tabIndex={-1}
      style={{ position: 'fixed', left: pos.left, top: pos.top, zIndex: 95 }}
      onContextMenu={(e) => e.preventDefault()}
      className="min-w-[208px] py-1 rounded-lg bg-[#1E1E1E] border border-[#262626] shadow-[0_14px_36px_rgba(0,0,0,0.72)] text-xs focus:outline-none vt-modal-enter"
    >
      {items.map((item, idx) => {
        if (item.separator) {
          return <div key={item.id} role="separator" className="my-1 border-t border-[#262626]" />
        }
        const isFocused = idx === focusIdx
        return (
          <button
            key={item.id}
            type="button"
            role="menuitem"
            disabled={item.disabled}
            onMouseEnter={() => !item.disabled && setFocusIdx(idx)}
            onClick={(e) => {
              e.stopPropagation()
              if (item.disabled) return
              onClose()
              item.onSelect?.()
            }}
            className={`w-full px-3 py-1.5 text-left flex items-center justify-between gap-3 transition-colors duration-100 ${
              item.disabled
                ? 'opacity-45 cursor-not-allowed text-[#8A8A8A]'
                : item.danger
                  ? isFocused
                    ? 'bg-[#EF4444]/15 text-[#FCA5A5]'
                    : 'text-[#EF4444] hover:bg-[#EF4444]/15'
                  : isFocused
                    ? 'bg-[#2A2A2A] text-[#FFFFFF]'
                    : 'text-[#EDEDED] hover:bg-[#2A2A2A]'
            }`}
          >
            <span className="flex items-center gap-2 min-w-0">
              {item.icon && <span className="shrink-0 opacity-85">{item.icon}</span>}
              <span className="truncate">{item.label}</span>
            </span>
            {item.shortcut && (
              <span className="shrink-0 font-mono text-[10px] text-[#8A8A8A]">{item.shortcut}</span>
            )}
          </button>
        )
      })}
    </div>,
    document.body,
  )
}
