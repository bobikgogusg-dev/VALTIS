import React, { useCallback, useEffect, useId, useRef, useState } from 'react'
import { createPortal } from 'react-dom'

interface TooltipProps {
  content?: React.ReactNode
  shortcut?: string
  side?: 'top' | 'bottom' | 'left' | 'right'
  delayMs?: number
  disabled?: boolean
  children: React.ReactElement
}

export const Tooltip: React.FC<TooltipProps> = ({
  content,
  shortcut,
  side = 'top',
  delayMs = 300,
  disabled = false,
  children,
}) => {
  const [open, setOpen] = useState(false)
  const [coords, setCoords] = useState<{ top: number; left: number; actualSide: 'top' | 'bottom' | 'left' | 'right' } | null>(null)
  const triggerRef = useRef<HTMLElement | null>(null)
  const timerRef = useRef<number | null>(null)
  const tipId = useId()

  const hasContent = Boolean(content) && !disabled

  const computePos = useCallback(() => {
    const el = triggerRef.current
    if (!el) return
    const rect = el.getBoundingClientRect()
    const vw = window.innerWidth
    const vh = window.innerHeight

    let actualSide = side
    if (side === 'top' && rect.top < 54) actualSide = 'bottom'
    if (side === 'bottom' && vh - rect.bottom < 54) actualSide = 'top'
    if (side === 'left' && rect.left < 180) actualSide = 'right'
    if (side === 'right' && vw - rect.right < 180) actualSide = 'left'

    const gap = 8
    let top = rect.top - gap
    let left = rect.left + rect.width / 2

    if (actualSide === 'bottom') {
      top = rect.bottom + gap
      left = rect.left + rect.width / 2
    } else if (actualSide === 'left') {
      top = rect.top + rect.height / 2
      left = rect.left - gap
    } else if (actualSide === 'right') {
      top = rect.top + rect.height / 2
      left = rect.right + gap
    }

    // Clamp horizontally for top/bottom and vertically for left/right so tall tooltips never clip offscreen
    if (actualSide === 'top' || actualSide === 'bottom') {
      left = Math.max(96, Math.min(vw - 96, left))
    } else {
      top = Math.max(48, Math.min(vh - 48, top))
    }

    setCoords({ top, left, actualSide })
  }, [side])

  const listenersRef = useRef<AbortController | null>(null)

  const handleClose = useCallback(() => {
    listenersRef.current?.abort()
    listenersRef.current = null
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current)
      timerRef.current = null
    }
    setOpen(false)
  }, [])

  useEffect(() => {
    if (!hasContent) handleClose()
    return () => {
      listenersRef.current?.abort()
      listenersRef.current = null
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
        timerRef.current = null
      }
    }
  }, [hasContent, handleClose])

  const handleOpen = (immediate = false) => {
    if (!hasContent) return
    handleClose()
    const controller = new AbortController()
    listenersRef.current = controller
    const opts: AddEventListenerOptions = { capture: true, signal: controller.signal }
    window.addEventListener(
      'keydown',
      (e) => {
        if (e.key === 'Escape') handleClose()
      },
      opts,
    )
    for (const type of ['pointerdown', 'click', 'scroll', 'resize', 'blur']) {
      window.addEventListener(type, handleClose, opts)
    }
    const show = () => {
      timerRef.current = null
      if (controller.signal.aborted || !triggerRef.current) return
      computePos()
      setOpen(true)
    }
    if (immediate || delayMs <= 0) {
      show()
      return
    }
    timerRef.current = window.setTimeout(show, delayMs)
  }

  if (!hasContent) {
    return children
  }

  const childProps = children.props as Record<string, unknown>

  const cloned = React.cloneElement(children, {
    ref: (node: HTMLElement | null) => {
      triggerRef.current = node
      const origRef = (children as unknown as { ref?: React.Ref<HTMLElement> }).ref
      if (typeof origRef === 'function') origRef(node)
      else if (origRef && typeof origRef === 'object') {
        ;(origRef as React.MutableRefObject<HTMLElement | null>).current = node
      }
    },
    'aria-describedby': open ? tipId : childProps['aria-describedby'],
    onMouseEnter: (e: React.MouseEvent) => {
      ;(childProps.onMouseEnter as ((ev: React.MouseEvent) => void) | undefined)?.(e)
      handleOpen(false)
    },
    onMouseLeave: (e: React.MouseEvent) => {
      ;(childProps.onMouseLeave as ((ev: React.MouseEvent) => void) | undefined)?.(e)
      handleClose()
    },
    onFocus: (e: React.FocusEvent) => {
      ;(childProps.onFocus as ((ev: React.FocusEvent) => void) | undefined)?.(e)
      // Open on keyboard focus (:focus-visible) ONLY so clicking a button with mouse never sticks tooltip open!
      if (e.currentTarget.matches(':focus-visible')) {
        handleOpen(true)
      }
    },
    onBlur: (e: React.FocusEvent) => {
      ;(childProps.onBlur as ((ev: React.FocusEvent) => void) | undefined)?.(e)
      handleClose()
    },
    onMouseDown: (e: React.MouseEvent) => {
      ;(childProps.onMouseDown as ((ev: React.MouseEvent) => void) | undefined)?.(e)
      handleClose()
    },
  })

  const transformForSide = (s: 'top' | 'bottom' | 'left' | 'right') => {
    switch (s) {
      case 'top':
        return 'translate(-50%, -100%)'
      case 'bottom':
        return 'translate(-50%, 0)'
      case 'left':
        return 'translate(-100%, -50%)'
      case 'right':
        return 'translate(0, -50%)'
    }
  }

  return (
    <>
      {cloned}
      {open &&
        coords &&
        createPortal(
          <div
            id={tipId}
            role="tooltip"
            style={{
              position: 'fixed',
              top: coords.top,
              left: coords.left,
              transform: transformForSide(coords.actualSide),
              zIndex: 90,
            }}
            className="pointer-events-none max-w-[300px] px-2.5 py-1.5 rounded-md bg-[#1E1E1E] border border-[#262626] text-[#EDEDED] text-[12px] leading-snug shadow-[0_10px_28px_rgba(0,0,0,0.65)] vt-tooltip-enter"
          >
            <div className="flex items-center gap-2 whitespace-pre-line break-words">
              <span>{content}</span>
              {shortcut && (
                <kbd className="shrink-0 px-1.5 py-0.5 rounded bg-[#141414] border border-[#262626] font-mono text-[10px] text-[#94A3B8]">
                  {shortcut}
                </kbd>
              )}
            </div>
            {/* Directional arrow */}
            {coords.actualSide === 'top' && (
              <span
                aria-hidden="true"
                className="absolute left-1/2 -bottom-[4.5px] -translate-x-1/2 w-2 h-2 rotate-45 bg-[#1E1E1E] border-r border-b border-[#262626]"
              />
            )}
            {coords.actualSide === 'bottom' && (
              <span
                aria-hidden="true"
                className="absolute left-1/2 -top-[4.5px] -translate-x-1/2 w-2 h-2 rotate-45 bg-[#1E1E1E] border-l border-t border-[#262626]"
              />
            )}
            {coords.actualSide === 'left' && (
              <span
                aria-hidden="true"
                className="absolute -right-[4.5px] top-1/2 -translate-y-1/2 w-2 h-2 rotate-45 bg-[#1E1E1E] border-r border-t border-[#262626]"
              />
            )}
            {coords.actualSide === 'right' && (
              <span
                aria-hidden="true"
                className="absolute -left-[4.5px] top-1/2 -translate-y-1/2 w-2 h-2 rotate-45 bg-[#1E1E1E] border-l border-b border-[#262626]"
              />
            )}
          </div>,
          document.body,
        )}
    </>
  )
}
