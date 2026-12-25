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

// Exact Equirectangular Geographic Projection: x = lon + 180, y = 90 - lat
// Viewport viewBox="10 10 342 146" covers lat 80N..66S, lon -170..+172 cleanly.
const COUNTRY_COORDS: Record<string, { x: number; y: number; label: string; region: string }> = {
  RU: { x: 217.6, y: 34.2, label: 'Россия', region: 'RU' },
  FI: { x: 204.9, y: 29.8, label: 'Финляндия', region: 'FI' },
  SE: { x: 198.1, y: 30.7, label: 'Швеция', region: 'SE' },
  NO: { x: 190.7, y: 30.1, label: 'Норвегия', region: 'NO' },
  EE: { x: 204.7, y: 30.6, label: 'Эстония', region: 'BALTIC' },
  LV: { x: 204.1, y: 33.0, label: 'Латвия', region: 'BALTIC' },
  LT: { x: 205.3, y: 35.3, label: 'Литва', region: 'BALTIC' },
  PL: { x: 201.0, y: 37.8, label: 'Польша', region: 'PL' },
  DE: { x: 193.4, y: 37.5, label: 'Германия', region: 'DE' },
  NL: { x: 184.9, y: 37.6, label: 'Нидерланды', region: 'BENELUX' },
  BE: { x: 184.4, y: 39.2, label: 'Бельгия', region: 'BENELUX' },
  GB: { x: 179.9, y: 38.5, label: 'Великобритания', region: 'GB' },
  IE: { x: 173.7, y: 36.7, label: 'Ирландия', region: 'IE' },
  FR: { x: 182.3, y: 41.1, label: 'Франция', region: 'FR' },
  CH: { x: 187.4, y: 43.1, label: 'Швейцария', region: 'ALPS' },
  AT: { x: 196.4, y: 41.8, label: 'Австрия', region: 'ALPS' },
  CZ: { x: 194.4, y: 39.9, label: 'Чехия', region: 'CZ' },
  IT: { x: 192.5, y: 48.1, label: 'Италия', region: 'IT' },
  ES: { x: 176.3, y: 49.6, label: 'Испания', region: 'ES' },
  PT: { x: 170.9, y: 51.3, label: 'Португалия', region: 'ES' },
  UA: { x: 210.5, y: 39.6, label: 'Украина', region: 'UA' },
  RO: { x: 206.1, y: 45.6, label: 'Румыния', region: 'BALKANS' },
  BG: { x: 203.3, y: 47.3, label: 'Болгария', region: 'BALKANS' },
  TR: { x: 209.0, y: 49.0, label: 'Турция', region: 'TR' },
  KZ: { x: 251.4, y: 38.8, label: 'Казахстан', region: 'KZ' },
  AE: { x: 235.3, y: 64.7, label: 'ОАЭ', region: 'ME' },
  IL: { x: 214.8, y: 57.9, label: 'Израиль', region: 'ME' },
  US: { x: 106.0, y: 49.3, label: 'США', region: 'US' },
  CA: { x: 100.6, y: 46.3, label: 'Канада', region: 'CA' },
  BR: { x: 133.4, y: 113.5, label: 'Бразилия', region: 'BR' },
  JP: { x: 319.7, y: 54.3, label: 'Япония', region: 'JP' },
  KR: { x: 307.0, y: 52.4, label: 'Корея', region: 'KR' },
  HK: { x: 294.2, y: 67.7, label: 'Гонконг', region: 'CN' },
  SG: { x: 283.8, y: 88.6, label: 'Сингапур', region: 'SEA' },
  IN: { x: 257.2, y: 61.4, label: 'Индия', region: 'IN' },
  AU: { x: 331.2, y: 123.9, label: 'Австралия', region: 'AU' },
  EU: { x: 193.4, y: 39.5, label: 'Европа', region: 'DE' },
  GL: { x: 193.4, y: 39.5, label: 'Узел', region: 'DE' },
}

// Moscow geographic origin (55.75N, 37.6E)
const ORIGIN = { x: 217.6, y: 34.2 }

// Real Geographic Equirectangular Country & Continent Polygons (x = lon + 180, y = 90 - lat)
const GEO_POLYGONS: { id: string; region: string; d: string }[] = [
  // Alaska & Canada
  {
    id: 'ca',
    region: 'CA',
    d: 'M14,26 L24,20 L38,19 L49,21 L62,21 L78,19 L94,20 L108,24 L117,31 L126,38 L120,44 L113,46 L104,45 L97,42 L85,41 L57,41 L49,40 L40,32 L28,31 L18,34 Z',
  },
  // Greenland
  {
    id: 'greenland',
    region: 'GL',
    d: 'M122,13 L145,10 L162,15 L156,23 L142,29 L133,30 L125,22 Z',
  },
  // United States (contiguous)
  {
    id: 'us',
    region: 'US',
    d: 'M56,41 L85,41 L97,42 L104,45 L113,46 L110,50 L105,54 L99,61 L96,65 L93,61 L85,60 L79,63 L72,58 L63,58 L57,54 L55,47 Z',
  },
  // Mexico & Central America
  {
    id: 'mx',
    region: 'US',
    d: 'M63,58 L72,58 L79,63 L83,70 L90,71 L93,75 L99,81 L96,83 L88,78 L80,75 L73,71 L67,65 Z',
  },
  // South America (Brazil + Andes + Southern Cone)
  {
    id: 'sa-n',
    region: 'BR',
    d: 'M102,80 L114,79 L126,85 L134,89 L145,95 L144,104 L137,114 L129,122 L123,119 L120,111 L111,105 L102,96 L99,87 Z',
  },
  {
    id: 'sa-s',
    region: 'BR',
    d: 'M108,105 L120,111 L129,122 L122,132 L114,144 L109,146 L107,136 L108,120 Z',
  },
  // Iceland
  { id: 'is', region: 'EU', d: 'M156,24 L165,24 L166,27 L157,27 Z' },
  // Ireland & United Kingdom
  { id: 'ie', region: 'IE', d: 'M170,35 L174,35 L174,39 L170,39 Z' },
  { id: 'gb', region: 'GB', d: 'M175,31 L180,31 L182,36 L181,40 L175,40 L175,36 Z' },
  // Norway
  { id: 'no', region: 'NO', d: 'M185,29 L191,23 L201,19 L208,19 L205,22 L195,27 L192,31 L186,32 Z' },
  // Sweden
  { id: 'se', region: 'SE', d: 'M192,31 L195,25 L201,21 L204,23 L200,30 L198,35 L193,35 Z' },
  // Finland
  { id: 'fi', region: 'FI', d: 'M201,21 L208,20 L211,26 L209,30 L202,30 L201,25 Z' },
  // Baltics (EE, LV, LT)
  { id: 'baltic', region: 'BALTIC', d: 'M202,30 L208,30 L208,36 L201,36 L201,32 Z' },
  // Iberian Peninsula (Spain + Portugal)
  { id: 'es', region: 'ES', d: 'M170,47 L180,47 L183,50 L178,54 L171,54 L170,50 Z' },
  // France
  { id: 'fr', region: 'FR', d: 'M176,41 L184,40 L188,43 L187,47 L180,48 L178,45 Z' },
  // Benelux (NL + BE)
  { id: 'benelux', region: 'BENELUX', d: 'M183,37 L187,37 L187,41 L183,41 Z' },
  // Germany
  { id: 'de', region: 'DE', d: 'M187,35 L194,35 L195,41 L188,42 L187,39 Z' },
  // Switzerland & Austria
  { id: 'alps', region: 'ALPS', d: 'M186,42 L197,41 L197,44 L186,44 Z' },
  // Czechia
  { id: 'cz', region: 'CZ', d: 'M192,39 L199,39 L198,42 L192,41 Z' },
  // Poland
  { id: 'pl', region: 'PL', d: 'M194,35 L203,35 L204,40 L195,40 Z' },
  // Italy (real boot silhouette)
  { id: 'it', region: 'IT', d: 'M187,44 L194,44 L196,48 L199,51 L197,53 L194,50 L190,48 L187,46 Z' },
  // Ukraine
  { id: 'ua', region: 'UA', d: 'M203,38 L218,38 L220,44 L212,45 L204,43 Z' },
  // Balkans & Greece
  { id: 'balkans', region: 'BALKANS', d: 'M195,44 L208,43 L209,48 L204,53 L200,52 L196,47 Z' },
  // Russia (true wide Eurasian coastline from Kaliningrad/Kola to Chukotka)
  {
    id: 'ru',
    region: 'RU',
    d: 'M208,21 L222,22 L240,18 L266,16 L296,17 L324,20 L348,24 L344,30 L330,36 L316,40 L306,44 L298,40 L282,40 L264,37 L246,35 L228,37 L220,44 L218,38 L208,36 L208,29 Z',
  },
  // Kazakhstan & Central Asia
  {
    id: 'kz',
    region: 'KZ',
    d: 'M228,37 L246,35 L264,37 L268,45 L254,49 L235,49 L227,44 Z',
  },
  // Turkey
  { id: 'tr', region: 'TR', d: 'M206,48 L224,48 L225,53 L207,53 Z' },
  // Middle East (Iran, Arabia, UAE, Israel)
  {
    id: 'me',
    region: 'ME',
    d: 'M214,53 L225,53 L242,54 L244,64 L236,74 L224,77 L216,66 L214,58 Z',
  },
  // Africa (Maghreb, Sahara, West, Horn, Southern Africa)
  {
    id: 'af',
    region: 'AF',
    d: 'M168,55 L191,54 L205,58 L214,59 L222,74 L231,79 L224,92 L220,106 L211,118 L201,125 L194,122 L191,105 L188,92 L174,85 L163,76 L163,66 Z',
  },
  // Madagascar
  { id: 'mg', region: 'AF', d: 'M224,104 L229,103 L227,115 L223,114 Z' },
  // India & South Asia
  {
    id: 'in',
    region: 'IN',
    d: 'M243,56 L258,56 L269,62 L267,69 L259,82 L255,82 L249,69 L243,64 Z',
  },
  // China & Mongolia
  {
    id: 'cn',
    region: 'CN',
    d: 'M264,37 L282,40 L298,40 L314,41 L312,50 L303,58 L299,67 L288,70 L276,66 L267,60 L258,54 L264,46 Z',
  },
  // Korea
  { id: 'kr', region: 'KR', d: 'M305,49 L310,49 L310,56 L306,55 Z' },
  // Japan (Honshu + Hokkaido + Kyushu)
  { id: 'jp-n', region: 'JP', d: 'M320,45 L326,46 L325,50 L320,49 Z' },
  { id: 'jp-m', region: 'JP', d: 'M312,55 L319,51 L322,52 L319,57 L313,59 Z' },
  // Southeast Asia + Malay Peninsula + Singapore
  {
    id: 'sea',
    region: 'SEA',
    d: 'M272,66 L287,68 L289,78 L283,84 L284,89 L280,87 L277,78 L272,72 Z',
  },
  // Indonesia & Philippines
  { id: 'id-1', region: 'SEA', d: 'M276,88 L286,95 L299,98 L314,96 L313,99 L294,101 L274,92 Z' },
  { id: 'ph', region: 'SEA', d: 'M300,72 L305,74 L306,82 L301,81 Z' },
  // Australia & New Zealand
  {
    id: 'au',
    region: 'AU',
    d: 'M294,108 L314,103 L325,103 L334,116 L331,127 L321,130 L311,124 L295,123 L292,115 Z',
  },
  { id: 'nz', region: 'AU', d: 'M345,127 L349,129 L345,137 L342,135 Z' },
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

  const { arcPath, groundShadowPath } = useMemo(() => {
    const midX = (ORIGIN.x + dest.x) / 2
    const dist = Math.hypot(dest.x - ORIGIN.x, dest.y - ORIGIN.y)
    const lift = Math.min(34, Math.max(12, dist * 0.34))
    const midY = Math.min(ORIGIN.y, dest.y) - lift
    const groundMidY = (ORIGIN.y + dest.y) / 2 + Math.min(6, dist * 0.04)
    return {
      arcPath: `M ${ORIGIN.x.toFixed(1)} ${ORIGIN.y.toFixed(1)} Q ${midX.toFixed(1)} ${midY.toFixed(1)} ${dest.x.toFixed(1)} ${dest.y.toFixed(1)}`,
      groundShadowPath: `M ${ORIGIN.x.toFixed(1)} ${ORIGIN.y.toFixed(1)} Q ${midX.toFixed(1)} ${groundMidY.toFixed(1)} ${dest.x.toFixed(1)} ${dest.y.toFixed(1)}`,
    }
  }, [dest.x, dest.y])

  const strokeColor = isConnected ? '#10B981' : isConnecting ? '#06E5E5' : '#38BDF8'

  const planeTransform = is3D
    ? 'perspective(460px) rotateX(24deg) rotateZ(-0.5deg) scale(1.01)'
    : 'perspective(460px) rotateX(0deg) rotateZ(0deg) scale(1)'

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
            {serverName ? `RU -> ${dest.label} (${code})` : 'Карта мира'}
          </span>
        </div>

        <div className="flex items-center gap-1 shrink-0">
          {!collapsed && (
            <Tooltip content={is3D ? 'Переключить в плоский 2D атлас' : 'Переключить в объемный 3D вид'} side="bottom">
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

          <Tooltip content={collapsed ? 'Развернуть карту мира' : 'Свернуть карту'} side="bottom">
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

      {/* Real Equirectangular 3D / 2D World Map */}
      {!collapsed && (
        <>
          <div className="vt-map-stage relative h-[112px] w-full flex items-center justify-center px-1.5 pb-1 bg-gradient-to-b from-[#070A0F] to-[#0B1018]">
            <div className="vt-map-plane w-full h-full transition-transform duration-300" style={{ transform: planeTransform }}>
              <svg
                viewBox="10 10 342 142"
                className="w-full h-full overflow-visible"
                role="img"
                aria-label={`Карта маршрута до ${dest.label}`}
              >
                <defs>
                  <linearGradient id="vtMapArcGrad" x1="0%" y1="0%" x2="100%" y2="0%">
                    <stop offset="0%" stopColor="#06E5E5" stopOpacity="0.9" />
                    <stop offset="100%" stopColor={isConnected ? '#10B981' : '#38BDF8'} stopOpacity="1" />
                  </linearGradient>
                  <radialGradient id="vtNodeHalo" cx="50%" cy="50%" r="50%">
                    <stop offset="0%" stopColor={strokeColor} stopOpacity="0.55" />
                    <stop offset="100%" stopColor={strokeColor} stopOpacity="0" />
                  </radialGradient>
                </defs>

                {/* Geographic latitude & longitude graticule (equator + 30 deg grid) */}
                <g stroke="rgba(148,163,184,0.07)" strokeWidth="0.5">
                  <line x1="12" y1="30" x2="350" y2="30" />
                  <line x1="12" y1="60" x2="350" y2="60" />
                  <line x1="12" y1="90" x2="350" y2="90" strokeDasharray="3 3" stroke="rgba(148,163,184,0.12)" />
                  <line x1="12" y1="120" x2="350" y2="120" />
                  <line x1="60" y1="12" x2="60" y2="148" />
                  <line x1="120" y1="12" x2="120" y2="148" />
                  <line x1="180" y1="12" x2="180" y2="148" />
                  <line x1="240" y1="12" x2="240" y2="148" />
                  <line x1="300" y1="12" x2="300" y2="148" />
                </g>

                {/* 3D Extrusion Base Depth Shadow */}
                {is3D && (
                  <g transform="translate(0, 3.6)" opacity="0.65">
                    {GEO_POLYGONS.map((r) => (
                      <path key={`sh-${r.id}`} d={r.d} fill="#030508" />
                    ))}
                  </g>
                )}

                {/* Real Country & Continent Polygons with Crisp Borders */}
                <g>
                  {GEO_POLYGONS.map((r) => {
                    const isDest = Boolean(serverName && r.region === dest.region)
                    const isOrigin = Boolean(serverName && r.region === 'RU' && dest.region !== 'RU')
                    return (
                      <path
                        key={r.id}
                        d={r.d}
                        fill={
                          isDest
                            ? isConnected
                              ? 'rgba(16,185,129,0.28)'
                              : 'rgba(6,229,229,0.22)'
                            : isOrigin
                              ? 'rgba(56,189,248,0.13)'
                              : '#151D29'
                        }
                        stroke={
                          isDest
                            ? isConnected
                              ? 'rgba(52,211,153,0.85)'
                              : 'rgba(6,229,229,0.75)'
                            : 'rgba(148,163,184,0.34)'
                        }
                        strokeWidth={isDest ? '0.95' : '0.55'}
                        strokeLinejoin="round"
                      />
                    )
                  })}
                </g>

                {/* Route Arc + Ground Shadow: Origin -> Destination */}
                {serverName && (
                  <>
                    {is3D && (
                      <path
                        d={groundShadowPath}
                        fill="none"
                        stroke="rgba(0,0,0,0.65)"
                        strokeWidth="1.6"
                        strokeLinecap="round"
                      />
                    )}
                    <path
                      d={arcPath}
                      fill="none"
                      stroke={isConnected ? 'url(#vtMapArcGrad)' : strokeColor}
                      strokeWidth={isConnected ? 2.0 : 1.4}
                      strokeLinecap="round"
                      strokeDasharray={isConnected ? 'none' : '4 3'}
                      className={isConnecting ? 'vt-arc-flow' : ''}
                      opacity={isConnected || isConnecting ? 0.98 : 0.72}
                    />

                    {/* Origin Node */}
                    <circle cx={ORIGIN.x} cy={ORIGIN.y} r="2.4" fill="#0F172A" stroke="#38BDF8" strokeWidth="1.2" />

                    {/* Destination Node */}
                    <circle cx={dest.x} cy={dest.y} r="9.5" fill="url(#vtNodeHalo)" />
                    <circle
                      cx={dest.x}
                      cy={dest.y}
                      r="3.2"
                      fill={strokeColor}
                      stroke="#090B0E"
                      strokeWidth="1.2"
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
