import React, { useEffect, useRef, useState } from 'react'
import { GetCustomWallpaperDataURLByID } from '../../wailsjs/valtis-next/backend/core/coreservice'
import {
  getWallpaperThumbUrl,
  isCustomWallpaperId,
  loadWallpaperFullUrl,
  WALLPAPER_BY_ID,
} from '../data/wallpapers'
import { useAppearanceStore } from '../stores/useAppearanceStore'
import { isProceduralWallpaper, renderProceduralWallpaper } from '../utils/proceduralWallpapers'

/**
 * Single application-level wallpaper compositing stage (L1-L3).
 * Strict performance & visual stability discipline (Codex gpt-6.3-astra audit #13):
 * - At most 1 decoded full-res WebP or 1 static procedural canvas active in steady state.
 * - Procedural 8K canvases render ONCE on selection or debounced resize (0 RAF/s idle).
 * - Previous valid visual (or instant thumbnail) stays mounted during async decode so there is ZERO blank flash.
 * - Decode failures preserve the previous valid visual instead of committing broken URLs.
 */
export const WallpaperStage: React.FC = () => {
  const wallpaperEnabled = useAppearanceStore((s) => Boolean(s.appearance.wallpaperEnabled))
  const wallpaperId = useAppearanceStore((s) => s.appearance.wallpaperId || 'valtis-obsidian-peaks')
  const customWallpaperName = useAppearanceStore((s) => s.appearance.customWallpaperName || '')
  const wallpaperBlur = useAppearanceStore((s) => s.appearance.wallpaperBlur ?? 2)
  const performanceMode = useAppearanceStore((s) => Boolean(s.appearance.wallpaperPerformanceMode))

  const effectiveActive = wallpaperEnabled && Boolean(wallpaperId) && wallpaperId !== 'none'

  const [committedKind, setCommittedKind] = useState<'none' | 'raster' | 'procedural'>(() =>
    !effectiveActive ? 'none' : isProceduralWallpaper(wallpaperId) ? 'procedural' : 'raster',
  )
  const [committedProcId, setCommittedProcId] = useState<string>(() =>
    effectiveActive && isProceduralWallpaper(wallpaperId) ? wallpaperId : '',
  )
  const [activeSrc, setActiveSrc] = useState<string>(() =>
    effectiveActive && !isProceduralWallpaper(wallpaperId) && !isCustomWallpaperId(wallpaperId)
      ? getWallpaperThumbUrl(wallpaperId)
      : '',
  )
  const [activePosition, setActivePosition] = useState<string>(
    () => WALLPAPER_BY_ID[wallpaperId]?.position || '50% 50%',
  )
  const [fading, setFading] = useState<boolean>(false)
  const loadSeqRef = useRef(0)
  const activeDecodeImgRef = useRef<HTMLImageElement | null>(null)
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const stageRef = useRef<HTMLDivElement | null>(null)

  const isProc = isProceduralWallpaper(wallpaperId)

  // Raster, Procedural & Custom wallpaper serialized loader with zero blank transition
  useEffect(() => {
    const seq = ++loadSeqRef.current

    // Cancel any obsolete inflight offscreen decode immediately
    if (activeDecodeImgRef.current) {
      activeDecodeImgRef.current.src = ''
      activeDecodeImgRef.current = null
    }

    if (!effectiveActive) {
      setCommittedKind('none')
      setActiveSrc('')
      setFading(false)
      return
    }

    if (isProc) {
      setCommittedProcId(wallpaperId)
      setCommittedKind('procedural')
      setActiveSrc('')
      setFading(false)
      return
    }

    let cancelled = false
    const nextPos = WALLPAPER_BY_ID[wallpaperId]?.position || '50% 50%'

    // Show tiny instant thumbnail preview immediately ONLY when switching from 'none' so there is never a black gap
    if (committedKind === 'none' && !isCustomWallpaperId(wallpaperId)) {
      const thumb = getWallpaperThumbUrl(wallpaperId)
      if (thumb) {
        setActiveSrc(thumb)
        setActivePosition(nextPos)
        setCommittedKind('raster')
      }
    }

    const resolveSrc = async () => {
      try {
        let nextUrl = ''
        if (isCustomWallpaperId(wallpaperId)) {
          nextUrl = (await GetCustomWallpaperDataURLByID(wallpaperId).catch(() => '')) || ''
        } else {
          nextUrl = await loadWallpaperFullUrl(wallpaperId)
        }
        if (cancelled || loadSeqRef.current !== seq || !nextUrl) {
          return
        }

        // Pre-decode offscreen before swapping; abort commit on decode error to preserve previous valid visual
        const img = new Image()
        activeDecodeImgRef.current = img
        img.decoding = 'async'
        img.src = nextUrl
        try {
          if (typeof img.decode === 'function') {
            await img.decode()
          }
        } catch {
          if (activeDecodeImgRef.current === img) activeDecodeImgRef.current = null
          return
        }
        if (activeDecodeImgRef.current === img) activeDecodeImgRef.current = null
        if (cancelled || loadSeqRef.current !== seq) return

        setFading(true)
        window.requestAnimationFrame(() => {
          if (cancelled || loadSeqRef.current !== seq) return
          setActiveSrc(nextUrl)
          setActivePosition(nextPos)
          setCommittedKind('raster')
          window.requestAnimationFrame(() => {
            if (!cancelled && loadSeqRef.current === seq) {
              setFading(false)
            }
          })
        })
      } catch {
        if (!cancelled && loadSeqRef.current === seq) {
          setFading(false)
        }
      }
    }

    void resolveSrc()

    return () => {
      cancelled = true
      if (activeDecodeImgRef.current) {
        activeDecodeImgRef.current.src = ''
        activeDecodeImgRef.current = null
      }
    }
  }, [effectiveActive, wallpaperId, customWallpaperName, isProc])

  // Infinite-resolution procedural 8K canvas renderer (0 RAF/s idle, debounced ResizeObserver)
  useEffect(() => {
    if (committedKind !== 'procedural' || !committedProcId) return
    const canvas = canvasRef.current
    const host = stageRef.current
    if (!canvas || !host) return

    let resizeTimer: number | null = null
    const paint = () => {
      const w = Math.max(320, Math.round(host.clientWidth || window.innerWidth))
      const h = Math.max(240, Math.round(host.clientHeight || window.innerHeight))
      renderProceduralWallpaper(canvas, committedProcId, w, h, performanceMode ? 1 : 2)
    }

    paint()
    const ro = new ResizeObserver(() => {
      if (resizeTimer !== null) window.clearTimeout(resizeTimer)
      resizeTimer = window.setTimeout(() => {
        resizeTimer = null
        paint()
      }, 150)
    })
    ro.observe(host)

    return () => {
      ro.disconnect()
      if (resizeTimer !== null) window.clearTimeout(resizeTimer)
    }
  }, [committedKind, committedProcId, performanceMode])

  if (committedKind === 'none') {
    return null
  }

  const blurPx = performanceMode ? 0 : Math.max(0, Math.min(20, wallpaperBlur || 0))
  const filterStyle = blurPx > 0 ? `blur(${blurPx}px)` : undefined
  const scaleTransform = blurPx > 0 ? 'scale(1.04)' : undefined

  if (committedKind === 'procedural') {
    return (
      <div ref={stageRef} aria-hidden="true" className="vt-wallpaper">
        <canvas
          ref={canvasRef}
          className="vt-wallpaper-img"
          style={{
            filter: filterStyle,
            transform: scaleTransform,
          }}
        />
      </div>
    )
  }

  if (!activeSrc) {
    return null
  }

  return (
    <div
      aria-hidden="true"
      className="vt-wallpaper"
      style={{
        ['--vt-wallpaper-position' as string]: activePosition,
      }}
    >
      <img
        src={activeSrc}
        alt=""
        decoding="async"
        draggable={false}
        style={{
          objectPosition: activePosition,
          filter: filterStyle,
          transform: scaleTransform,
          opacity: fading ? 0.25 : 1,
        }}
        className="vt-wallpaper-img"
      />
    </div>
  )
}
