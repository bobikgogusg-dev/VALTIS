import React, { useMemo, useState } from 'react'
import { Box, ChevronDown, ChevronUp, Layers, Map } from 'lucide-react'
import { Tooltip } from './ui/Tooltip'

interface RouteMapStageProps {
  countryCode?: string
  serverName?: string
  latencyText?: string
  state: string
}

const STORAGE_COLLAPSED_KEY = 'valtis_map_collapsed'

// Normalized projection coordinates inside viewBox="0 0 360 156"
const COUNTRY_COORDS: Record<string, { x: number; y: number; label: string }> = {
  RU: { x: 236, y: 46, label: 'Россия' },
  FI: { x: 205, y: 39, label: 'Финляндия' },
  SE: { x: 194, y: 42, label: 'Швеция' },
  NO: { x: 186, y: 41, label: 'Норвегия' },
  EE: { x: 204, y: 47, label: 'Эстония' },
  LV: { x: 204, y: 50, label: 'Латвия' },
  LT: { x: 203, y: 53, label: 'Литва' },
  PL: { x: 198, y: 56, label: 'Польша' },
  DE: { x: 188, y: 57, label: 'Германия' },
  NL: { x: 182, y: 55, label: 'Нидерланды' },
  BE: { x: 181, y: 58, label: 'Бельгия' },
  GB: { x: 173, y: 54, label: 'Великобритания' },
  IE: { x: 167, y: 54, label: 'Ирландия' },
  FR: { x: 179, y: 63, label: 'Франция' },
  CH: { x: 186, y: 64, label: 'Швейцария' },
  AT: { x: 193, y: 63, label: 'Австрия' },
  CZ: { x: 193, y: 59, label: 'Чехия' },
  IT: { x: 191, y: 71, label: 'Италия' },
  ES: { x: 170, y: 72, label: 'Испания' },
  PT: { x: 164, y: 72, label: 'Португалия' },
  UA: { x: 213, y: 60, label: 'Украина' },
  RO: { x: 206, y: 66, label: 'Румыния' },
  BG: { x: 206, y: 70, label: 'Болгария' },
  TR: { x: 216, y: 74, label: 'Турция' },
  KZ: { x: 252, y: 59, label: 'Казахстан' },
  AE: { x: 238, y: 90, label: 'ОАЭ' },
  IL: { x: 218, y: 84, label: 'Израиль' },
  US: { x: 78, y: 68, label: 'США' },
  CA: { x: 82, y: 49, label: 'Канада' },
  BR: { x: 118, y: 116, label: 'Бразилия' },
  JP: { x: 314, y: 68, label: 'Япония' },
  KR: { x: 302, y: 69, label: 'Корея' },
  HK: { x: 291, y: 87, label: 'Гонконг' },
  SG: { x: 282, y: 106, label: 'Сингапур' },
  IN: { x: 258, y: 88, label: 'Индия' },
  AU: { x: 308, y: 126, label: 'Австралия' },
  EU: { x: 190, y: 58, label: 'Европа' },
  GL: { x: 188, y: 58, label: 'Узел' },
}

const ORIGIN = { x: 223, y: 49 }

// Crisp regional landmasses + distinct European/Eurasian country border polylines (zero CDN, ~3 KB total)
const REGION_LANDMASSES: { id: string; d: string; code?: string }[] = [
  // North America (Canada + US + Mexico)
  { id: 'na', code: 'US', d: 'M24,38 L48,30 L78,30 L102,36 L114,48 L104,60 L98,74 L86,84 L74,86 L64,78 L54,68 L40,56 L26,48 Z' },
  // Greenland
  { id: 'gl', d: 'M122,18 L146,16 L152,29 L134,34 L124,26 Z' },
  // South America
  { id: 'sa', code: 'BR', d: 'M94,90 L114,90 L132,104 L128,124 L114,144 L104,144 L98,124 L90,104 Z' },
  // UK & Ireland
  { id: 'gb', code: 'GB', d: 'M169,48 L175,47 L177,57 L171,59 L169,54 Z' },
  { id: 'ie', code: 'IE', d: 'M165,51 L168,51 L168,56 L165,56 Z' },
  // Scandinavia (Norway + Sweden + Finland)
  { id: 'scand', code: 'FI', d: 'M182,46 L186,34 L196,29 L208,32 L212,44 L204,47 L199,42 L195,48 L188,48 Z' },
  // Western & Central Europe (Iberia, France, Benelux, Germany, Alps, Italy, Poland, Balkans)
  { id: 'weu', code: 'DE', d: 'M162,74 L164,66 L172,64 L174,58 L184,52 L196,51 L204,53 L214,56 L216,66 L208,73 L199,73 L195,69 L191,76 L186,74 L186,67 L178,68 L173,76 L163,76 Z' },
  // Russia & Northern Eurasia
  { id: 'ru', code: 'RU', d: 'M208,45 L218,34 L252,28 L294,32 L326,40 L330,52 L314,60 L294,58 L272,56 L248,54 L224,56 L214,55 L208,51 Z' },
  // Turkey & Middle East
  { id: 'me', code: 'TR', d: 'M208,73 L228,71 L244,78 L246,92 L232,96 L220,88 L210,79 Z' },
  // Central Asia & Kazakhstan
  { id: 'kz', code: 'KZ', d: 'M224,56 L254,54 L276,58 L274,70 L248,72 L228,68 Z' },
  // South & East Asia (India, China, SE Asia)
  { id: 'asia', code: 'HK', d: 'M246,72 L276,58 L306,58 L312,72 L296,88 L284,104 L274,98 L266,86 L256,96 L248,84 Z' },
  // Korea & Japan
  { id: 'kr', code: 'KR', d: 'M300,65 L305,65 L305,72 L301,72 Z' },
  { id: 'jp', code: 'JP', d: 'M311,61 L317,64 L318,73 L311,75 L312,68 Z' },
  // Maritime SE Asia / Singapore
  { id: 'sg', code: 'SG', d: 'M278,104 L294,107 L292,113 L276,110 Z' },
  // Africa
  { id: 'af', d: 'M166,79 L198,77 L218,88 L224,106 L210,130 L194,140 L184,130 L178,108 L164,96 Z' },
  // Australia
  { id: 'au', code: 'AU', d: 'M288,118 L316,116 L326,129 L314,140 L292,136 Z' },
]

// Internal crisp national border lines (Europe, RU-UA-PL-DE-FR-ES-IT-FI-SE-NO, US-CA, RU-KZ-CN)
const BORDER_LINES = [
  // US / Canada
  'M34,54 L106,54',
  // NO / SE / FI
  'M190,34 L189,47',
  'M200,32 L201,45',
  // PT / ES / FR
  'M166,66 L166,75',
  'M173,66 L179,68',
  // FR / DE / NL / CH / IT
  'M184,54 L183,66',
  'M184,63 L192,64',
  'M186,66 L194,68',
  // DE / PL / CZ / AT
  'M193,52 L194,63',
  'M191,59 L199,60',
  // PL / UA / BY / RU
  'M204,53 L204,64',
  'M214,55 L214,66',
  'M204,62 L216,62',
  // RO / BG / TR
  'M202,68 L211,68',
  // RU / KZ / Asia
  'M224,56 L248,54 L272,56',
  'M256,70 L264,86',
  'M276,58 L274,72',
]

export const RouteMapStage: React.FC<RouteMapStageProps> = ({
  countryCode,
  serverName,
  latencyText,
  state,
}) => {
  const [is3D, setIs3D] = useState(true)
  const [collapsed, setCollapsed] = useState<boolean>(() => {
    try {
      return window.localStorage.getItem(STORAGE_COLLAPSED_KEY) === '1'
    } catch {
      return false
    }
  })

  const isConnected = state === 'CONNECTED'
  const isConnecting = state === 'CONNECTING' || state === 'RECONNECTING'

  const code = (countryCode || 'EU').toUpperCase()
  const dest = COUNTRY_COORDS[code] || COUNTRY_COORDS.EU

  const toggleCollapsed = () => {
    setCollapsed((prev) => {
      const next = !prev
      try {
        window.localStorage.setItem(STORAGE_COLLAPSED_KEY, next ? '1' : '0')
      } catch {}
      return next
    })
  }

  const arcPath = useMemo(() => {
    const midX = (ORIGIN.x + dest.x) / 2
    const dist = Math.hypot(dest.x - ORIGIN.x, dest.y - ORIGIN.y)
    const lift = Math.min(36, Math.max(14, dist * 0.36))
    const midY = Math.min(ORIGIN.y, dest.y) - lift
    return `M ${ORIGIN.x} ${ORIGIN.y} Q ${midX.toFixed(1)} ${midY.toFixed(1)} ${dest.x} ${dest.y}`
  }, [dest.x, dest.y])

  const strokeColor = isConnected ? '#10B981' : isConnecting ? '#06E5E5' : '#64748B'

  // Fixed subtle 3D isometric angle (zero pointermove re-renders for 60fps & zero CPU wakeups)
  const planeTransform = is3D
    ? 'rotateX(22deg) rotateZ(-0.6deg) scale(0.99)'
    : 'rotateX(0deg) rotateZ(0deg) scale(1)'

  return (
    <div className="relative w-full shrink-0 rounded-xl vt-panel-inset overflow-hidden select-none">
      {/* Compact Header Bar: Route label + 3D/2D + Collapse toggle */}
      <div className="relative z-10 px-2.5 py-2 flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 min-w-0">
          <Map className="w-3 h-3 text-[#64748B] shrink-0" strokeWidth={1.6} />
          <span
            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
              isConnected ? 'bg-[#10B981]' : isConnecting ? 'bg-valtis-cyan' : 'bg-[#64748B]'
            }`}
          />
          <span className="text-[10px] font-mono text-[#94A3B8] truncate">
            {serverName ? `RU -> ${dest.label} (${code})` : 'Карта маршрута'}
          </span>
        </div>

        <div className="flex items-center gap-1 shrink-0">
          {!collapsed && (
            <Tooltip content={is3D ? 'Переключить в плоский 2D вид' : 'Переключить в объемный 3D вид'} side="bottom">
              <button
                type="button"
                aria-label={is3D ? 'Переключить карту в 2D' : 'Переключить карту в 3D'}
                onClick={() => setIs3D((v) => !v)}
                className="vt-btn vt-btn-secondary px-1.5 py-0.5 text-[10px] font-mono rounded"
              >
                {is3D ? (
                  <Box className="w-3 h-3 text-valtis-cyan" strokeWidth={1.6} />
                ) : (
                  <Layers className="w-3 h-3 text-[#94A3B8]" strokeWidth={1.6} />
                )}
                <span>{is3D ? '3D' : '2D'}</span>
              </button>
            </Tooltip>
          )}

          <Tooltip content={collapsed ? 'Развернуть компактную карту' : 'Свернуть карту, чтобы не мешала'} side="bottom">
            <button
              type="button"
              aria-label={collapsed ? 'Показать карту' : 'Скрыть карту'}
              aria-expanded={!collapsed}
              onClick={toggleCollapsed}
              className="vt-btn vt-btn-ghost px-1.5 py-0.5 text-[10px] font-mono rounded"
            >
              {collapsed ? (
                <ChevronDown className="w-3 h-3" strokeWidth={1.6} />
              ) : (
                <ChevronUp className="w-3 h-3" strokeWidth={1.6} />
              )}
            </button>
          </Tooltip>
        </div>
      </div>

      {/* Collapsible Compact 3D / 2D Bordered Map Stage */}
      {!collapsed && (
        <>
          <div className="vt-map-stage relative h-[104px] w-full flex items-center justify-center px-2 pb-1.5">
            <div className="vt-map-plane w-full h-full" style={{ transform: planeTransform }}>
              <svg
                viewBox="0 0 360 156"
                className="w-full h-full overflow-visible"
                role="img"
                aria-label={`Карта маршрута до ${dest.label}`}
              >
                <defs>
                  <linearGradient id="vtMapArcGrad" x1="0%" y1="0%" x2="100%" y2="0%">
                    <stop offset="0%" stopColor="#06E5E5" stopOpacity="0.85" />
                    <stop offset="100%" stopColor={isConnected ? '#10B981' : '#06E5E5'} stopOpacity="1" />
                  </linearGradient>
                  <radialGradient id="vtNodeHalo" cx="50%" cy="50%" r="50%">
                    <stop offset="0%" stopColor={strokeColor} stopOpacity="0.45" />
                    <stop offset="100%" stopColor={strokeColor} stopOpacity="0" />
                  </radialGradient>
                </defs>

                {/* Subtle lat/lon reference grid */}
                <g stroke="rgba(148,163,184,0.06)" strokeWidth="0.55">
                  <line x1="16" y1="42" x2="344" y2="42" />
                  <line x1="16" y1="78" x2="344" y2="78" />
                  <line x1="16" y1="114" x2="344" y2="114" />
                  <line x1="90" y1="14" x2="90" y2="144" />
                  <line x1="180" y1="14" x2="180" y2="144" />
                  <line x1="270" y1="14" x2="270" y2="144" />
                </g>

                {/* Crisp 3D Extrusion Base Shadow */}
                {is3D && (
                  <g transform="translate(0, 4.5)" opacity="0.5">
                    {REGION_LANDMASSES.map((r) => (
                      <path key={`sh-${r.id}`} d={r.d} fill="#040609" />
                    ))}
                  </g>
                )}

                {/* Landmasses with crisp coastlines */}
                <g>
                  {REGION_LANDMASSES.map((r) => (
                    <path
                      key={r.id}
                      d={r.d}
                      fill="#161D28"
                      stroke="rgba(148,163,184,0.34)"
                      strokeWidth="0.75"
                      strokeLinejoin="round"
                    />
                  ))}
                </g>

                {/* Internal National Borders */}
                <g fill="none" stroke="rgba(148,163,184,0.22)" strokeWidth="0.55" strokeLinecap="round">
                  {BORDER_LINES.map((d, i) => (
                    <path key={`b-${i}`} d={d} />
                  ))}
                </g>

                {/* Route Arc: Local -> Destination Server */}
                {serverName && (
                  <>
                    <path
                      d={arcPath}
                      fill="none"
                      stroke={isConnected ? 'url(#vtMapArcGrad)' : strokeColor}
                      strokeWidth={isConnected ? 1.9 : 1.35}
                      strokeLinecap="round"
                      strokeDasharray={isConnected ? 'none' : '4 3.5'}
                      className={isConnecting ? 'vt-arc-flow' : ''}
                      opacity={isConnected || isConnecting ? 0.95 : 0.6}
                    />

                    {/* Origin Node */}
                    <circle cx={ORIGIN.x} cy={ORIGIN.y} r="2.6" fill="#0F172A" stroke="#94A3B8" strokeWidth="1.2" />

                    {/* Destination Node (crisp static marker, zero idle loop animations) */}
                    <circle cx={dest.x} cy={dest.y} r="10.5" fill="url(#vtNodeHalo)" />
                    <circle
                      cx={dest.x}
                      cy={dest.y}
                      r="3.6"
                      fill={strokeColor}
                      stroke="#090B0E"
                      strokeWidth="1.3"
                    />
                  </>
                )}
              </svg>
            </div>
          </div>

          <div className="px-2.5 py-1 border-t border-white/[0.06] bg-[#0E1218] flex items-center justify-between text-[10px] font-mono">
            <span className="text-[#64748B]">
              {isConnected ? 'Шифрованный канал' : isConnecting ? 'Рукопожатие TLS/uTLS...' : 'Готов к подключению'}
            </span>
            <span className={`tabular-nums transition-opacity duration-200 ${isConnected ? 'text-[#10B981]' : 'text-[#94A3B8]'}`}>
              {latencyText || '--'}
            </span>
          </div>
        </>
      )}
    </div>
  )
}
