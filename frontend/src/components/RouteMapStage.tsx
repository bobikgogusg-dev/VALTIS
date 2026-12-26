import React, { useMemo, useState } from 'react'
import { Box, ChevronDown, ChevronUp, Globe2, Layers, Map as MapIcon } from 'lucide-react'
import { feature, mesh } from 'topojson-client'
import type { Topology, GeometryCollection } from 'topojson-specification'
import worldAtlasRaw from 'world-atlas/countries-110m.json'
import { Tooltip } from './ui/Tooltip'
import { useAppearanceStore } from '../stores/useAppearanceStore'

interface RouteMapStageProps {
  countryCode?: string
  serverName?: string
  latencyText?: string
  state: string
}

const STORAGE_COLLAPSED_KEY = 'valtis_map_collapsed'

interface CountryMeta {
  lat: number
  lon: number
  label: string
  isoNum: string // ISO-3166-1 numeric code (3-digit string matching world-atlas)
}

const COUNTRY_META: Record<string, CountryMeta> = {
  RU: { lat: 55.75, lon: 37.62, label: 'Россия', isoNum: '643' },
  FI: { lat: 60.17, lon: 24.94, label: 'Финляндия', isoNum: '246' },
  SE: { lat: 59.33, lon: 18.07, label: 'Швеция', isoNum: '752' },
  NO: { lat: 59.91, lon: 10.75, label: 'Норвегия', isoNum: '578' },
  EE: { lat: 59.44, lon: 24.75, label: 'Эстония', isoNum: '233' },
  LV: { lat: 56.95, lon: 24.11, label: 'Латвия', isoNum: '428' },
  LT: { lat: 54.69, lon: 25.28, label: 'Литва', isoNum: '440' },
  PL: { lat: 52.23, lon: 21.01, label: 'Польша', isoNum: '616' },
  DE: { lat: 50.11, lon: 8.68, label: 'Германия', isoNum: '276' },
  NL: { lat: 52.37, lon: 4.9, label: 'Нидерланды', isoNum: '528' },
  BE: { lat: 50.85, lon: 4.35, label: 'Бельгия', isoNum: '056' },
  GB: { lat: 51.51, lon: -0.13, label: 'Великобритания', isoNum: '826' },
  IE: { lat: 53.35, lon: -6.26, label: 'Ирландия', isoNum: '372' },
  FR: { lat: 48.86, lon: 2.35, label: 'Франция', isoNum: '250' },
  CH: { lat: 47.37, lon: 8.54, label: 'Швейцария', isoNum: '756' },
  AT: { lat: 48.21, lon: 16.37, label: 'Австрия', isoNum: '040' },
  CZ: { lat: 50.08, lon: 14.44, label: 'Чехия', isoNum: '203' },
  IT: { lat: 45.46, lon: 9.19, label: 'Италия', isoNum: '380' },
  ES: { lat: 40.42, lon: -3.7, label: 'Испания', isoNum: '724' },
  PT: { lat: 38.72, lon: -9.14, label: 'Португалия', isoNum: '620' },
  UA: { lat: 50.45, lon: 30.52, label: 'Украина', isoNum: '804' },
  RO: { lat: 44.43, lon: 26.1, label: 'Румыния', isoNum: '642' },
  BG: { lat: 42.7, lon: 23.32, label: 'Болгария', isoNum: '100' },
  TR: { lat: 41.01, lon: 28.98, label: 'Турция', isoNum: '792' },
  KZ: { lat: 51.17, lon: 71.43, label: 'Казахстан', isoNum: '398' },
  AE: { lat: 25.2, lon: 55.27, label: 'ОАЭ', isoNum: '784' },
  IL: { lat: 32.09, lon: 34.78, label: 'Израиль', isoNum: '376' },
  US: { lat: 40.71, lon: -74.01, label: 'США', isoNum: '840' },
  CA: { lat: 43.65, lon: -79.38, label: 'Канада', isoNum: '124' },
  BR: { lat: -23.55, lon: -46.63, label: 'Бразилия', isoNum: '076' },
  JP: { lat: 35.68, lon: 139.69, label: 'Япония', isoNum: '392' },
  KR: { lat: 37.57, lon: 126.98, label: 'Корея', isoNum: '410' },
  HK: { lat: 22.32, lon: 114.17, label: 'Гонконг', isoNum: '156' },
  SG: { lat: 1.35, lon: 103.82, label: 'Сингапур', isoNum: '458' },
  IN: { lat: 19.08, lon: 72.88, label: 'Индия', isoNum: '356' },
  AU: { lat: -33.87, lon: 151.21, label: 'Австралия', isoNum: '036' },
  EU: { lat: 50.11, lon: 10.5, label: 'Европа', isoNum: '276' },
  GL: { lat: 50.11, lon: 10.5, label: 'Узел', isoNum: '276' },
}

const ORIGIN_GEO = { lat: 55.75, lon: 37.62 } // Moscow

type Ring = number[][]

interface PreparsedCountry {
  id: string
  name: string
  rings: Ring[]
  path2D: string
}

// Equirectangular projection into viewBox 0 0 360 156 (lat 84N..-62S, excluding Antarctica clutter)
function project2D(lon: number, lat: number): [number, number] {
  const x = lon + 180
  const y = 86 - lat
  return [x, y]
}

function ringToPath2D(ring: Ring): string {
  if (ring.length < 3) return ''
  let d = ''
  let prevLon = ring[0][0]
  for (let i = 0; i < ring.length; i++) {
    const [lon, lat] = ring[i]
    const [x, y] = project2D(lon, lat)
    // Break stroke cleanly across the antimeridian (±180° longitude)
    const jump = i > 0 && Math.abs(lon - prevLon) > 170
    d += (i === 0 || jump ? 'M' : 'L') + x.toFixed(1) + ',' + y.toFixed(1)
    prevLon = lon
  }
  return d + 'Z'
}

function multiLineToPath2D(lines: number[][][]): string {
  let out = ''
  for (const line of lines) {
    if (line.length < 2) continue
    let prevLon = line[0][0]
    for (let i = 0; i < line.length; i++) {
      const [lon, lat] = line[i]
      if (lat < -60) continue
      const [x, y] = project2D(lon, lat)
      const jump = i > 0 && Math.abs(lon - prevLon) > 170
      out += (i === 0 || jump ? 'M' : 'L') + x.toFixed(1) + ',' + y.toFixed(1)
      prevLon = lon
    }
  }
  return out
}

// Precompute Natural Earth 110m countries & internal political borders ONCE at module load (<2ms)
const WORLD_DATA = (() => {
  const topo = worldAtlasRaw as unknown as Topology<{ countries: GeometryCollection<{ name?: string }> }>
  const fc = feature(topo, topo.objects.countries)
  const countries: PreparsedCountry[] = []

  for (const f of fc.features) {
    const idStr = String(f.id ?? '').padStart(3, '0')
    // Exclude Antarctica (010) to maximize usable land area for Europe/Russia/World routes
    if (idStr === '010') continue
    const geom = f.geometry
    if (!geom) continue
    const rings: Ring[] = []
    if (geom.type === 'Polygon') {
      for (const r of geom.coordinates) rings.push(r)
    } else if (geom.type === 'MultiPolygon') {
      for (const poly of geom.coordinates) {
        for (const r of poly) rings.push(r)
      }
    }
    const path2D = rings.map(ringToPath2D).join(' ')
    countries.push({
      id: idStr,
      name: (f.properties as { name?: string } | undefined)?.name || idStr,
      rings,
      path2D,
    })
  }

  const borderMesh = mesh(topo, topo.objects.countries, (a, b) => a !== b)
  const borderLines: number[][][] =
    borderMesh.type === 'MultiLineString' ? borderMesh.coordinates : []
  const bordersPath2D = multiLineToPath2D(borderLines)

  return { countries, borderLines, bordersPath2D }
})()

// True Spherical Orthographic 3D Globe Projection centered on (centerLon, centerLat)
const DEG = Math.PI / 180

function projectOrtho(
  lon: number,
  lat: number,
  centerLon: number,
  centerLat: number,
  cx: number,
  cy: number,
  radius: number,
): { x: number; y: number; visible: boolean } {
  const phi = lat * DEG
  const lam = lon * DEG
  const phi0 = centerLat * DEG
  const lam0 = centerLon * DEG
  const dLam = lam - lam0

  const sinPhi = Math.sin(phi)
  const cosPhi = Math.cos(phi)
  const sinPhi0 = Math.sin(phi0)
  const cosPhi0 = Math.cos(phi0)
  const cosDLam = Math.cos(dLam)

  const cosC = sinPhi0 * sinPhi + cosPhi0 * cosPhi * cosDLam
  const x = cx + radius * cosPhi * Math.sin(dLam)
  const y = cy - radius * (cosPhi0 * sinPhi - sinPhi0 * cosPhi * cosDLam)
  return { x, y, visible: cosC >= -0.02 }
}

function projectLinesOrtho(
  lines: number[][][],
  centerLon: number,
  centerLat: number,
  cx: number,
  cy: number,
  radius: number,
  closeRings: boolean,
): string {
  let out = ''
  for (const line of lines) {
    let seg = ''
    let drawing = false
    let ptsInSeg = 0
    for (let i = 0; i < line.length; i++) {
      const [lon, lat] = line[i]
      const pt = projectOrtho(lon, lat, centerLon, centerLat, cx, cy, radius)
      if (pt.visible) {
        seg += (drawing ? 'L' : 'M') + pt.x.toFixed(1) + ',' + pt.y.toFixed(1)
        drawing = true
        ptsInSeg++
      } else {
        if (drawing && closeRings && ptsInSeg >= 3) {
          seg += 'Z'
        }
        drawing = false
        ptsInSeg = 0
      }
    }
    if (drawing && closeRings && ptsInSeg >= 3) {
      seg += 'Z'
    }
    if (seg) out += seg + ' '
  }
  return out
}

// Compute great-circle arc points between origin and destination
function buildGreatCircleArc3D(
  oLat: number,
  oLon: number,
  dLat: number,
  dLon: number,
  centerLon: number,
  centerLat: number,
  cx: number,
  cy: number,
  radius: number,
): string {
  const steps = 28
  const toVec = (lat: number, lon: number): [number, number, number] => {
    const p = lat * DEG
    const l = lon * DEG
    return [Math.cos(p) * Math.cos(l), Math.cos(p) * Math.sin(l), Math.sin(p)]
  }
  const a = toVec(oLat, oLon)
  const b = toVec(dLat, dLon)
  const dot = Math.max(-1, Math.min(1, a[0] * b[0] + a[1] * b[1] + a[2] * b[2]))
  const omega = Math.acos(dot)
  const sinO = Math.sin(omega)

  let path = ''
  for (let i = 0; i <= steps; i++) {
    const t = i / steps
    let vx: number, vy: number, vz: number
    if (sinO < 1e-4) {
      vx = a[0] * (1 - t) + b[0] * t
      vy = a[1] * (1 - t) + b[1] * t
      vz = a[2] * (1 - t) + b[2] * t
    } else {
      const wa = Math.sin((1 - t) * omega) / sinO
      const wb = Math.sin(t * omega) / sinO
      vx = wa * a[0] + wb * b[0]
      vy = wa * a[1] + wb * b[1]
      vz = wa * a[2] + wb * b[2]
    }
    const len = Math.hypot(vx, vy, vz) || 1
    const lat = Math.asin(vz / len) / DEG
    const lon = Math.atan2(vy, vx) / DEG
    // Elevate arc subtly above globe surface in the middle
    const liftR = radius * (1 + Math.sin(Math.PI * t) * Math.min(0.14, 0.04 + omega * 0.08))
    const pt = projectOrtho(lon, lat, centerLon, centerLat, cx, cy, liftR)
    path += (i === 0 ? 'M' : 'L') + pt.x.toFixed(1) + ',' + pt.y.toFixed(1)
  }
  return path
}

export const RouteMapStage: React.FC<RouteMapStageProps> = ({
  countryCode,
  serverName,
  latencyText,
  state,
}) => {
  const appearance = useAppearanceStore((s) => s.appearance)
  const updateAppearance = useAppearanceStore((s) => s.update)
  const is3D = (appearance.routeMapMode || '3d') !== '2d'
  const collapsed = Boolean(appearance.routeMapCollapsed)
  const [hoverCountry, setHoverCountry] = useState<string>('')

  const setIs3D = (next: boolean | ((prev: boolean) => boolean)) => {
    const val = typeof next === 'function' ? next(is3D) : next
    void updateAppearance({ routeMapMode: val ? '3d' : '2d' })
  }

  const isConnected = state === 'CONNECTED'
  const isConnecting = state === 'CONNECTING' || state === 'RECONNECTING'

  const code = (countryCode || 'EU').toUpperCase()
  const dest = COUNTRY_META[code] || COUNTRY_META.EU
  const strokeColor = isConnected ? '#10B981' : isConnecting ? '#06E5E5' : '#38BDF8'

  const toggleCollapsed = () => {
    const next = !collapsed
    try {
      window.localStorage.setItem(STORAGE_COLLAPSED_KEY, next ? '1' : '0')
    } catch {}
    void updateAppearance({ routeMapCollapsed: next })
  }

  // 2D Equirectangular Route Arc
  const map2D = useMemo(() => {
    const [ox, oy] = project2D(ORIGIN_GEO.lon, ORIGIN_GEO.lat)
    const [dx, dy] = project2D(dest.lon, dest.lat)
    const midX = (ox + dx) / 2
    const dist = Math.hypot(dx - ox, dy - oy)
    const lift = Math.min(34, Math.max(10, dist * 0.34))
    const midY = Math.min(oy, dy) - lift
    return {
      ox,
      oy,
      dx,
      dy,
      arcPath: `M ${ox.toFixed(1)} ${oy.toFixed(1)} Q ${midX.toFixed(1)} ${midY.toFixed(1)} ${dx.toFixed(1)} ${dy.toFixed(1)}`,
    }
  }, [dest.lat, dest.lon])

  // 3D True Spherical Orthographic Globe centered smoothly between RU and active destination
  const globe3D = useMemo(() => {
    const cx = 170
    const cy = 66
    const r = 60
    const cLon = Math.max(-95, Math.min(130, (ORIGIN_GEO.lon + dest.lon) / 2))
    const cLat = Math.max(-20, Math.min(62, (ORIGIN_GEO.lat + dest.lat) / 2))

    const countries = WORLD_DATA.countries
      .map((c) => ({
        id: c.id,
        name: c.name,
        d: projectLinesOrtho(c.rings, cLon, cLat, cx, cy, r, true),
      }))
      .filter((c) => c.d.length > 0)

    const borders = projectLinesOrtho(WORLD_DATA.borderLines, cLon, cLat, cx, cy, r, false)

    // Lat/lon graticule meridians and parallels on sphere
    const gratLines: number[][][] = []
    for (let lat = -60; lat <= 60; lat += 30) {
      const row: number[][] = []
      for (let lon = -180; lon <= 180; lon += 10) row.push([lon, lat])
      gratLines.push(row)
    }
    for (let lon = -150; lon <= 180; lon += 30) {
      const col: number[][] = []
      for (let lat = -75; lat <= 75; lat += 10) col.push([lon, lat])
      gratLines.push(col)
    }
    const graticule = projectLinesOrtho(gratLines, cLon, cLat, cx, cy, r, false)

    const originPt = projectOrtho(ORIGIN_GEO.lon, ORIGIN_GEO.lat, cLon, cLat, cx, cy, r)
    const destPt = projectOrtho(dest.lon, dest.lat, cLon, cLat, cx, cy, r)
    const arcPath = buildGreatCircleArc3D(
      ORIGIN_GEO.lat,
      ORIGIN_GEO.lon,
      dest.lat,
      dest.lon,
      cLon,
      cLat,
      cx,
      cy,
      r,
    )

    return { cx, cy, r, countries, borders, graticule, originPt, destPt, arcPath }
  }, [dest.lat, dest.lon])

  return (
    <div className="relative w-full shrink-0 rounded-xl vt-panel-inset overflow-hidden select-none">
      {/* Compact Header Bar */}
      <div className="relative z-10 px-2.5 py-2 flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 min-w-0">
          {is3D ? (
            <Globe2 className="w-3 h-3 text-[#64748B] shrink-0" strokeWidth={1.6} />
          ) : (
            <MapIcon className="w-3 h-3 text-[#64748B] shrink-0" strokeWidth={1.6} />
          )}
          <span
            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
              isConnected ? 'bg-[#10B981]' : isConnecting ? 'bg-valtis-cyan' : 'bg-[#64748B]'
            }`}
          />
          <span className="text-[10px] font-mono text-[#94A3B8] truncate">
            {hoverCountry || (serverName ? `RU -> ${dest.label} (${code})` : 'Карта мира')}
          </span>
        </div>

        <div className="flex items-center gap-1 shrink-0">
          {!collapsed && (
            <Tooltip
              content={is3D ? 'Переключить в плоскую 2D карту мира с границами' : 'Переключить в 3D глобус'}
              side="bottom"
            >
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

      {/* Real Natural Earth 110m Vector Map (3D Orthographic Globe OR 2D World Map with Political Borders) */}
      {!collapsed && (
        <>
          <div
            onMouseLeave={() => setHoverCountry('')}
            className="relative h-[132px] w-full flex items-center justify-center px-1 pb-1 bg-gradient-to-b from-[#06090E] via-[#090F18] to-[#0B121D]"
          >
            {is3D ? (
              <svg
                viewBox="0 0 340 132"
                className="w-full h-full"
                role="img"
                aria-label={`3D глобус маршрута до ${dest.label}`}
              >
                <defs>
                  <radialGradient id="vtGlobeOcean" cx="38%" cy="32%" r="68%">
                    <stop offset="0%" stopColor="#122236" />
                    <stop offset="65%" stopColor="#0A1320" />
                    <stop offset="100%" stopColor="#05080F" />
                  </radialGradient>
                  <radialGradient id="vtGlobeAtmo" cx="50%" cy="50%" r="50%">
                    <stop offset="82%" stopColor="#00FFFF" stopOpacity="0" />
                    <stop offset="96%" stopColor="#00FFFF" stopOpacity="0.14" />
                    <stop offset="100%" stopColor="#00FFFF" stopOpacity="0" />
                  </radialGradient>
                  <linearGradient id="vtArc3D" x1="0%" y1="0%" x2="100%" y2="0%">
                    <stop offset="0%" stopColor="#38BDF8" />
                    <stop offset="100%" stopColor={isConnected ? '#10B981' : '#00FFFF'} />
                  </linearGradient>
                  <clipPath id="vtGlobeClip">
                    <circle cx={globe3D.cx} cy={globe3D.cy} r={globe3D.r} />
                  </clipPath>
                </defs>

                {/* Subtle outer atmosphere glow */}
                <circle cx={globe3D.cx} cy={globe3D.cy} r={globe3D.r + 4.5} fill="url(#vtGlobeAtmo)" />

                {/* Ocean sphere */}
                <circle
                  cx={globe3D.cx}
                  cy={globe3D.cy}
                  r={globe3D.r}
                  fill="url(#vtGlobeOcean)"
                  stroke="rgba(56,189,248,0.28)"
                  strokeWidth="0.7"
                />

                <g clipPath="url(#vtGlobeClip)">
                  {/* Graticule grid */}
                  <path d={globe3D.graticule} fill="none" stroke="rgba(148,163,184,0.10)" strokeWidth="0.4" />

                  {/* Real Natural Earth 110m countries */}
                  {globe3D.countries.map((c) => {
                    const isDest = Boolean(serverName && c.id === dest.isoNum)
                    const isOrigin = Boolean(serverName && c.id === '643' && dest.isoNum !== '643')
                    return (
                      <path
                        key={c.id}
                        d={c.d}
                        onMouseEnter={() => setHoverCountry(c.name)}
                        fill={
                          isDest
                            ? isConnected
                              ? 'rgba(16,185,129,0.42)'
                              : 'rgba(6,229,229,0.34)'
                            : isOrigin
                              ? 'rgba(56,189,248,0.18)'
                              : '#182433'
                        }
                        stroke={
                          isDest
                            ? isConnected
                              ? 'rgba(52,211,153,0.9)'
                              : 'rgba(6,229,229,0.85)'
                            : 'rgba(148,163,184,0.28)'
                        }
                        strokeWidth={isDest ? '0.65' : '0.35'}
                        strokeLinejoin="round"
                      />
                    )
                  })}

                  {/* Crisp internal country borders */}
                  <path
                    d={globe3D.borders}
                    fill="none"
                    stroke="rgba(203,213,225,0.26)"
                    strokeWidth="0.35"
                    strokeLinejoin="round"
                  />
                </g>

                {/* Great-circle elevated route arc */}
                {serverName && (
                  <>
                    <path
                      d={globe3D.arcPath}
                      fill="none"
                      stroke="url(#vtArc3D)"
                      strokeWidth={isConnected ? 1.9 : 1.4}
                      strokeLinecap="round"
                      strokeDasharray={isConnected ? 'none' : '3.5 2.5'}
                      className={isConnecting ? 'vt-arc-flow' : ''}
                    />
                    {globe3D.originPt.visible && (
                      <circle
                        cx={globe3D.originPt.x}
                        cy={globe3D.originPt.y}
                        r="2.2"
                        fill="#0F172A"
                        stroke="#38BDF8"
                        strokeWidth="1.1"
                      />
                    )}
                    {globe3D.destPt.visible && (
                      <>
                        <circle
                          cx={globe3D.destPt.x}
                          cy={globe3D.destPt.y}
                          r="6.5"
                          fill={strokeColor}
                          fillOpacity="0.22"
                        />
                        <circle
                          cx={globe3D.destPt.x}
                          cy={globe3D.destPt.y}
                          r="2.8"
                          fill={strokeColor}
                          stroke="#090B0E"
                          strokeWidth="1"
                        />
                      </>
                    )}
                  </>
                )}
              </svg>
            ) : (
              <svg
                viewBox="4 6 352 142"
                className="w-full h-full"
                role="img"
                aria-label={`2D карта мира с границами до ${dest.label}`}
              >
                <defs>
                  <linearGradient id="vtArc2D" x1="0%" y1="0%" x2="100%" y2="0%">
                    <stop offset="0%" stopColor="#38BDF8" />
                    <stop offset="100%" stopColor={isConnected ? '#10B981' : '#00FFFF'} />
                  </linearGradient>
                </defs>

                {/* Lat/Lon graticule */}
                <g stroke="rgba(148,163,184,0.08)" strokeWidth="0.45">
                  <line x1="6" y1="26" x2="354" y2="26" />
                  <line x1="6" y1="56" x2="354" y2="56" />
                  <line x1="6" y1="86" x2="354" y2="86" strokeDasharray="3 3" stroke="rgba(148,163,184,0.14)" />
                  <line x1="6" y1="116" x2="354" y2="116" />
                  <line x1="60" y1="8" x2="60" y2="144" />
                  <line x1="120" y1="8" x2="120" y2="144" />
                  <line x1="180" y1="8" x2="180" y2="144" />
                  <line x1="240" y1="8" x2="240" y2="144" />
                  <line x1="300" y1="8" x2="300" y2="144" />
                </g>

                {/* All 177 real Natural Earth 110m countries */}
                <g>
                  {WORLD_DATA.countries.map((c) => {
                    const isDest = Boolean(serverName && c.id === dest.isoNum)
                    const isOrigin = Boolean(serverName && c.id === '643' && dest.isoNum !== '643')
                    return (
                      <path
                        key={c.id}
                        d={c.path2D}
                        onMouseEnter={() => setHoverCountry(c.name)}
                        fill={
                          isDest
                            ? isConnected
                              ? 'rgba(16,185,129,0.40)'
                              : 'rgba(6,229,229,0.32)'
                            : isOrigin
                              ? 'rgba(56,189,248,0.16)'
                              : '#172231'
                        }
                        stroke={
                          isDest
                            ? isConnected
                              ? 'rgba(52,211,153,0.9)'
                              : 'rgba(6,229,229,0.85)'
                            : 'rgba(148,163,184,0.32)'
                        }
                        strokeWidth={isDest ? '0.8' : '0.35'}
                        strokeLinejoin="round"
                      />
                    )
                  })}
                </g>

                {/* Crisp country border mesh */}
                <path
                  d={WORLD_DATA.bordersPath2D}
                  fill="none"
                  stroke="rgba(226,232,240,0.28)"
                  strokeWidth="0.38"
                  strokeLinejoin="round"
                />

                {/* Route Arc */}
                {serverName && (
                  <>
                    <path
                      d={map2D.arcPath}
                      fill="none"
                      stroke="url(#vtArc2D)"
                      strokeWidth={isConnected ? 1.9 : 1.4}
                      strokeLinecap="round"
                      strokeDasharray={isConnected ? 'none' : '4 3'}
                      className={isConnecting ? 'vt-arc-flow' : ''}
                    />
                    <circle cx={map2D.ox} cy={map2D.oy} r="2.3" fill="#0F172A" stroke="#38BDF8" strokeWidth="1.1" />
                    <circle cx={map2D.dx} cy={map2D.dy} r="7.5" fill={strokeColor} fillOpacity="0.24" />
                    <circle cx={map2D.dx} cy={map2D.dy} r="2.9" fill={strokeColor} stroke="#090B0E" strokeWidth="1.1" />
                  </>
                )}
              </svg>
            )}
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
