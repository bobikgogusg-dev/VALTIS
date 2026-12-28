import React, { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import {
  Box,
  Crosshair,
  Globe2,
  Layers,
  Map as MapIcon,
  Minus,
  Moon,
  Plus,
  RotateCcw,
  Sun,
  X,
} from 'lucide-react'
import { Tooltip } from './ui/Tooltip'
import {
  InteractiveMapCanvas,
  ORIGIN_GEO,
  formatDistanceKm,
  getCachedHighResAtlas,
  getTierColors,
  type CountryMeta,
  type CountryNodeSummary,
  type MapCanvasHandle,
  type MapHoverInfo,
} from './RouteMapStage'

export interface FullMapModalProps {
  open: boolean
  onClose: () => void
  mode: '3d' | '2d'
  onModeChange: (mode: '3d' | '2d') => void
  dayNight: boolean
  onToggleDayNight: () => void
  countryCode: string
  dest: CountryMeta
  serverName?: string
  latencyText?: string
  state: string
  distanceKm: number
  countryNodes: CountryNodeSummary[]
  onSelectCountry?: (countryCode: string) => void
}

export const FullMapModal: React.FC<FullMapModalProps> = ({
  open,
  onClose,
  mode,
  onModeChange,
  dayNight,
  onToggleDayNight,
  countryCode,
  dest,
  serverName,
  latencyText,
  state,
  distanceKm,
  countryNodes,
  onSelectCountry,
}) => {
  const canvasCtrlRef = useRef<MapCanvasHandle | null>(null)
  const closeBtnRef = useRef<HTMLButtonElement | null>(null)
  const [hoverInfo, setHoverInfo] = useState<MapHoverInfo | null>(null)
  const [zoomLevel, setZoomLevel] = useState<number>(1.0)
  const [highResLoaded, setHighResLoaded] = useState<boolean>(() => Boolean(getCachedHighResAtlas()))

  const isConnected = state === 'CONNECTED'
  const isConnecting = state === 'CONNECTING' || state === 'RECONNECTING'
  const hasRoute = Boolean(serverName)

  // Sort country pills: active country first, then best ping ascending, then node count
  const sortedPills = useMemo(() => {
    const arr = [...countryNodes]
    arr.sort((a, b) => {
      const aAct = hasRoute && a.iso2 === countryCode ? 0 : 1
      const bAct = hasRoute && b.iso2 === countryCode ? 0 : 1
      if (aAct !== bAct) return aAct - bAct
      const pa = a.bestPingMs ?? 999999
      const pb = b.bestPingMs ?? 999999
      if (pa !== pb) return pa - pb
      if (b.nodeCount !== a.nodeCount) return b.nodeCount - a.nodeCount
      return a.meta.label.localeCompare(b.meta.label, 'ru')
    })
    return arr
  }, [countryNodes, countryCode, hasRoute])

  // Codex #10: Separate initial focus & restore-on-close from keydown listener registration
  useEffect(() => {
    if (!open) return
    const prevFocused = document.activeElement as HTMLElement | null
    const raf = window.requestAnimationFrame(() => closeBtnRef.current?.focus())
    return () => {
      window.cancelAnimationFrame(raf)
      prevFocused?.focus?.()
    }
  }, [open])

  useEffect(() => {
    if (!open) return
    const onKeyDown = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        onClose()
      } else if (e.key === '+' || e.key === '=') {
        e.preventDefault()
        canvasCtrlRef.current?.zoomIn()
      } else if (e.key === '-' || e.key === '_') {
        e.preventDefault()
        canvasCtrlRef.current?.zoomOut()
      } else if (e.key === '0') {
        e.preventDefault()
        canvasCtrlRef.current?.resetView()
      }
    }
    window.addEventListener('keydown', onKeyDown, true)
    return () => {
      window.removeEventListener('keydown', onKeyDown, true)
    }
  }, [open, onClose])

  if (!open || typeof document === 'undefined') return null

  const handlePillClick = (iso2: string) => {
    canvasCtrlRef.current?.flyToCountry(iso2)
    onSelectCountry?.(iso2)
  }

  const maxZoom = mode === '3d' ? 3.8 : 6.0

  return createPortal(
    <div
      data-wails-no-drag=""
      style={{ ['--wails-draggable' as string]: 'no-drag' }}
      className="fixed inset-0 z-[80] bg-black/80 backdrop-blur-md flex items-center justify-center p-2 sm:p-4 select-none"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Интерактивная карта маршрута"
        onClick={(e) => e.stopPropagation()}
        className="w-full h-full rounded-2xl bg-[#0B0F16]/[0.95] border border-white/[0.11] shadow-[0_28px_84px_rgba(0,0,0,0.9)] flex flex-col overflow-hidden"
      >
        {/* Top Control Bar */}
        <div className="shrink-0 px-4 py-2.5 border-b border-white/[0.08] bg-white/[0.02] flex flex-wrap items-center justify-between gap-2.5">
          <div className="flex items-center gap-2.5 min-w-0">
            <div className="w-7 h-7 rounded-lg bg-white/[0.05] border border-white/[0.08] flex items-center justify-center shrink-0">
              {mode === '3d' ? (
                <Globe2 className="w-4 h-4 text-valtis-cyan" strokeWidth={1.7} />
              ) : (
                <MapIcon className="w-4 h-4 text-valtis-cyan" strokeWidth={1.7} />
              )}
            </div>
            <div className="min-w-0">
              <div className="flex items-center gap-2 min-w-0">
                <h2 className="text-xs sm:text-sm font-semibold text-[#F8FAFC] truncate">
                  Интерактивная карта маршрута
                </h2>
                {highResLoaded && (
                  <span className="shrink-0 px-1.5 py-0.5 rounded text-[9px] font-mono uppercase bg-valtis-cyan/[0.15] text-valtis-cyan border border-valtis-cyan/25">
                    50m HD
                  </span>
                )}
              </div>
              <div className="flex items-center gap-1.5 text-[11px] font-mono text-[var(--vt-fg-muted,#B8C6D8)] truncate">
                <span
                  className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                    isConnected ? 'bg-[#10B981]' : isConnecting ? 'bg-valtis-cyan' : 'bg-[#94A3B8]'
                  }`}
                />
                {hasRoute ? (
                  <>
                    <span className="truncate">
                      {ORIGIN_GEO.label} (RU) -&gt; {dest.label} ({countryCode})
                    </span>
                    <span className="text-white/25">·</span>
                    <span className="shrink-0 tabular-nums">{formatDistanceKm(distanceKm)}</span>
                    {latencyText && (
                      <>
                        <span className="text-white/25">·</span>
                        <span
                          className={`shrink-0 tabular-nums ${
                            isConnected ? 'text-[#34D399]' : 'text-[#E2E8F0]'
                          }`}
                        >
                          {latencyText}
                        </span>
                      </>
                    )}
                  </>
                ) : (
                  <span>Выберите сервер или страну на карте</span>
                )}
              </div>
            </div>
          </div>

          {/* Right Toolbar */}
          <div className="flex items-center gap-1.5 shrink-0">
            {/* 3D / 2D Segmented Toggle */}
            <div className="inline-flex items-center rounded-lg bg-black/40 border border-white/[0.08] p-0.5">
              <Tooltip content="Объемный 3D глобус" side="bottom">
                <button
                  type="button"
                  aria-label="Режим 3D глобуса"
                  aria-pressed={mode === '3d'}
                  onClick={() => onModeChange('3d')}
                  className={`vt-btn px-2 py-1 text-[11px] font-mono rounded-md ${
                    mode === '3d' ? 'vt-btn-accent-soft' : 'vt-btn-ghost text-[#B8C6D8]'
                  }`}
                >
                  <Box className="w-3.5 h-3.5" strokeWidth={1.7} />
                  <span>3D</span>
                </button>
              </Tooltip>
              <Tooltip content="Плоская 2D карта мира с границами" side="bottom">
                <button
                  type="button"
                  aria-label="Режим 2D карты"
                  aria-pressed={mode === '2d'}
                  onClick={() => onModeChange('2d')}
                  className={`vt-btn px-2 py-1 text-[11px] font-mono rounded-md ${
                    mode === '2d' ? 'vt-btn-accent-soft' : 'vt-btn-ghost text-[#B8C6D8]'
                  }`}
                >
                  <Layers className="w-3.5 h-3.5" strokeWidth={1.7} />
                  <span>2D</span>
                </button>
              </Tooltip>
            </div>

            {/* Day / Night Solar Terminator Toggle */}
            <Tooltip
              content={dayNight ? 'Отключить слой День/Ночь' : 'Показать реальную границу дня и ночи'}
              side="bottom"
            >
              <button
                type="button"
                aria-label="Переключить День и Ночь"
                aria-pressed={dayNight}
                onClick={onToggleDayNight}
                className={`vt-btn px-2.5 py-1.5 text-[11px] rounded-lg ${
                  dayNight ? 'vt-btn-accent-soft' : 'vt-btn-secondary'
                }`}
              >
                {dayNight ? (
                  <Moon className="w-3.5 h-3.5" strokeWidth={1.7} />
                ) : (
                  <Sun className="w-3.5 h-3.5" strokeWidth={1.7} />
                )}
                <span className="hidden sm:inline">День/Ночь</span>
              </button>
            </Tooltip>

            {/* Zoom Controls */}
            <div className="inline-flex items-center gap-0.5 rounded-lg bg-black/40 border border-white/[0.08] p-0.5">
              <Tooltip content="Отдалить карту" shortcut="-" side="bottom">
                <button
                  type="button"
                  aria-label="Отдалить карту"
                  disabled={zoomLevel <= 1.01}
                  onClick={() => canvasCtrlRef.current?.zoomOut()}
                  className="vt-btn vt-btn-ghost w-7 h-7 p-0 rounded-md text-[#CBD5E1]"
                >
                  <Minus className="w-3.5 h-3.5" strokeWidth={1.8} />
                </button>
              </Tooltip>
              <span className="px-1.5 text-[11px] font-mono tabular-nums text-[#E2E8F0] min-w-[38px] text-center">
                {zoomLevel.toFixed(1)}x
              </span>
              <Tooltip content="Приблизить карту" shortcut="+" side="bottom">
                <button
                  type="button"
                  aria-label="Приблизить карту"
                  disabled={zoomLevel >= maxZoom - 0.05}
                  onClick={() => canvasCtrlRef.current?.zoomIn()}
                  className="vt-btn vt-btn-ghost w-7 h-7 p-0 rounded-md text-[#CBD5E1]"
                >
                  <Plus className="w-3.5 h-3.5" strokeWidth={1.8} />
                </button>
              </Tooltip>
            </div>

            {/* Fly-To Active Route */}
            <Tooltip content="Центрировать на активном маршруте" side="bottom">
              <button
                type="button"
                aria-label="Центрировать на активном маршруте"
                onClick={() => canvasCtrlRef.current?.flyToRoute()}
                className="vt-btn vt-btn-secondary px-2.5 py-1.5 text-[11px] rounded-lg"
              >
                <Crosshair className="w-3.5 h-3.5" strokeWidth={1.7} />
                <span className="hidden md:inline">Центрировать</span>
              </button>
            </Tooltip>

            {/* Reset Zoom / View */}
            <Tooltip content="Сбросить масштаб и позицию" shortcut="0" side="bottom">
              <button
                type="button"
                aria-label="Сбросить вид карты"
                onClick={() => canvasCtrlRef.current?.resetView()}
                className="vt-btn vt-btn-secondary px-2.5 py-1.5 text-[11px] rounded-lg"
              >
                <RotateCcw className="w-3.5 h-3.5" strokeWidth={1.7} />
                <span className="hidden lg:inline">Сбросить</span>
              </button>
            </Tooltip>

            {/* Close */}
            <Tooltip content="Закрыть карту" shortcut="Esc" side="bottom">
              <button
                ref={closeBtnRef}
                type="button"
                aria-label="Закрыть карту"
                onClick={onClose}
                className="vt-btn vt-btn-ghost w-8 h-8 p-0 rounded-lg text-[#CBD5E1] hover:text-white"
              >
                <X className="w-4 h-4" strokeWidth={1.8} />
              </button>
            </Tooltip>
          </div>
        </div>

        {/* High-DPI Interactive Map Canvas Area */}
        <div className="relative flex-1 min-h-0 w-full">
          <InteractiveMapCanvas
            ref={canvasCtrlRef}
            mode={mode}
            destCode={countryCode}
            dest={dest}
            hasRoute={hasRoute}
            isConnected={isConnected}
            isConnecting={isConnecting}
            dayNight={dayNight}
            countryNodes={countryNodes}
            preferHighRes
            compact={false}
            onSelectCountry={onSelectCountry}
            onHoverChange={setHoverInfo}
            onZoomChange={setZoomLevel}
            onHighResChange={setHighResLoaded}
          />

          {/* Bottom-Left Live HUD Overlay */}
          <div className="pointer-events-none absolute left-3.5 bottom-3.5 z-10 max-w-[340px] rounded-xl bg-[#0B1018]/[0.88] backdrop-blur-md border border-white/[0.10] px-3 py-2 shadow-[0_12px_32px_rgba(0,0,0,0.7)]">
            {hoverInfo ? (
              <div className="space-y-0.5">
                <div className="flex items-center gap-1.5">
                  {hoverInfo.nodeCount > 0 && (
                    <span
                      className="w-2 h-2 rounded-full shrink-0"
                      style={{ backgroundColor: getTierColors(hoverInfo.tier).fill }}
                    />
                  )}
                  <span className="text-xs font-semibold text-[#F8FAFC] truncate">
                    {hoverInfo.name}
                  </span>
                  {hoverInfo.iso2 && (
                    <span className="text-[10px] font-mono text-[#B8C6D8]">
                      ({hoverInfo.iso2})
                    </span>
                  )}
                </div>
                <div className="flex items-center gap-2 text-[11px] font-mono text-[var(--vt-fg-muted,#B8C6D8)]">
                  {hoverInfo.nodeCount > 0 ? (
                    <>
                      <span>Узлов: {hoverInfo.nodeCount}</span>
                      <span className="text-white/25">·</span>
                      <span className={getTierColors(hoverInfo.tier).text}>
                        {hoverInfo.bestPingMs !== null
                          ? `Лучший пинг ${hoverInfo.bestPingMs} мс`
                          : 'Пинг не проверен'}
                      </span>
                    </>
                  ) : (
                    <span>Нет серверов в подписке</span>
                  )}
                </div>
              </div>
            ) : (
              <div className="space-y-0.5">
                <div className="flex items-center gap-2 text-xs font-semibold text-[#F8FAFC]">
                  <span
                    className={`w-2 h-2 rounded-full shrink-0 ${
                      isConnected
                        ? 'bg-[#10B981]'
                        : isConnecting
                          ? 'bg-valtis-cyan'
                          : 'bg-[#94A3B8]'
                    }`}
                  />
                  <span className="truncate">
                    {hasRoute ? serverName : 'Маршрут не выбран'}
                  </span>
                </div>
                <div className="flex flex-wrap items-center gap-1.5 text-[11px] font-mono text-[var(--vt-fg-muted,#B8C6D8)]">
                  <span>
                    {isConnected
                      ? 'Шифрованный канал'
                      : isConnecting
                        ? 'Рукопожатие TLS/uTLS...'
                        : 'Готов к подключению'}
                  </span>
                  {hasRoute && (
                    <>
                      <span className="text-white/25">·</span>
                      <span className="tabular-nums">{formatDistanceKm(distanceKm)}</span>
                    </>
                  )}
                  {latencyText && (
                    <>
                      <span className="text-white/25">·</span>
                      <span className={isConnected ? 'text-[#34D399]' : 'text-[#E2E8F0]'}>
                        {latencyText}
                      </span>
                    </>
                  )}
                </div>
              </div>
            )}
          </div>

          {/* Bottom-Right Compact Legend & Gesture Hint */}
          <div className="pointer-events-none absolute right-3.5 bottom-3.5 z-10 hidden sm:flex flex-col items-end gap-1.5">
            {countryNodes.length > 0 && (
              <div className="flex items-center gap-3 rounded-lg bg-[#0B1018]/[0.84] backdrop-blur-md border border-white/[0.08] px-2.5 py-1.5 text-[10px] font-mono text-[var(--vt-fg-muted,#B8C6D8)]">
                <span className="inline-flex items-center gap-1">
                  <span className="w-2 h-2 rounded-full bg-[#10B981]" />
                  <span>&lt;=120 мс</span>
                </span>
                <span className="inline-flex items-center gap-1">
                  <span className="w-2 h-2 rounded-full bg-[#F59E0B]" />
                  <span>&lt;=300 мс</span>
                </span>
                <span className="inline-flex items-center gap-1">
                  <span className="w-2 h-2 rounded-full bg-[#94A3B8]" />
                  <span>без пинга</span>
                </span>
              </div>
            )}
            <div className="rounded-md bg-[#0B1018]/75 border border-white/[0.06] px-2 py-0.5 text-[10px] font-mono text-[var(--vt-fg-muted,#B8C6D8)]">
              Перетаскивание · Колесо зум · 2x клик приближение
            </div>
          </div>
        </div>

        {/* Bottom Quick Country Pills Bar */}
        <div className="shrink-0 px-4 py-2.5 border-t border-white/[0.08] bg-white/[0.02] flex items-center gap-2">
          {sortedPills.length > 0 ? (
            <>
              <span className="shrink-0 text-[10px] font-mono uppercase tracking-wider text-[var(--vt-fg-muted,#B8C6D8)]">
                Страны ({sortedPills.length}):
              </span>
              <div className="flex-1 flex items-center gap-1.5 overflow-x-auto py-0.5">
                {sortedPills.map((node) => {
                  const isActive = hasRoute && node.iso2 === countryCode
                  const tc = getTierColors(node.tier)
                  return (
                    <button
                      key={node.iso2}
                      type="button"
                      aria-label={`Перейти к стране ${node.meta.label}, узлов ${node.nodeCount}`}
                      onClick={() => handlePillClick(node.iso2)}
                      className={`vt-btn shrink-0 px-2.5 py-1 text-[11px] font-mono rounded-full border ${
                        isActive
                          ? 'vt-btn-accent-soft'
                          : 'bg-white/[0.04] hover:bg-white/[0.09] text-[#E2E8F0] border-white/[0.09]'
                      }`}
                    >
                      <span
                        className="w-1.5 h-1.5 rounded-full shrink-0"
                        style={{ backgroundColor: tc.fill }}
                      />
                      <span>{node.meta.label}</span>
                      <span className="text-[10px] text-[var(--vt-fg-muted,#B8C6D8)]">
                        ({node.nodeCount})
                      </span>
                      {node.bestPingMs !== null && (
                        <span className={`text-[10px] tabular-nums ${tc.text}`}>
                          {node.bestPingMs}ms
                        </span>
                      )}
                    </button>
                  )
                })}
              </div>
            </>
          ) : (
            <div className="w-full flex items-center justify-between text-[11px] font-mono text-[var(--vt-fg-muted,#B8C6D8)]">
              <span>
                Источник: Natural Earth ({highResLoaded ? '50m' : '110m'}) · 100% локальный рендер
              </span>
              {hasRoute && (
                <span className="tabular-nums">
                  RU ({ORIGIN_GEO.lat.toFixed(1)}, {ORIGIN_GEO.lon.toFixed(1)}) -&gt; {countryCode} ({dest.lat.toFixed(1)}, {dest.lon.toFixed(1)})
                </span>
              )}
            </div>
          )}
        </div>
      </div>
    </div>,
    document.body,
  )
}
