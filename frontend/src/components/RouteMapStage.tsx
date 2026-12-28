import React, {
  Suspense,
  forwardRef,
  lazy,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from 'react'
import {
  Box,
  ChevronDown,
  ChevronUp,
  Crosshair,
  Globe2,
  Layers,
  Map as MapIcon,
  Maximize2,
  Minus,
  Moon,
  Plus,
  Sun,
} from 'lucide-react'
import { feature, mesh } from 'topojson-client'
import type { Topology, GeometryCollection } from 'topojson-specification'
import worldAtlas110mRaw from 'world-atlas/countries-110m.json'
import { Tooltip } from './ui/Tooltip'
import { useAppearanceStore } from '../stores/useAppearanceStore'

const LazyFullMapModal = lazy(() =>
  import('./FullMapModal').then((m) => ({ default: m.FullMapModal })),
)

export interface MapProfileItem {
  id: string
  name: string
  country?: string
  protocol?: string
}

export interface MapProbeEntry {
  latencyMs?: number
  quickStatus?: number | string
  locationAlive?: boolean
  health?: string
}

export interface RouteMapStageProps {
  countryCode?: string
  serverName?: string
  latencyText?: string
  state: string
  profiles?: MapProfileItem[]
  probeResults?: Record<string, MapProbeEntry>
  onSelectCountry?: (countryCode: string) => void
}

export interface CountryMeta {
  lat: number
  lon: number
  label: string
  isoNum: string
  fallbackIsoNum?: string
}

export interface CountryNodeSummary {
  iso2: string
  meta: CountryMeta
  nodeCount: number
  bestPingMs: number | null
  tier: 'fast' | 'medium' | 'slow' | 'unprobed'
}

export interface MapHoverInfo {
  isoNum: string
  iso2: string
  name: string
  nodeCount: number
  bestPingMs: number | null
  tier: 'fast' | 'medium' | 'slow' | 'unprobed'
  clickable: boolean
  x: number
  y: number
}

export interface MapCanvasHandle {
  zoomIn: () => void
  zoomOut: () => void
  flyToRoute: () => void
  flyToCountry: (iso2: string) => void
  resetView: () => void
}

const STORAGE_COLLAPSED_KEY = 'valtis_map_collapsed'
const STORAGE_DAYNIGHT_KEY = 'valtis_map_daynight'

export const DEG = Math.PI / 180
export const ORIGIN_GEO = { lat: 55.75, lon: 37.62, label: '~Москва', iso2: 'RU' }

// Equirectangular normalized map bounds (excludes Antarctica for cleaner VPN routes)
const MAP_W = 360
const MAP_MAX_LAT = 84
const MAP_MIN_LAT = -60
const MAP_H = MAP_MAX_LAT - MAP_MIN_LAT // 144

export const COUNTRY_META: Record<string, CountryMeta> = {
  RU: { lat: 55.75, lon: 37.62, label: 'Россия', isoNum: '643' },
  FI: { lat: 60.17, lon: 24.94, label: 'Финляндия', isoNum: '246' },
  SE: { lat: 59.33, lon: 18.07, label: 'Швеция', isoNum: '752' },
  NO: { lat: 59.91, lon: 10.75, label: 'Норвегия', isoNum: '578' },
  DK: { lat: 55.68, lon: 12.57, label: 'Дания', isoNum: '208' },
  IS: { lat: 64.15, lon: -21.94, label: 'Исландия', isoNum: '352' },
  EE: { lat: 59.44, lon: 24.75, label: 'Эстония', isoNum: '233' },
  LV: { lat: 56.95, lon: 24.11, label: 'Латвия', isoNum: '428' },
  LT: { lat: 54.69, lon: 25.28, label: 'Литва', isoNum: '440' },
  PL: { lat: 52.23, lon: 21.01, label: 'Польша', isoNum: '616' },
  DE: { lat: 50.11, lon: 8.68, label: 'Германия', isoNum: '276' },
  NL: { lat: 52.37, lon: 4.9, label: 'Нидерланды', isoNum: '528' },
  BE: { lat: 50.85, lon: 4.35, label: 'Бельгия', isoNum: '056' },
  LU: { lat: 49.61, lon: 6.13, label: 'Люксембург', isoNum: '442' },
  GB: { lat: 51.51, lon: -0.13, label: 'Великобритания', isoNum: '826' },
  IE: { lat: 53.35, lon: -6.26, label: 'Ирландия', isoNum: '372' },
  FR: { lat: 48.86, lon: 2.35, label: 'Франция', isoNum: '250' },
  CH: { lat: 47.37, lon: 8.54, label: 'Швейцария', isoNum: '756' },
  AT: { lat: 48.21, lon: 16.37, label: 'Австрия', isoNum: '040' },
  CZ: { lat: 50.08, lon: 14.44, label: 'Чехия', isoNum: '203' },
  SK: { lat: 48.15, lon: 17.11, label: 'Словакия', isoNum: '703' },
  HU: { lat: 47.5, lon: 19.04, label: 'Венгрия', isoNum: '348' },
  IT: { lat: 45.46, lon: 9.19, label: 'Италия', isoNum: '380' },
  ES: { lat: 40.42, lon: -3.7, label: 'Испания', isoNum: '724' },
  PT: { lat: 38.72, lon: -9.14, label: 'Португалия', isoNum: '620' },
  GR: { lat: 37.98, lon: 23.73, label: 'Греция', isoNum: '300' },
  CY: { lat: 35.19, lon: 33.38, label: 'Кипр', isoNum: '196' },
  MT: { lat: 35.9, lon: 14.51, label: 'Мальта', isoNum: '470' },
  UA: { lat: 50.45, lon: 30.52, label: 'Украина', isoNum: '804' },
  BY: { lat: 53.9, lon: 27.57, label: 'Беларусь', isoNum: '112' },
  MD: { lat: 47.01, lon: 28.86, label: 'Молдова', isoNum: '498' },
  RO: { lat: 44.43, lon: 26.1, label: 'Румыния', isoNum: '642' },
  BG: { lat: 42.7, lon: 23.32, label: 'Болгария', isoNum: '100' },
  RS: { lat: 44.82, lon: 20.46, label: 'Сербия', isoNum: '688' },
  HR: { lat: 45.81, lon: 15.98, label: 'Хорватия', isoNum: '191' },
  SI: { lat: 46.06, lon: 14.51, label: 'Словения', isoNum: '705' },
  AL: { lat: 41.33, lon: 19.82, label: 'Албания', isoNum: '008' },
  TR: { lat: 41.01, lon: 28.98, label: 'Турция', isoNum: '792' },
  GE: { lat: 41.72, lon: 44.83, label: 'Грузия', isoNum: '268' },
  AM: { lat: 40.18, lon: 44.51, label: 'Армения', isoNum: '051' },
  AZ: { lat: 40.41, lon: 49.87, label: 'Азербайджан', isoNum: '031' },
  KZ: { lat: 51.17, lon: 71.43, label: 'Казахстан', isoNum: '398' },
  UZ: { lat: 41.3, lon: 69.24, label: 'Узбекистан', isoNum: '860' },
  AE: { lat: 25.2, lon: 55.27, label: 'ОАЭ', isoNum: '784' },
  IL: { lat: 32.09, lon: 34.78, label: 'Израиль', isoNum: '376' },
  SA: { lat: 24.71, lon: 46.68, label: 'Саудовская Аравия', isoNum: '682' },
  US: { lat: 40.71, lon: -74.01, label: 'США', isoNum: '840' },
  CA: { lat: 43.65, lon: -79.38, label: 'Канада', isoNum: '124' },
  MX: { lat: 19.43, lon: -99.13, label: 'Мексика', isoNum: '484' },
  BR: { lat: -23.55, lon: -46.63, label: 'Бразилия', isoNum: '076' },
  AR: { lat: -34.6, lon: -58.38, label: 'Аргентина', isoNum: '032' },
  CL: { lat: -33.45, lon: -70.67, label: 'Чили', isoNum: '152' },
  CO: { lat: 4.71, lon: -74.07, label: 'Колумбия', isoNum: '170' },
  ZA: { lat: -26.2, lon: 28.05, label: 'ЮАР', isoNum: '710' },
  JP: { lat: 35.68, lon: 139.69, label: 'Япония', isoNum: '392' },
  KR: { lat: 37.57, lon: 126.98, label: 'Корея', isoNum: '410' },
  TW: { lat: 25.03, lon: 121.57, label: 'Тайвань', isoNum: '158' },
  CN: { lat: 39.9, lon: 116.41, label: 'Китай', isoNum: '156' },
  HK: { lat: 22.32, lon: 114.17, label: 'Гонконг', isoNum: '344', fallbackIsoNum: '156' },
  SG: { lat: 1.35, lon: 103.82, label: 'Сингапур', isoNum: '702', fallbackIsoNum: '458' },
  MY: { lat: 3.14, lon: 101.69, label: 'Малайзия', isoNum: '458' },
  TH: { lat: 13.76, lon: 100.5, label: 'Таиланд', isoNum: '764' },
  VN: { lat: 21.03, lon: 105.85, label: 'Вьетнам', isoNum: '704' },
  ID: { lat: -6.21, lon: 106.85, label: 'Индонезия', isoNum: '360' },
  PH: { lat: 14.6, lon: 120.98, label: 'Филиппины', isoNum: '608' },
  IN: { lat: 19.08, lon: 72.88, label: 'Индия', isoNum: '356' },
  AU: { lat: -33.87, lon: 151.21, label: 'Австралия', isoNum: '036' },
  NZ: { lat: -36.85, lon: 174.76, label: 'Новая Зеландия', isoNum: '554' },
  EU: { lat: 50.11, lon: 10.5, label: 'Европа', isoNum: '276' },
  GL: { lat: 50.11, lon: 10.5, label: 'Узел', isoNum: '276' },
}

// Major global metro coordinates for subtle night-hemisphere warmth when Day/Night is enabled
const NIGHT_CITY_HUBS: ReadonlyArray<readonly [number, number]> = [
  [55.75, 37.62], // Moscow
  [59.93, 30.36], // Saint Petersburg
  [51.51, -0.13], // London
  [48.86, 2.35], // Paris
  [52.52, 13.4], // Berlin
  [52.37, 4.9], // Amsterdam
  [40.42, -3.7], // Madrid
  [41.9, 12.5], // Rome
  [41.01, 28.98], // Istanbul
  [25.2, 55.27], // Dubai
  [40.71, -74.01], // New York
  [34.05, -118.24], // Los Angeles
  [41.88, -87.63], // Chicago
  [43.65, -79.38], // Toronto
  [-23.55, -46.63], // Sao Paulo
  [-34.6, -58.38], // Buenos Aires
  [35.68, 139.69], // Tokyo
  [37.57, 126.98], // Seoul
  [22.32, 114.17], // Hong Kong
  [31.23, 121.47], // Shanghai
  [1.35, 103.82], // Singapore
  [19.08, 72.88], // Mumbai
  [-33.87, 151.21], // Sydney
  [30.04, 31.24], // Cairo
  [-26.2, 28.05], // Johannesburg
]

const ISO_NUM_TO_ISO2: Record<string, string> = (() => {
  const map: Record<string, string> = {}
  for (const [iso2, meta] of Object.entries(COUNTRY_META)) {
    if (iso2 === 'EU' || iso2 === 'GL') continue
    if (!map[meta.isoNum]) map[meta.isoNum] = iso2
  }
  return map
})()

// Precomputed 3D unit vectors for night cities
const NIGHT_CITY_VECS: ReadonlyArray<readonly [number, number, number, number, number]> =
  NIGHT_CITY_HUBS.map(([lat, lon]) => {
    const p = lat * DEG
    const l = lon * DEG
    return [Math.cos(p) * Math.cos(l), Math.cos(p) * Math.sin(l), Math.sin(p), lon, lat] as const
  })

interface PreparedRing {
  lonLat: Float32Array
  unit3D: Float32Array
  minLon: number
  maxLon: number
  minLat: number
  maxLat: number
}

interface PreparedPolygon {
  outer: PreparedRing
  holes: PreparedRing[]
}

interface PreparedCountry {
  id: string
  iso2: string
  name: string
  polygons: PreparedPolygon[]
  minLon: number
  maxLon: number
  minLat: number
  maxLat: number
  cx3: number
  cy3: number
  cz3: number
  cullDot: number
  path2D: Path2D | null
}

interface PreparedLine {
  unit3D: Float32Array
}

export interface WorldAtlasDataset {
  resolution: '110m' | '50m'
  countries: PreparedCountry[]
  countryById: Map<string, PreparedCountry>
  borders3D: PreparedLine[]
  allLandPath2D: Path2D | null
  bordersPath2D: Path2D | null
}

function project2DNorm(lon: number, lat: number): [number, number] {
  return [lon + 180, MAP_MAX_LAT - lat]
}

function addRingToPath2D(path: Path2D, lonLat: Float32Array): void {
  const n = lonLat.length / 2
  if (n < 3) return
  let prevLon = lonLat[0]
  for (let i = 0; i < n; i++) {
    const lon = lonLat[i * 2]
    const lat = lonLat[i * 2 + 1]
    const x = lon + 180
    const y = MAP_MAX_LAT - lat
    const jump = i > 0 && Math.abs(lon - prevLon) > 170
    if (i === 0 || jump) path.moveTo(x, y)
    else path.lineTo(x, y)
    prevLon = lon
  }
  path.closePath()
}

function prepareRing(rawRing: number[][]): PreparedRing | null {
  const n = rawRing.length
  if (n < 3) return null
  const lonLat = new Float32Array(n * 2)
  const unit3D = new Float32Array(n * 3)
  let minLon = 180
  let maxLon = -180
  let minLat = 90
  let maxLat = -90

  for (let i = 0; i < n; i++) {
    const lon = rawRing[i][0]
    const lat = rawRing[i][1]
    lonLat[i * 2] = lon
    lonLat[i * 2 + 1] = lat
    if (lon < minLon) minLon = lon
    if (lon > maxLon) maxLon = lon
    if (lat < minLat) minLat = lat
    if (lat > maxLat) maxLat = lat

    const p = lat * DEG
    const l = lon * DEG
    const cosP = Math.cos(p)
    unit3D[i * 3] = cosP * Math.cos(l)
    unit3D[i * 3 + 1] = cosP * Math.sin(l)
    unit3D[i * 3 + 2] = Math.sin(p)
  }

  return { lonLat, unit3D, minLon, maxLon, minLat, maxLat }
}

function parseWorldAtlas(
  rawJson: unknown,
  resolution: '110m' | '50m',
): WorldAtlasDataset {
  const topo = rawJson as Topology<{ countries: GeometryCollection<{ name?: string }> }>
  const fc = feature(topo, topo.objects.countries)
  const canUsePath2D = typeof Path2D !== 'undefined'
  const allLandPath2D = canUsePath2D ? new Path2D() : null
  const countries: PreparedCountry[] = []
  const countryById = new Map<string, PreparedCountry>()

  for (let fi = 0; fi < fc.features.length; fi++) {
    const f = fc.features[fi]
    const rawId =
      f.id != null && String(f.id).trim() !== ''
        ? String(f.id).padStart(3, '0')
        : `extra-${fi}`
    // Exclude Antarctica (010) to maximize usable land area for VPN routes
    if (rawId === '010') continue
    const geom = f.geometry
    if (!geom) continue

    const rawPolys: number[][][][] =
      geom.type === 'Polygon'
        ? [geom.coordinates]
        : geom.type === 'MultiPolygon'
          ? geom.coordinates
          : []
    if (rawPolys.length === 0) continue

    const polygons: PreparedPolygon[] = []
    const countryPath = canUsePath2D ? new Path2D() : null
    let minLon = 180
    let maxLon = -180
    let minLat = 90
    let maxLat = -90
    let sumX = 0
    let sumY = 0
    let sumZ = 0
    let vCount = 0

    for (const poly of rawPolys) {
      if (!poly.length) continue
      const outer = prepareRing(poly[0])
      if (!outer) continue
      const holes: PreparedRing[] = []
      for (let h = 1; h < poly.length; h++) {
        const hole = prepareRing(poly[h])
        if (hole) holes.push(hole)
      }
      polygons.push({ outer, holes })

      if (outer.minLon < minLon) minLon = outer.minLon
      if (outer.maxLon > maxLon) maxLon = outer.maxLon
      if (outer.minLat < minLat) minLat = outer.minLat
      if (outer.maxLat > maxLat) maxLat = outer.maxLat

      if (countryPath) {
        addRingToPath2D(countryPath, outer.lonLat)
        for (const h of holes) addRingToPath2D(countryPath, h.lonLat)
      }
      if (allLandPath2D) {
        addRingToPath2D(allLandPath2D, outer.lonLat)
        for (const h of holes) addRingToPath2D(allLandPath2D, h.lonLat)
      }

      const u = outer.unit3D
      const step = Math.max(1, Math.floor(u.length / 3 / 24))
      for (let k = 0; k < u.length; k += step * 3) {
        sumX += u[k]
        sumY += u[k + 1]
        sumZ += u[k + 2]
        vCount++
      }
    }

    if (polygons.length === 0) continue

    // Compute approximate bounding spherical cap for fast back-hemisphere culling
    const cLen = Math.hypot(sumX, sumY, sumZ) || 1
    const cx3 = sumX / cLen
    const cy3 = sumY / cLen
    const cz3 = sumZ / cLen
    let minDot = 1
    for (const p of polygons) {
      const u = p.outer.unit3D
      for (let k = 0; k < u.length; k += 3) {
        const d = u[k] * cx3 + u[k + 1] * cy3 + u[k + 2] * cz3
        if (d < minDot) minDot = d
      }
    }
    const maxAngle = Math.acos(Math.max(-1, Math.min(1, minDot)))
    const cullDot = -Math.sin(Math.min(Math.PI / 2, maxAngle + 0.08))

    const iso2 = ISO_NUM_TO_ISO2[rawId] || ''
    const ruName = iso2 ? COUNTRY_META[iso2]?.label : undefined
    const rawName = (f.properties as { name?: string } | undefined)?.name || rawId

    const prepared: PreparedCountry = {
      id: rawId,
      iso2,
      name: ruName || rawName,
      polygons,
      minLon,
      maxLon,
      minLat,
      maxLat,
      cx3,
      cy3,
      cz3,
      cullDot,
      path2D: countryPath,
    }
    countries.push(prepared)
    countryById.set(rawId, prepared)
  }

  // Internal country borders mesh
  const borderMesh = mesh(topo, topo.objects.countries, (a, b) => a !== b)
  const rawBorderLines: number[][][] =
    borderMesh.type === 'MultiLineString' ? borderMesh.coordinates : []
  const borders3D: PreparedLine[] = []
  const bordersPath2D = canUsePath2D ? new Path2D() : null

  for (const line of rawBorderLines) {
    if (line.length < 2) continue
    // Filter out Antarctic borders
    let hasNonAntarctic = false
    for (let i = 0; i < line.length; i++) {
      if (line[i][1] >= MAP_MIN_LAT) {
        hasNonAntarctic = true
        break
      }
    }
    if (!hasNonAntarctic) continue

    const unit3D = new Float32Array(line.length * 3)
    let prevLon = line[0][0]
    let started2D = false

    for (let i = 0; i < line.length; i++) {
      const lon = line[i][0]
      const lat = line[i][1]
      const p = lat * DEG
      const l = lon * DEG
      const cosP = Math.cos(p)
      unit3D[i * 3] = cosP * Math.cos(l)
      unit3D[i * 3 + 1] = cosP * Math.sin(l)
      unit3D[i * 3 + 2] = Math.sin(p)

      if (bordersPath2D) {
        if (lat < MAP_MIN_LAT) {
          started2D = false
        } else {
          const x = lon + 180
          const y = MAP_MAX_LAT - lat
          const jump = started2D && Math.abs(lon - prevLon) > 170
          if (!started2D || jump) bordersPath2D.moveTo(x, y)
          else bordersPath2D.lineTo(x, y)
          started2D = true
        }
        prevLon = lon
      }
    }
    borders3D.push({ unit3D })
  }

  return {
    resolution,
    countries,
    countryById,
    borders3D,
    allLandPath2D,
    bordersPath2D,
  }
}

// Parse 110m ONCE at module load (<2ms) for instant startup
const WORLD_ATLAS_110M: WorldAtlasDataset = parseWorldAtlas(worldAtlas110mRaw, '110m')

let cachedAtlas50m: WorldAtlasDataset | null = null
let pendingAtlas50m: Promise<WorldAtlasDataset> | null = null

export function getCachedHighResAtlas(): WorldAtlasDataset | null {
  return cachedAtlas50m
}

// Lazy-load countries-50m.json ONLY when zoom > 1.8x or FullMapModal opens, cached in memory
export function ensureHighResAtlas(): Promise<WorldAtlasDataset> {
  if (cachedAtlas50m) return Promise.resolve(cachedAtlas50m)
  if (pendingAtlas50m) return pendingAtlas50m
  pendingAtlas50m = import('world-atlas/countries-50m.json')
    .then((mod) => {
      const raw = (mod as { default?: unknown }).default ?? mod
      cachedAtlas50m = parseWorldAtlas(raw, '50m')
      return cachedAtlas50m
    })
    .catch(() => WORLD_ATLAS_110M)
  return pendingAtlas50m
}

// Precomputed 3D graticule lines (coarse 30 deg & fine 15 deg)
function buildGraticule3D(stepDeg: number): Float32Array[] {
  const lines: Float32Array[] = []
  for (let lat = -60; lat <= 60; lat += stepDeg) {
    const pts: number[] = []
    for (let lon = -180; lon <= 180; lon += 6) {
      const p = lat * DEG
      const l = lon * DEG
      pts.push(Math.cos(p) * Math.cos(l), Math.cos(p) * Math.sin(l), Math.sin(p))
    }
    lines.push(new Float32Array(pts))
  }
  for (let lon = -180 + stepDeg; lon <= 180; lon += stepDeg) {
    const pts: number[] = []
    for (let lat = -78; lat <= 78; lat += 6) {
      const p = lat * DEG
      const l = lon * DEG
      pts.push(Math.cos(p) * Math.cos(l), Math.cos(p) * Math.sin(l), Math.sin(p))
    }
    lines.push(new Float32Array(pts))
  }
  return lines
}

const GRATICULE_3D_COARSE = buildGraticule3D(30)
const GRATICULE_3D_FINE = buildGraticule3D(15)

export function computeGreatCircleKm(
  lat1: number,
  lon1: number,
  lat2: number,
  lon2: number,
): number {
  const earthRadiusKm = 6371
  const dLat = (lat2 - lat1) * DEG
  const dLon = (lon2 - lon1) * DEG
  const sinDLat = Math.sin(dLat / 2)
  const sinDLon = Math.sin(dLon / 2)
  const a =
    sinDLat * sinDLat +
    Math.cos(lat1 * DEG) * Math.cos(lat2 * DEG) * sinDLon * sinDLon
  return Math.round(2 * earthRadiusKm * Math.atan2(Math.sqrt(a), Math.sqrt(Math.max(0, 1 - a))))
}

export function formatDistanceKm(km: number): string {
  if (!Number.isFinite(km) || km < 1) return '< 1 км'
  return `~${km.toString().replace(/\B(?=(\d{3})+(?!\d))/g, ' ')} км`
}

function toUnitVec(lat: number, lon: number): [number, number, number] {
  const p = lat * DEG
  const l = lon * DEG
  return [Math.cos(p) * Math.cos(l), Math.cos(p) * Math.sin(l), Math.sin(p)]
}

function computeSubsolarPoint(date: Date): { lat: number; lon: number; vec: [number, number, number] } {
  const startOfYear = Date.UTC(date.getUTCFullYear(), 0, 0)
  const dayOfYear = (date.getTime() - startOfYear) / 86400000
  const gamma = ((2 * Math.PI) / 365) * (dayOfYear - 1)
  const declRad =
    0.006918 -
    0.399912 * Math.cos(gamma) +
    0.070257 * Math.sin(gamma) -
    0.006758 * Math.cos(2 * gamma) +
    0.000907 * Math.sin(2 * gamma) -
    0.002697 * Math.cos(3 * gamma) +
    0.00148 * Math.sin(3 * gamma)
  const lat = declRad / DEG

  const eqTimeMin =
    229.18 *
    (0.000075 +
      0.001868 * Math.cos(gamma) -
      0.032077 * Math.sin(gamma) -
      0.014615 * Math.cos(2 * gamma) -
      0.040849 * Math.sin(2 * gamma))

  const utcMinutes =
    date.getUTCHours() * 60 + date.getUTCMinutes() + date.getUTCSeconds() / 60
  let lon = 180 - (utcMinutes + eqTimeMin) / 4
  lon = ((((lon + 180) % 360) + 360) % 360) - 180
  return { lat, lon, vec: toUnitVec(lat, lon) }
}

function getWorkingLatencyMs(entry?: MapProbeEntry): number | null {
  if (!entry) return null
  const qs = entry.quickStatus
  if (typeof qs === 'string' && (qs === 'timeout' || qs === 'error')) return null
  if (typeof entry.latencyMs !== 'number' || !Number.isFinite(entry.latencyMs)) return null
  if (entry.latencyMs < 0) return null
  if (entry.latencyMs === 0 && qs !== 'ok' && entry.locationAlive !== true) return null
  return Math.round(entry.latencyMs)
}

export function buildCountryNodes(
  profiles?: MapProfileItem[],
  probeResults?: Record<string, MapProbeEntry>,
): CountryNodeSummary[] {
  if (!profiles || profiles.length === 0) return []
  const byIso = new Map<string, { count: number; bestPingMs: number | null }>()

  for (const p of profiles) {
    const iso2 = (p.country || '').trim().toUpperCase()
    if (!iso2 || iso2 === 'EU' || iso2 === 'GL') continue
    if (!COUNTRY_META[iso2]) continue
    const rec = byIso.get(iso2) || { count: 0, bestPingMs: null }
    rec.count += 1
    const ping = getWorkingLatencyMs(probeResults?.[p.id])
    if (ping !== null && (rec.bestPingMs === null || ping < rec.bestPingMs)) {
      rec.bestPingMs = ping
    }
    byIso.set(iso2, rec)
  }

  const list: CountryNodeSummary[] = []
  for (const [iso2, rec] of byIso.entries()) {
    const meta = COUNTRY_META[iso2]
    let tier: CountryNodeSummary['tier'] = 'unprobed'
    if (rec.bestPingMs !== null) {
      if (rec.bestPingMs <= 120) tier = 'fast'
      else if (rec.bestPingMs <= 300) tier = 'medium'
      else tier = 'slow'
    }
    list.push({
      iso2,
      meta,
      nodeCount: rec.count,
      bestPingMs: rec.bestPingMs,
      tier,
    })
  }

  list.sort((a, b) => {
    const pa = a.bestPingMs ?? 999999
    const pb = b.bestPingMs ?? 999999
    if (pa !== pb) return pa - pb
    if (b.nodeCount !== a.nodeCount) return b.nodeCount - a.nodeCount
    return a.meta.label.localeCompare(b.meta.label, 'ru')
  })
  return list
}

export function getTierColors(tier: CountryNodeSummary['tier']): {
  fill: string
  rim: string
  glow: string
  text: string
} {
  switch (tier) {
    case 'fast':
      return {
        fill: '#10B981',
        rim: '#6EE7B7',
        glow: 'rgba(16, 185, 129, 0.34)',
        text: 'text-[#10B981]',
      }
    case 'medium':
      return {
        fill: '#F59E0B',
        rim: '#FDE68A',
        glow: 'rgba(245, 158, 11, 0.32)',
        text: 'text-[#F59E0B]',
      }
    case 'slow':
      return {
        fill: '#F97316',
        rim: '#FDBA74',
        glow: 'rgba(249, 115, 22, 0.30)',
        text: 'text-[#FB923C]',
      }
    default:
      return {
        fill: '#94A3B8',
        rim: '#CBD5E1',
        glow: 'rgba(148, 163, 184, 0.22)',
        text: 'text-[#94A3B8]',
      }
  }
}

function pointInRing(lon: number, lat: number, lonLat: Float32Array): boolean {
  let inside = false
  const n = lonLat.length / 2
  for (let i = 0, j = n - 1; i < n; j = i++) {
    const xi = lonLat[i * 2]
    const yi = lonLat[i * 2 + 1]
    const xj = lonLat[j * 2]
    const yj = lonLat[j * 2 + 1]
    if (Math.abs(xi - xj) > 170) continue
    const intersect =
      yi > lat !== yj > lat &&
      lon < ((xj - xi) * (lat - yi)) / (yj - yi + 1e-12) + xi
    if (intersect) inside = !inside
  }
  return inside
}

function hitTestCountryAtLonLat(
  dataset: WorldAtlasDataset,
  lon: number,
  lat: number,
): PreparedCountry | null {
  if (lat < MAP_MIN_LAT || lat > MAP_MAX_LAT) return null
  for (let i = 0; i < dataset.countries.length; i++) {
    const c = dataset.countries[i]
    if (lon < c.minLon || lon > c.maxLon || lat < c.minLat || lat > c.maxLat) continue
    for (let p = 0; p < c.polygons.length; p++) {
      const poly = c.polygons[p]
      const o = poly.outer
      if (lon < o.minLon || lon > o.maxLon || lat < o.minLat || lat > o.maxLat) continue
      if (!pointInRing(lon, lat, o.lonLat)) continue
      let inHole = false
      for (let h = 0; h < poly.holes.length; h++) {
        const hole = poly.holes[h]
        if (
          lon >= hole.minLon &&
          lon <= hole.maxLon &&
          lat >= hole.minLat &&
          lat <= hole.maxLat &&
          pointInRing(lon, lat, hole.lonLat)
        ) {
          inHole = true
          break
        }
      }
      if (!inHole) return c
    }
  }
  return null
}

function wrapLon(lon: number): number {
  return ((((lon + 180) % 360) + 360) % 360) - 180
}

function shortestLonDelta(fromLon: number, toLon: number): number {
  let d = wrapLon(toLon) - wrapLon(fromLon)
  if (d > 180) d -= 360
  if (d < -180) d += 360
  return d
}

function computeRouteFraming(dest: CountryMeta, isFull: boolean): {
  lon: number
  lat: number
  zoom3D: number
  zoom2D: number
} {
  const a = toUnitVec(ORIGIN_GEO.lat, ORIGIN_GEO.lon)
  const b = toUnitVec(dest.lat, dest.lon)
  const mx = a[0] + b[0]
  const my = a[1] + b[1]
  const mz = a[2] + b[2]
  const mLen = Math.hypot(mx, my, mz)
  const midLat =
    mLen < 1e-4 ? dest.lat : Math.asin(Math.max(-1, Math.min(1, mz / mLen))) / DEG
  const midLon = mLen < 1e-4 ? dest.lon : Math.atan2(my, mx) / DEG

  const dot = Math.max(-1, Math.min(1, a[0] * b[0] + a[1] * b[1] + a[2] * b[2]))
  const omegaDeg = Math.acos(dot) / DEG

  let zoom3D = 1.0
  let zoom2D = 1.0
  if (omegaDeg < 18) {
    zoom3D = isFull ? 1.55 : 1.12
    zoom2D = isFull ? 2.15 : 1.35
  } else if (omegaDeg < 35) {
    zoom3D = isFull ? 1.3 : 1.05
    zoom2D = isFull ? 1.65 : 1.15
  } else if (omegaDeg < 65) {
    zoom3D = isFull ? 1.12 : 1.0
    zoom2D = isFull ? 1.25 : 1.0
  }

  return {
    lon: wrapLon(midLon),
    lat: Math.max(-68, Math.min(68, midLat)),
    zoom3D,
    zoom2D,
  }
}

interface ViewBasis3D {
  rx: number
  ry: number
  rz: number
  ux: number
  uy: number
  uz: number
  fx: number
  fy: number
  fz: number
}

function computeViewBasis3D(centerLon: number, centerLat: number): ViewBasis3D {
  const phi0 = centerLat * DEG
  const lam0 = centerLon * DEG
  const sinP = Math.sin(phi0)
  const cosP = Math.cos(phi0)
  const sinL = Math.sin(lam0)
  const cosL = Math.cos(lam0)

  return {
    rx: -sinL,
    ry: cosL,
    rz: 0,
    ux: -sinP * cosL,
    uy: -sinP * sinL,
    uz: cosP,
    fx: cosP * cosL,
    fy: cosP * sinL,
    fz: sinP,
  }
}

// Trace a polygon ring on the 3D orthographic globe with clean horizon limb clamping
function traceRing3D(
  ctx: CanvasRenderingContext2D,
  unit3D: Float32Array,
  basis: ViewBasis3D,
  cx: number,
  cy: number,
  radius: number,
): boolean {
  const n = unit3D.length / 3
  if (n < 3) return false

  let anyVisible = false
  for (let i = 0; i < n; i++) {
    const k = i * 3
    if (unit3D[k] * basis.fx + unit3D[k + 1] * basis.fy + unit3D[k + 2] * basis.fz >= -0.01) {
      anyVisible = true
      break
    }
  }
  if (!anyVisible) return false

  const limbR = radius * 1.006
  const projectPt = (vx: number, vy: number, vz: number): [number, number] => {
    const px = vx * basis.rx + vy * basis.ry + vz * basis.rz
    const py = vx * basis.ux + vy * basis.uy + vz * basis.uz
    const pz = vx * basis.fx + vy * basis.fy + vz * basis.fz
    if (pz >= 0) {
      return [cx + px * radius, cy - py * radius]
    }
    const len = Math.hypot(px, py)
    if (len < 1e-4) return [cx, cy - limbR]
    return [cx + (px / len) * limbR, cy - (py / len) * limbR]
  }

  let prevX = unit3D[0]
  let prevY = unit3D[1]
  let prevZ = unit3D[2]
  let prevDot = prevX * basis.fx + prevY * basis.fy + prevZ * basis.fz
  const [sx0, sy0] = projectPt(prevX, prevY, prevZ)
  let lastSx = sx0
  let lastSy = sy0
  ctx.moveTo(sx0, sy0)

  for (let i = 1; i <= n; i++) {
    const idx = (i === n ? 0 : i) * 3
    const vx = unit3D[idx]
    const vy = unit3D[idx + 1]
    const vz = unit3D[idx + 2]
    const dot = vx * basis.fx + vy * basis.fy + vz * basis.fz

    // Insert exact horizon crossing point when straddling z = 0
    if ((prevDot >= 0 && dot < 0) || (prevDot < 0 && dot >= 0)) {
      const t = prevDot / (prevDot - dot)
      const ix = prevX + (vx - prevX) * t
      const iy = prevY + (vy - prevY) * t
      const iz = prevZ + (vz - prevZ) * t
      const iLen = Math.hypot(ix, iy, iz) || 1
      const [hx, hy] = projectPt(ix / iLen, iy / iLen, iz / iLen)
      ctx.lineTo(hx, hy)
      lastSx = hx
      lastSy = hy
    }

    const [sx, sy] = projectPt(vx, vy, vz)
    // Sub-pixel screen-space decimation keeps 50m high-res 3D rendering <1.5ms/frame
    if (i === n || Math.abs(sx - lastSx) + Math.abs(sy - lastSy) >= 0.75) {
      ctx.lineTo(sx, sy)
      lastSx = sx
      lastSy = sy
    }
    prevX = vx
    prevY = vy
    prevZ = vz
    prevDot = dot
  }
  ctx.closePath()
  return true
}

// Trace an open polyline (border or graticule) clipped cleanly at the 3D horizon
function traceOpenLine3D(
  ctx: CanvasRenderingContext2D,
  unit3D: Float32Array,
  basis: ViewBasis3D,
  cx: number,
  cy: number,
  radius: number,
): void {
  const n = unit3D.length / 3
  if (n < 2) return

  let prevX = unit3D[0]
  let prevY = unit3D[1]
  let prevZ = unit3D[2]
  let prevDot = prevX * basis.fx + prevY * basis.fy + prevZ * basis.fz
  let drawing = false
  let lastSx = 0
  let lastSy = 0

  if (prevDot >= 0) {
    const px = prevX * basis.rx + prevY * basis.ry + prevZ * basis.rz
    const py = prevX * basis.ux + prevY * basis.uy + prevZ * basis.uz
    lastSx = cx + px * radius
    lastSy = cy - py * radius
    ctx.moveTo(lastSx, lastSy)
    drawing = true
  }

  for (let i = 1; i < n; i++) {
    const k = i * 3
    const vx = unit3D[k]
    const vy = unit3D[k + 1]
    const vz = unit3D[k + 2]
    const dot = vx * basis.fx + vy * basis.fy + vz * basis.fz

    if (prevDot >= 0 && dot >= 0) {
      const px = vx * basis.rx + vy * basis.ry + vz * basis.rz
      const py = vx * basis.ux + vy * basis.uy + vz * basis.uz
      const sx = cx + px * radius
      const sy = cy - py * radius
      if (!drawing) {
        const ppx = prevX * basis.rx + prevY * basis.ry + prevZ * basis.rz
        const ppy = prevX * basis.ux + prevY * basis.uy + prevZ * basis.uz
        const psx = cx + ppx * radius
        const psy = cy - ppy * radius
        ctx.moveTo(psx, psy)
        ctx.lineTo(sx, sy)
        lastSx = sx
        lastSy = sy
      } else if (i === n - 1 || Math.abs(sx - lastSx) + Math.abs(sy - lastSy) >= 0.75) {
        ctx.lineTo(sx, sy)
        lastSx = sx
        lastSy = sy
      }
      drawing = true
    } else if (prevDot >= 0 && dot < 0) {
      const t = prevDot / (prevDot - dot)
      const ix = prevX + (vx - prevX) * t
      const iy = prevY + (vy - prevY) * t
      const iz = prevZ + (vz - prevZ) * t
      const iLen = Math.hypot(ix, iy, iz) || 1
      const px = (ix / iLen) * basis.rx + (iy / iLen) * basis.ry + (iz / iLen) * basis.rz
      const py = (ix / iLen) * basis.ux + (iy / iLen) * basis.uy + (iz / iLen) * basis.uz
      const hx = cx + px * radius
      const hy = cy - py * radius
      ctx.lineTo(hx, hy)
      lastSx = hx
      lastSy = hy
      drawing = false
    } else if (prevDot < 0 && dot >= 0) {
      const t = prevDot / (prevDot - dot)
      const ix = prevX + (vx - prevX) * t
      const iy = prevY + (vy - prevY) * t
      const iz = prevZ + (vz - prevZ) * t
      const iLen = Math.hypot(ix, iy, iz) || 1
      const hpx = (ix / iLen) * basis.rx + (iy / iLen) * basis.ry + (iz / iLen) * basis.rz
      const hpy = (ix / iLen) * basis.ux + (iy / iLen) * basis.uy + (iz / iLen) * basis.uz
      const px = vx * basis.rx + vy * basis.ry + vz * basis.rz
      const py = vx * basis.ux + vy * basis.uy + vz * basis.uz
      const sx = cx + px * radius
      const sy = cy - py * radius
      ctx.moveTo(cx + hpx * radius, cy - hpy * radius)
      ctx.lineTo(sx, sy)
      lastSx = sx
      lastSy = sy
      drawing = true
    } else {
      drawing = false
    }

    prevX = vx
    prevY = vy
    prevZ = vz
    prevDot = dot
  }
}

interface GreatCircleSample {
  lat: number
  lon: number
  vx: number
  vy: number
  vz: number
  t: number
  lift: number
}

function sampleGreatCircleRoute(
  oLat: number,
  oLon: number,
  dLat: number,
  dLon: number,
  steps = 48,
): GreatCircleSample[] {
  const a = toUnitVec(oLat, oLon)
  const b = toUnitVec(dLat, dLon)
  const dot = Math.max(-1, Math.min(1, a[0] * b[0] + a[1] * b[1] + a[2] * b[2]))
  const omega = Math.acos(dot)
  const sinO = Math.sin(omega)
  const maxLift = Math.min(0.16, 0.045 + omega * 0.085)

  const samples: GreatCircleSample[] = []
  for (let i = 0; i <= steps; i++) {
    const t = i / steps
    let vx: number
    let vy: number
    let vz: number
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
    vx /= len
    vy /= len
    vz /= len
    const lat = Math.asin(Math.max(-1, Math.min(1, vz))) / DEG
    const lon = Math.atan2(vy, vx) / DEG
    const lift = 1 + Math.sin(Math.PI * t) * maxLift
    samples.push({ lat, lon, vx, vy, vz, t, lift })
  }
  return samples
}

export interface InteractiveMapCanvasProps {
  mode: '3d' | '2d'
  destCode: string
  dest: CountryMeta
  hasRoute: boolean
  isConnected: boolean
  isConnecting: boolean
  dayNight: boolean
  countryNodes: CountryNodeSummary[]
  preferHighRes?: boolean
  paused?: boolean
  compact?: boolean
  onSelectCountry?: (iso2: string) => void
  onHoverChange?: (info: MapHoverInfo | null) => void
  onZoomChange?: (zoom: number) => void
  onHighResChange?: (loaded: boolean) => void
  className?: string
}

interface CameraAnim {
  startMs: number
  durationMs: number
  fromLon: number
  toLon: number
  fromLat: number
  toLat: number
  fromZoom3D: number
  toZoom3D: number
  fromPanX: number
  toPanX: number
  fromPanY: number
  toPanY: number
  fromZoom2D: number
  toZoom2D: number
}

interface ScreenMarker {
  iso2: string
  node: CountryNodeSummary
  x: number
  y: number
}

function readNoAnimPreference(): boolean {
  if (typeof document !== 'undefined' && document.documentElement.classList.contains('vt-no-anim')) {
    return true
  }
  if (typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) {
    return true
  }
  return false
}

function readThemeAccent(): { hex: string; rgb: string } {
  if (typeof document === 'undefined') {
    return { hex: '#06E5E5', rgb: '6, 229, 229' }
  }
  const style = window.getComputedStyle(document.documentElement)
  const rawHex = style.getPropertyValue('--valtis-primary').trim()
  const hex = /^#[0-9A-Fa-f]{6}$/.test(rawHex) ? rawHex : '#06E5E5'
  const rawTriplet = style.getPropertyValue('--valtis-primary-rgb').trim()
  const parts = rawTriplet.split(/[\s,]+/).filter(Boolean)
  if (parts.length === 3 && parts.every((n) => !Number.isNaN(Number(n)))) {
    return { hex, rgb: `${parts[0]}, ${parts[1]}, ${parts[2]}` }
  }
  const clean = hex.replace('#', '')
  const r = Number.parseInt(clean.slice(0, 2), 16)
  const g = Number.parseInt(clean.slice(2, 4), 16)
  const b = Number.parseInt(clean.slice(4, 6), 16)
  return { hex, rgb: `${r}, ${g}, ${b}` }
}

export const InteractiveMapCanvas = forwardRef<MapCanvasHandle, InteractiveMapCanvasProps>(
  function InteractiveMapCanvas(
    {
      mode,
      destCode,
      dest,
      hasRoute,
      isConnected,
      isConnecting,
      dayNight,
      countryNodes,
      preferHighRes = false,
      paused = false,
      compact = false,
      onSelectCountry,
      onHoverChange,
      onZoomChange,
      onHighResChange,
      className = '',
    },
    ref,
  ) {
    const containerRef = useRef<HTMLDivElement | null>(null)
    const canvasRef = useRef<HTMLCanvasElement | null>(null)
    const [atlas, setAtlas] = useState<WorldAtlasDataset>(() =>
      preferHighRes && cachedAtlas50m ? cachedAtlas50m : WORLD_ATLAS_110M,
    )
    const [hoverCard, setHoverCard] = useState<MapHoverInfo | null>(null)
    const [cursorStyle, setCursorStyle] = useState<'grab' | 'grabbing' | 'pointer'>('grab')

    const initialFrame = useMemo(() => computeRouteFraming(dest, !compact), [dest, compact])

    // Mutable engine state (zero React re-renders during drag/inertia/pulse!)
    const camRef = useRef({
      centerLon: initialFrame.lon,
      centerLat: initialFrame.lat,
      zoom3D: initialFrame.zoom3D,
      velLon: 0,
      velLat: 0,
      panX: 0,
      panY: 0,
      zoom2D: initialFrame.zoom2D,
      velPanX: 0,
      velPanY: 0,
      anim: null as CameraAnim | null,
      pulsePhase: 0,
      lastFrameMs: 0,
      lastPulseDrawMs: 0,
      width: 0,
      height: 0,
      dpr: 1,
      dragging: false,
      dragMoved: false,
      pointerId: -1,
      startX: 0,
      startY: 0,
      lastX: 0,
      lastY: 0,
      lastMoveMs: 0,
      hoveredIsoNum: '',
      hoveredIso2: '',
      reportedZoomTenths: -1,
      screenMarkers: [] as ScreenMarker[],
      requested50m: Boolean(preferHighRes && cachedAtlas50m),
      connectAnimStartMs: 0,
      connectBurstUntilMs: 0,
      pendingFrameRedraw: false,
      reducedMotion: readNoAnimPreference(),
      accent: readThemeAccent(),
      docHidden: typeof document !== 'undefined' ? document.hidden : false,
    })

    const rafIdRef = useRef<number>(0)
    const clickTimerRef = useRef<number | null>(null)
    const prevConnectedRef = useRef<boolean>(isConnected)
    const prevConnectingRef = useRef<boolean>(isConnecting)
    const prevDestKeyRef = useRef<string>(`${destCode}:${dest.lat}:${dest.lon}`)

    // Keep latest props accessible inside RAF and event handlers without re-binding listeners
    const propsRef = useRef({
      mode,
      destCode,
      dest,
      hasRoute,
      isConnected,
      isConnecting,
      dayNight,
      countryNodes,
      preferHighRes,
      paused,
      compact,
      atlas,
      onSelectCountry,
      onHoverChange,
      onZoomChange,
      onHighResChange,
    })
    propsRef.current = {
      mode,
      destCode,
      dest,
      hasRoute,
      isConnected,
      isConnecting,
      dayNight,
      countryNodes,
      preferHighRes,
      paused,
      compact,
      atlas,
      onSelectCountry,
      onHoverChange,
      onZoomChange,
      onHighResChange,
    }

    const countryNodesMap = useMemo(() => {
      const m = new Map<string, CountryNodeSummary>()
      for (const n of countryNodes) m.set(n.iso2, n)
      return m
    }, [countryNodes])
    const countryNodesMapRef = useRef(countryNodesMap)
    countryNodesMapRef.current = countryNodesMap

    const routeSamples = useMemo(
      () => sampleGreatCircleRoute(ORIGIN_GEO.lat, ORIGIN_GEO.lon, dest.lat, dest.lon, compact ? 40 : 56),
      [dest.lat, dest.lon, compact],
    )
    const routeSamplesRef = useRef(routeSamples)
    routeSamplesRef.current = routeSamples

    const triggerHighResLoad = useCallback(() => {
      const cam = camRef.current
      if (cam.requested50m) return
      cam.requested50m = true
      void ensureHighResAtlas().then((loaded) => {
        if (loaded.resolution === '50m') {
          setAtlas(loaded)
          propsRef.current.onHighResChange?.(true)
        }
      })
    }, [])

    const get2DMetrics = useCallback((w: number, h: number, zoom2D: number) => {
      const pad = propsRef.current.compact ? 4 : 10
      const baseScale = Math.min((w - pad * 2) / MAP_W, (h - pad * 2) / MAP_H)
      const scale = Math.max(0.1, baseScale * zoom2D)
      const maxPanX = Math.max(0, (MAP_W * scale - (w - pad * 2)) / 2)
      const maxPanY = Math.max(0, (MAP_H * scale - (h - pad * 2)) / 2)
      return { baseScale, scale, maxPanX, maxPanY, pad }
    }, [])

    const clampPan2D = useCallback(
      (panX: number, panY: number, zoom2D: number) => {
        const cam = camRef.current
        if (cam.width <= 0 || cam.height <= 0) return { x: panX, y: panY }
        const { maxPanX, maxPanY } = get2DMetrics(cam.width, cam.height, zoom2D)
        return {
          x: Math.max(-maxPanX, Math.min(maxPanX, panX)),
          y: Math.max(-maxPanY, Math.min(maxPanY, panY)),
        }
      },
      [get2DMetrics],
    )

    const compute2DPanForLonLat = useCallback(
      (lon: number, lat: number, zoom2D: number) => {
        const cam = camRef.current
        if (cam.width <= 0 || cam.height <= 0) return { x: 0, y: 0 }
        const { scale } = get2DMetrics(cam.width, cam.height, zoom2D)
        const [nx, ny] = project2DNorm(lon, lat)
        const rawX = -(nx - MAP_W / 2) * scale
        const rawY = -(ny - MAP_H / 2) * scale
        return clampPan2D(rawX, rawY, zoom2D)
      },
      [clampPan2D, get2DMetrics],
    )

    const reportZoomIfChanged = useCallback((z: number) => {
      const tenths = Math.round(z * 10)
      if (camRef.current.reportedZoomTenths !== tenths) {
        camRef.current.reportedZoomTenths = tenths
        propsRef.current.onZoomChange?.(tenths / 10)
      }
      if (z > 1.8) {
        triggerHighResLoad()
      }
    }, [triggerHighResLoad])

    const drawFrame = useCallback(() => {
      const canvas = canvasRef.current
      if (!canvas) return
      const cam = camRef.current
      const w = cam.width
      const h = cam.height
      if (w <= 0 || h <= 0) return
      const ctx = canvas.getContext('2d')
      if (!ctx) return

      const p = propsRef.current
      const dataset = p.atlas
      const nodesByIso = countryNodesMapRef.current
      const samples = routeSamplesRef.current

      ctx.setTransform(cam.dpr, 0, 0, cam.dpr, 0, 0)
      ctx.clearRect(0, 0, w, h)

      // Ambient dark ocean/space stage background
      const bgGrad = ctx.createLinearGradient(0, 0, 0, h)
      bgGrad.addColorStop(0, '#06090F')
      bgGrad.addColorStop(0.55, '#09101A')
      bgGrad.addColorStop(1, '#0B1320')
      ctx.fillStyle = bgGrad
      ctx.fillRect(0, 0, w, h)

      const accentHex = cam.accent.hex
      const accentRgb = cam.accent.rgb
      const routeAccent = p.isConnected ? '#10B981' : p.isConnecting ? accentHex : '#38BDF8'
      const nowPerf = performance.now()
      const animElapsed =
        cam.connectAnimStartMs > 0 && p.isConnected && !cam.reducedMotion
          ? Math.max(0, nowPerf - cam.connectAnimStartMs)
          : -1
      const inConnectAnim = animElapsed >= 0 && animElapsed < 2600
      // Phase 1 (0..850ms): energetic beam shoots from origin -> destination country
      const beamDrawProgress = inConnectAnim ? Math.min(1, animElapsed / 850) : 1
      // Phase 2 (760..2550ms): arrival shockwave ripples + country glow flash
      const arrivalProgress =
        inConnectAnim && animElapsed >= 760 ? Math.min(1, (animElapsed - 760) / 1790) : -1
      const destGlowBoost =
        p.isConnecting && !cam.reducedMotion
          ? 0.16 * (0.5 + 0.5 * Math.sin(cam.pulsePhase * Math.PI * 4))
          : arrivalProgress >= 0
            ? 0.34 * Math.sin(Math.min(1, arrivalProgress * 1.35) * Math.PI)
            : 0
      const destIsoNum = p.dest.isoNum
      const destFallbackIso = p.dest.fallbackIsoNum
      const activeDestMatch = (id: string) =>
        p.hasRoute && (id === destIsoNum || (destFallbackIso && id === destFallbackIso && !dataset.countryById.has(destIsoNum)))

      const solar = p.dayNight ? computeSubsolarPoint(new Date()) : null
      const screenMarkers: ScreenMarker[] = []

      if (p.mode === '3d') {
        const cx = w / 2
        const cy = h / 2
        const baseR = Math.min(w * 0.445, h * 0.455)
        const radius = baseR * cam.zoom3D
        const basis = computeViewBasis3D(cam.centerLon, cam.centerLat)

        // Subtle atmospheric halo behind sphere harmonized with active theme accent
        const atmoGrad = ctx.createRadialGradient(
          cx,
          cy,
          Math.max(1, radius * 0.86),
          cx,
          cy,
          radius + Math.max(8, baseR * 0.14),
        )
        const atmoColor = p.isConnected ? '16, 185, 129' : accentRgb
        atmoGrad.addColorStop(0, `rgba(${atmoColor}, 0)`)
        atmoGrad.addColorStop(0.68, `rgba(${atmoColor}, 0.13)`)
        atmoGrad.addColorStop(1, `rgba(${atmoColor}, 0)`)
        ctx.fillStyle = atmoGrad
        ctx.beginPath()
        ctx.arc(cx, cy, radius + Math.max(8, baseR * 0.14), 0, Math.PI * 2)
        ctx.fill()

        // Ocean sphere fill with specular spherical shading
        const oceanGrad = ctx.createRadialGradient(
          cx - radius * 0.28,
          cy - radius * 0.32,
          radius * 0.08,
          cx,
          cy,
          radius,
        )
        oceanGrad.addColorStop(0, '#14273E')
        oceanGrad.addColorStop(0.58, '#0A1422')
        oceanGrad.addColorStop(1, '#04080F')

        ctx.save()
        ctx.beginPath()
        ctx.arc(cx, cy, radius, 0, Math.PI * 2)
        ctx.fillStyle = oceanGrad
        ctx.fill()
        ctx.clip()

        // Graticule meridians and parallels
        const gratLines = cam.zoom3D > 2.2 ? GRATICULE_3D_FINE : GRATICULE_3D_COARSE
        ctx.beginPath()
        for (let i = 0; i < gratLines.length; i++) {
          traceOpenLine3D(ctx, gratLines[i], basis, cx, cy, radius)
        }
        ctx.strokeStyle = 'rgba(148, 163, 184, 0.09)'
        ctx.lineWidth = p.compact ? 0.5 : 0.65
        ctx.stroke()

        // Countries (back-hemisphere culled in 1 dot product)
        const baseLandFill = '#172334'
        const baseLandStroke = 'rgba(148, 163, 184, 0.30)'

        ctx.beginPath()
        const specialCountries: PreparedCountry[] = []

        for (let i = 0; i < dataset.countries.length; i++) {
          const c = dataset.countries[i]
          const cDot = c.cx3 * basis.fx + c.cy3 * basis.fy + c.cz3 * basis.fz
          if (cDot < c.cullDot) continue

          const isDest = activeDestMatch(c.id)
          const isOrigin = p.hasRoute && c.id === '643' && !isDest
          const isHovered = cam.hoveredIsoNum === c.id
          const hasProfileNodes = Boolean(c.iso2 && nodesByIso.has(c.iso2))

          if (isDest || isOrigin || isHovered || hasProfileNodes) {
            specialCountries.push(c)
            continue
          }

          for (let j = 0; j < c.polygons.length; j++) {
            const poly = c.polygons[j]
            traceRing3D(ctx, poly.outer.unit3D, basis, cx, cy, radius)
            for (let k = 0; k < poly.holes.length; k++) {
              traceRing3D(ctx, poly.holes[k].unit3D, basis, cx, cy, radius)
            }
          }
        }
        ctx.fillStyle = baseLandFill
        ctx.fill('evenodd')
        ctx.strokeStyle = baseLandStroke
        ctx.lineWidth = p.compact ? 0.45 : 0.55
        ctx.lineJoin = 'round'
        ctx.stroke()

        // Highlighted / active / profile / hovered countries
        for (let i = 0; i < specialCountries.length; i++) {
          const c = specialCountries[i]
          const isDest = activeDestMatch(c.id)
          const isOrigin = p.hasRoute && c.id === '643' && !isDest
          const isHovered = cam.hoveredIsoNum === c.id
          const nodeInfo = c.iso2 ? nodesByIso.get(c.iso2) : undefined

          ctx.beginPath()
          for (let j = 0; j < c.polygons.length; j++) {
            const poly = c.polygons[j]
            traceRing3D(ctx, poly.outer.unit3D, basis, cx, cy, radius)
            for (let k = 0; k < poly.holes.length; k++) {
              traceRing3D(ctx, poly.holes[k].unit3D, basis, cx, cy, radius)
            }
          }

          if (isDest) {
            ctx.fillStyle = p.isConnected
              ? `rgba(16, 185, 129, ${(0.44 + destGlowBoost).toFixed(3)})`
              : `rgba(${accentRgb}, ${(0.34 + destGlowBoost).toFixed(3)})`
            ctx.strokeStyle = p.isConnected
              ? `rgba(110, 231, 183, ${Math.min(1, 0.92 + destGlowBoost * 0.4).toFixed(3)})`
              : `rgba(${accentRgb}, 0.95)`
            ctx.lineWidth = (p.compact ? 0.8 : 1.05) + destGlowBoost * 1.4
          } else if (isOrigin) {
            ctx.fillStyle = isHovered
              ? 'rgba(56, 189, 248, 0.28)'
              : 'rgba(56, 189, 248, 0.18)'
            ctx.strokeStyle = 'rgba(56, 189, 248, 0.55)'
            ctx.lineWidth = p.compact ? 0.6 : 0.75
          } else if (nodeInfo) {
            ctx.fillStyle = isHovered
              ? 'rgba(56, 189, 248, 0.24)'
              : nodeInfo.tier === 'fast'
                ? 'rgba(16, 185, 129, 0.16)'
                : nodeInfo.tier === 'medium'
                  ? 'rgba(245, 158, 11, 0.14)'
                  : 'rgba(148, 163, 184, 0.16)'
            ctx.strokeStyle = isHovered
              ? 'rgba(226, 232, 240, 0.68)'
              : 'rgba(148, 163, 184, 0.42)'
            ctx.lineWidth = isHovered ? 0.9 : 0.55
          } else {
            ctx.fillStyle = '#223247'
            ctx.strokeStyle = 'rgba(226, 232, 240, 0.52)'
            ctx.lineWidth = 0.8
          }

          ctx.fill('evenodd')
          ctx.lineJoin = 'round'
          ctx.stroke()
        }

        // Internal political borders mesh
        ctx.beginPath()
        for (let i = 0; i < dataset.borders3D.length; i++) {
          traceOpenLine3D(ctx, dataset.borders3D[i].unit3D, basis, cx, cy, radius)
        }
        ctx.strokeStyle = 'rgba(226, 232, 240, 0.24)'
        ctx.lineWidth = p.compact ? 0.42 : 0.55
        ctx.lineJoin = 'round'
        ctx.stroke()

        // Real-time Solar Terminator (exact closed-form orthographic half-ellipse)
        if (solar) {
          const [svx, svy, svz] = solar.vec
          const sx = svx * basis.rx + svy * basis.ry + svz * basis.rz
          const sy = svx * basis.ux + svy * basis.uy + svz * basis.uz
          const sz = svx * basis.fx + svy * basis.fy + svz * basis.fz
          const hLen = Math.hypot(sx, sy)

          ctx.save()
          if (hLen < 1e-4) {
            if (sz < 0) {
              ctx.fillStyle = 'rgba(2, 6, 16, 0.56)'
              ctx.fillRect(cx - radius, cy - radius, radius * 2, radius * 2)
            }
          } else {
            const rot = Math.atan2(-sy, sx)
            ctx.translate(cx, cy)
            ctx.rotate(rot)

            ctx.beginPath()
            // Left semicircle (night limb) from top (0,-R) counterclockwise to bottom (0,+R)
            ctx.arc(0, 0, radius + 1, -Math.PI / 2, Math.PI / 2, true)
            // Exact terminator half-ellipse from bottom back to top
            const segs = 48
            for (let i = 0; i <= segs; i++) {
              const theta = Math.PI / 2 - (Math.PI * i) / segs
              const tx = -sz * radius * Math.cos(theta)
              const ty = radius * Math.sin(theta)
              ctx.lineTo(tx, ty)
            }
            ctx.closePath()
            ctx.fillStyle = 'rgba(2, 6, 16, 0.54)'
            ctx.fill()

            // Soft golden-indigo twilight edge along terminator
            ctx.beginPath()
            for (let i = 0; i <= segs; i++) {
              const theta = Math.PI / 2 - (Math.PI * i) / segs
              const tx = -sz * radius * Math.cos(theta)
              const ty = radius * Math.sin(theta)
              if (i === 0) ctx.moveTo(tx, ty)
              else ctx.lineTo(tx, ty)
            }
            ctx.strokeStyle = 'rgba(251, 191, 36, 0.18)'
            ctx.lineWidth = p.compact ? 2.4 : 4.5
            ctx.stroke()
            ctx.strokeStyle = 'rgba(125, 211, 252, 0.16)'
            ctx.lineWidth = p.compact ? 0.9 : 1.4
            ctx.stroke()
          }
          ctx.restore()

          // Warm city lights on the night hemisphere
          for (let i = 0; i < NIGHT_CITY_VECS.length; i++) {
            const [nvx, nvy, nvz] = NIGHT_CITY_VECS[i]
            const vDot = nvx * basis.fx + nvy * basis.fy + nvz * basis.fz
            if (vDot <= 0.04) continue
            const sunDot = nvx * svx + nvy * svy + nvz * svz
            if (sunDot >= -0.02) continue
            const px = nvx * basis.rx + nvy * basis.ry + nvz * basis.rz
            const py = nvx * basis.ux + nvy * basis.uy + nvz * basis.uz
            const gx = cx + px * radius
            const gy = cy - py * radius
            const warmth = Math.min(1, (-sunDot) * 4)
            ctx.fillStyle = `rgba(251, 191, 36, ${(0.22 * warmth).toFixed(3)})`
            ctx.beginPath()
            ctx.arc(gx, gy, p.compact ? 2.6 : 4.2, 0, Math.PI * 2)
            ctx.fill()
            ctx.fillStyle = `rgba(254, 243, 199, ${(0.65 * warmth).toFixed(3)})`
            ctx.beginPath()
            ctx.arc(gx, gy, p.compact ? 0.9 : 1.35, 0, Math.PI * 2)
            ctx.fill()
          }
        }

        // Subtle inner rim vignette for crisp spherical depth
        const rimGrad = ctx.createRadialGradient(cx, cy, radius * 0.84, cx, cy, radius)
        rimGrad.addColorStop(0, 'rgba(0,0,0,0)')
        rimGrad.addColorStop(0.85, 'rgba(0,0,0,0.28)')
        rimGrad.addColorStop(1, 'rgba(56,189,248,0.22)')
        ctx.fillStyle = rimGrad
        ctx.beginPath()
        ctx.arc(cx, cy, radius, 0, Math.PI * 2)
        ctx.fill()

        ctx.restore() // End globe interior clip

        // Outer crisp limb stroke
        ctx.beginPath()
        ctx.arc(cx, cy, radius, 0, Math.PI * 2)
        ctx.strokeStyle = p.isConnected
          ? 'rgba(16, 185, 129, 0.36)'
          : `rgba(${accentRgb}, 0.30)`
        ctx.lineWidth = p.compact ? 0.9 : 1.15
        ctx.stroke()

        // Server hub markers from profiles (sorted back-to-front by z)
        const labelRects: Array<{ x: number; y: number; w: number; h: number }> = []
        for (let i = 0; i < p.countryNodes.length; i++) {
          const node = p.countryNodes[i]
          const [nvx, nvy, nvz] = toUnitVec(node.meta.lat, node.meta.lon)
          const vDot = nvx * basis.fx + nvy * basis.fy + nvz * basis.fz
          if (vDot < 0.02) continue
          const px = nvx * basis.rx + nvy * basis.ry + nvz * basis.rz
          const py = nvx * basis.ux + nvy * basis.uy + nvz * basis.uz
          const mx = cx + px * radius
          const my = cy - py * radius
          screenMarkers.push({ iso2: node.iso2, node, x: mx, y: my })

          const isActiveNode = p.hasRoute && node.iso2 === p.destCode
          const isHoveredNode = cam.hoveredIso2 === node.iso2
          const tc = getTierColors(node.tier)
          const dotR = isActiveNode
            ? p.compact
              ? 3.2
              : 4.5
            : isHoveredNode
              ? p.compact
                ? 3.0
                : 4.2
              : p.compact
                ? 2.2
                : 3.2

          ctx.fillStyle = tc.glow
          ctx.beginPath()
          ctx.arc(mx, my, dotR * (isHoveredNode ? 2.8 : 2.2), 0, Math.PI * 2)
          ctx.fill()

          ctx.fillStyle = tc.fill
          ctx.beginPath()
          ctx.arc(mx, my, dotR, 0, Math.PI * 2)
          ctx.fill()
          ctx.strokeStyle = isHoveredNode ? '#FFFFFF' : '#090D14'
          ctx.lineWidth = isHoveredNode ? 1.3 : 1
          ctx.stroke()

          // Draw non-overlapping ISO2 hub labels in fullscreen or zoomed views
          if ((!p.compact || cam.zoom3D >= 1.7) && !isActiveNode) {
            const lw = 22
            const lh = 12
            const lx = mx + dotR + 4
            const ly = my - 6
            let overlaps = false
            for (const r of labelRects) {
              if (lx < r.x + r.w && lx + lw > r.x && ly < r.y + r.h && ly + lh > r.y) {
                overlaps = true
                break
              }
            }
            if (!overlaps) {
              labelRects.push({ x: lx, y: ly, w: lw, h: lh })
              ctx.font = '600 9px "JetBrains Mono", ui-monospace, monospace'
              ctx.fillStyle = isHoveredNode ? '#F8FAFC' : 'rgba(226, 232, 240, 0.78)'
              ctx.fillText(node.iso2, lx, my + 3)
            }
          }
        }

        // Great-circle elevated route arc (RU -> dest) clipped cleanly by front-hemisphere visibility
        if (p.hasRoute && samples.length > 1) {
          const arcPts: Array<{ x: number; y: number; visible: boolean; t: number }> = []
          for (let i = 0; i < samples.length; i++) {
            const s = samples[i]
            const cosC = s.vx * basis.fx + s.vy * basis.fy + s.vz * basis.fz
            const px = (s.vx * basis.rx + s.vy * basis.ry + s.vz * basis.rz) * s.lift
            const py = (s.vx * basis.ux + s.vy * basis.uy + s.vz * basis.uz) * s.lift
            const visible = cosC >= -0.02
            arcPts.push({ x: cx + px * radius, y: cy - py * radius, visible, t: s.t })
          }

          const traceArcPath = (progress = 1) => {
            const maxIdx = Math.max(1, Math.floor((arcPts.length - 1) * progress))
            ctx.beginPath()
            let open = false
            for (let i = 0; i <= maxIdx; i++) {
              const pt = arcPts[i]
              if (pt.visible) {
                if (!open) ctx.moveTo(pt.x, pt.y)
                else ctx.lineTo(pt.x, pt.y)
                open = true
              } else {
                open = false
              }
            }
          }

          const firstPt = arcPts[0]
          const lastPt = arcPts[arcPts.length - 1]
          const arcGrad = ctx.createLinearGradient(firstPt.x, firstPt.y, lastPt.x, lastPt.y)
          arcGrad.addColorStop(0, '#38BDF8')
          arcGrad.addColorStop(1, routeAccent)

          // Guide track during beam draw-in so full route stays legible
          if (beamDrawProgress < 1) {
            traceArcPath(1)
            ctx.strokeStyle = `rgba(${accentRgb}, 0.16)`
            ctx.lineWidth = p.compact ? 1.1 : 1.5
            ctx.setLineDash(p.compact ? [3, 3] : [5, 4])
            ctx.stroke()
            ctx.setLineDash([])
          }

          // Glow under-stroke
          traceArcPath(beamDrawProgress)
          ctx.strokeStyle = p.isConnected
            ? 'rgba(16, 185, 129, 0.30)'
            : `rgba(${accentRgb}, 0.26)`
          ctx.lineWidth = p.compact ? 4.4 : 6.4
          ctx.lineCap = 'round'
          ctx.setLineDash([])
          ctx.stroke()

          // Main arc line
          traceArcPath(beamDrawProgress)
          ctx.strokeStyle = arcGrad
          ctx.lineWidth = p.isConnected
            ? p.compact
              ? 2.0
              : 2.6
            : p.compact
              ? 1.5
              : 2.0
          ctx.lineCap = 'round'
          if (!p.isConnected) {
            ctx.setLineDash(p.compact ? [4, 3] : [6, 4])
            if (p.isConnecting) ctx.lineDashOffset = -cam.pulsePhase * 48
          } else {
            ctx.setLineDash([])
          }
          ctx.stroke()
          ctx.setLineDash([])

          // Bright comet head while tunnel beam draws into destination country
          if (beamDrawProgress < 1 && !cam.reducedMotion) {
            const headF = beamDrawProgress * (arcPts.length - 1)
            const hi0 = Math.floor(headF)
            const hi1 = Math.min(arcPts.length - 1, hi0 + 1)
            const hf = headF - hi0
            const h0 = arcPts[hi0]
            const h1 = arcPts[hi1]
            if (h0.visible && h1.visible) {
              const hx = h0.x + (h1.x - h0.x) * hf
              const hy = h0.y + (h1.y - h0.y) * hf
              ctx.fillStyle = 'rgba(52, 211, 153, 0.45)'
              ctx.beginPath()
              ctx.arc(hx, hy, p.compact ? 6.8 : 10.2, 0, Math.PI * 2)
              ctx.fill()
              ctx.fillStyle = '#FFFFFF'
              ctx.beginPath()
              ctx.arc(hx, hy, p.compact ? 2.4 : 3.5, 0, Math.PI * 2)
              ctx.fill()
            }
          }

          // Moving data signal pulse particles when connected or connecting
          if ((p.isConnecting || (p.isConnected && inConnectAnim && beamDrawProgress >= 0.9)) && !cam.reducedMotion) {
            const particleCount = p.isConnecting ? 3 : 2
            for (let k = 0; k < particleCount; k++) {
              const ptT = (cam.pulsePhase + k / particleCount) % 1
              const idxF = ptT * (arcPts.length - 1)
              const idx0 = Math.floor(idxF)
              const idx1 = Math.min(arcPts.length - 1, idx0 + 1)
              const frac = idxF - idx0
              const a0 = arcPts[idx0]
              const a1 = arcPts[idx1]
              if (a0.visible && a1.visible) {
                const px = a0.x + (a1.x - a0.x) * frac
                const py = a0.y + (a1.y - a0.y) * frac
                ctx.fillStyle = p.isConnected
                  ? 'rgba(52, 211, 153, 0.44)'
                  : `rgba(${accentRgb}, 0.44)`
                ctx.beginPath()
                ctx.arc(px, py, p.compact ? 4.8 : 6.8, 0, Math.PI * 2)
                ctx.fill()
                ctx.fillStyle = '#F8FAFC'
                ctx.beginPath()
                ctx.arc(px, py, p.compact ? 1.8 : 2.5, 0, Math.PI * 2)
                ctx.fill()
              }
            }
          }

          // Origin anchor (Moscow) + subtle launch ripple when connecting
          if (firstPt.visible) {
            if (p.isConnecting && !cam.reducedMotion) {
              const oPhase = (cam.pulsePhase * 1.4) % 1
              ctx.strokeStyle = `rgba(56, 189, 248, ${(1 - oPhase) * 0.65})`
              ctx.lineWidth = p.compact ? 1.2 : 1.6
              ctx.beginPath()
              ctx.arc(firstPt.x, firstPt.y, (p.compact ? 4 : 6) + oPhase * (p.compact ? 11 : 17), 0, Math.PI * 2)
              ctx.stroke()
            }
            ctx.fillStyle = '#0F172A'
            ctx.beginPath()
            ctx.arc(firstPt.x, firstPt.y, p.compact ? 2.5 : 3.6, 0, Math.PI * 2)
            ctx.fill()
            ctx.strokeStyle = '#38BDF8'
            ctx.lineWidth = p.compact ? 1.3 : 1.7
            ctx.stroke()
          }

          // Active destination beacon + sonar rings during connecting & arrival shockwave on connect
          if (lastPt.visible) {
            if (p.isConnecting && !cam.reducedMotion) {
              for (let r = 0; r < 2; r++) {
                const rp = (cam.pulsePhase * 1.25 + r * 0.5) % 1
                ctx.strokeStyle = `rgba(${accentRgb}, ${((1 - rp) * 0.78).toFixed(3)})`
                ctx.lineWidth = p.compact ? 1.4 : 1.9
                ctx.beginPath()
                ctx.arc(lastPt.x, lastPt.y, (p.compact ? 4.5 : 6.5) + rp * (p.compact ? 16 : 26), 0, Math.PI * 2)
                ctx.stroke()
              }
            } else if (arrivalProgress >= 0 && !cam.reducedMotion) {
              for (let r = 0; r < 3; r++) {
                const localT = arrivalProgress * 1.35 - r * 0.18
                if (localT > 0 && localT < 1) {
                  const easeOut = 1 - (1 - localT) ** 2
                  ctx.strokeStyle = `rgba(52, 211, 153, ${((1 - localT) * 0.85).toFixed(3)})`
                  ctx.lineWidth = (p.compact ? 1.6 : 2.2) * (1 - localT * 0.45)
                  ctx.beginPath()
                  ctx.arc(lastPt.x, lastPt.y, (p.compact ? 5 : 7) + easeOut * (p.compact ? 20 : 34), 0, Math.PI * 2)
                  ctx.stroke()
                }
              }
            }
            const pulseExpand =
              (p.isConnecting || inConnectAnim) && !cam.reducedMotion
                ? 1 + Math.sin(cam.pulsePhase * Math.PI * 2) * 0.28
                : 1
            ctx.fillStyle = p.isConnected
              ? 'rgba(16, 185, 129, 0.28)'
              : `rgba(${accentRgb}, 0.26)`
            ctx.beginPath()
            ctx.arc(
              lastPt.x,
              lastPt.y,
              (p.compact ? 7.2 : 10.8) * pulseExpand,
              0,
              Math.PI * 2,
            )
            ctx.fill()

            ctx.fillStyle = routeAccent
            ctx.beginPath()
            ctx.arc(lastPt.x, lastPt.y, p.compact ? 3.1 : 4.5, 0, Math.PI * 2)
            ctx.fill()
            ctx.strokeStyle = '#090B0E'
            ctx.lineWidth = 1.2
            ctx.stroke()

            if (!p.compact) {
              ctx.font = '600 10px "JetBrains Mono", ui-monospace, monospace'
              ctx.fillStyle = '#F8FAFC'
              ctx.fillText(p.destCode, lastPt.x + 8, lastPt.y + 3.5)
            }
          }
        }
      } else {
        // ============================================================
        // 2D EQUIRECTANGULAR WORLD MAP (Pan + Cursor-Centered Zoom)
        // ============================================================
        const { scale } = get2DMetrics(w, h, cam.zoom2D)
        const clamped = clampPan2D(cam.panX, cam.panY, cam.zoom2D)
        cam.panX = clamped.x
        cam.panY = clamped.y

        const originX = w / 2 + cam.panX - (MAP_W / 2) * scale
        const originY = h / 2 + cam.panY - (MAP_H / 2) * scale
        const toScreen2D = (lon: number, lat: number): [number, number] => [
          originX + (lon + 180) * scale,
          originY + (MAP_MAX_LAT - lat) * scale,
        ]

        // Lat/Lon Graticule
        const latStep = cam.zoom2D > 2.4 ? 15 : 30
        const lonStep = cam.zoom2D > 2.4 ? 30 : 60
        ctx.lineWidth = 0.65
        for (let lat = -60; lat <= 75; lat += latStep) {
          const [, sy] = toScreen2D(0, lat)
          if (sy < -2 || sy > h + 2) continue
          ctx.beginPath()
          ctx.moveTo(Math.max(0, originX), sy)
          ctx.lineTo(Math.min(w, originX + MAP_W * scale), sy)
          if (lat === 0) {
            ctx.strokeStyle = 'rgba(148, 163, 184, 0.16)'
            ctx.setLineDash([4, 4])
          } else {
            ctx.strokeStyle = 'rgba(148, 163, 184, 0.08)'
            ctx.setLineDash([])
          }
          ctx.stroke()
        }
        ctx.setLineDash([])
        for (let lon = -180; lon <= 180; lon += lonStep) {
          const [sx] = toScreen2D(lon, 0)
          if (sx < -2 || sx > w + 2) continue
          ctx.beginPath()
          ctx.moveTo(sx, Math.max(0, originY))
          ctx.lineTo(sx, Math.min(h, originY + MAP_H * scale))
          ctx.strokeStyle = 'rgba(148, 163, 184, 0.08)'
          ctx.stroke()
        }

        // Render prebuilt Path2D landmass + highlights in transformed map space (<0.3ms!)
        ctx.save()
        ctx.translate(originX, originY)
        ctx.scale(scale, scale)

        if (dataset.allLandPath2D) {
          ctx.fillStyle = '#172334'
          ctx.fill(dataset.allLandPath2D, 'evenodd')
          ctx.strokeStyle = 'rgba(148, 163, 184, 0.34)'
          ctx.lineWidth = (p.compact ? 0.55 : 0.72) / scale
          ctx.lineJoin = 'round'
          ctx.stroke(dataset.allLandPath2D)
        }

        // Highlight active destination, origin, profile countries, and hovered country
        for (let i = 0; i < dataset.countries.length; i++) {
          const c = dataset.countries[i]
          if (!c.path2D) continue
          const isDest = activeDestMatch(c.id)
          const isOrigin = p.hasRoute && c.id === '643' && !isDest
          const isHovered = cam.hoveredIsoNum === c.id
          const nodeInfo = c.iso2 ? nodesByIso.get(c.iso2) : undefined
          if (!isDest && !isOrigin && !isHovered && !nodeInfo) continue

          if (isDest) {
            ctx.fillStyle = p.isConnected
              ? `rgba(16, 185, 129, ${(0.42 + destGlowBoost).toFixed(3)})`
              : `rgba(${accentRgb}, ${(0.34 + destGlowBoost).toFixed(3)})`
            ctx.strokeStyle = p.isConnected
              ? `rgba(110, 231, 183, ${Math.min(1, 0.92 + destGlowBoost * 0.4).toFixed(3)})`
              : `rgba(${accentRgb}, 0.95)`
            ctx.lineWidth = ((p.compact ? 0.95 : 1.25) + destGlowBoost * 1.4) / scale
          } else if (isOrigin) {
            ctx.fillStyle = isHovered
              ? 'rgba(56, 189, 248, 0.26)'
              : 'rgba(56, 189, 248, 0.17)'
            ctx.strokeStyle = 'rgba(56, 189, 248, 0.55)'
            ctx.lineWidth = (p.compact ? 0.65 : 0.85) / scale
          } else if (nodeInfo) {
            ctx.fillStyle = isHovered
              ? 'rgba(56, 189, 248, 0.24)'
              : nodeInfo.tier === 'fast'
                ? 'rgba(16, 185, 129, 0.16)'
                : nodeInfo.tier === 'medium'
                  ? 'rgba(245, 158, 11, 0.14)'
                  : 'rgba(148, 163, 184, 0.16)'
            ctx.strokeStyle = isHovered
              ? 'rgba(226, 232, 240, 0.7)'
              : 'rgba(148, 163, 184, 0.42)'
            ctx.lineWidth = (isHovered ? 0.95 : 0.6) / scale
          } else {
            ctx.fillStyle = '#223247'
            ctx.strokeStyle = 'rgba(226, 232, 240, 0.52)'
            ctx.lineWidth = 0.85 / scale
          }

          ctx.fill(c.path2D, 'evenodd')
          ctx.lineJoin = 'round'
          ctx.stroke(c.path2D)
        }

        // Crisp country political borders
        if (dataset.bordersPath2D) {
          ctx.strokeStyle = 'rgba(226, 232, 240, 0.28)'
          ctx.lineWidth = (p.compact ? 0.5 : 0.65) / scale
          ctx.lineJoin = 'round'
          ctx.stroke(dataset.bordersPath2D)
        }

        ctx.restore()

        // 2D Real-time Solar Terminator curve & night shading
        if (solar) {
          const safeSunLat =
            solar.lat >= 0 ? Math.max(0.2, solar.lat) : Math.min(-0.2, solar.lat)
          const tanSunLat = Math.tan(safeSunLat * DEG)
          const termPts: Array<[number, number]> = []

          for (let lon = -180; lon <= 180; lon += 2) {
            const termLatRad = Math.atan(-Math.cos((lon - solar.lon) * DEG) / tanSunLat)
            const termLat = Math.max(MAP_MIN_LAT, Math.min(MAP_MAX_LAT, termLatRad / DEG))
            termPts.push(toScreen2D(lon, termLat))
          }

          ctx.save()
          ctx.beginPath()
          ctx.rect(originX, originY, MAP_W * scale, MAP_H * scale)
          ctx.clip()

          // Night polygon: south of terminator in northern summer, north in northern winter
          const closeY = safeSunLat > 0 ? originY + MAP_H * scale : originY
          ctx.beginPath()
          ctx.moveTo(termPts[0][0], termPts[0][1])
          for (let i = 1; i < termPts.length; i++) {
            ctx.lineTo(termPts[i][0], termPts[i][1])
          }
          ctx.lineTo(termPts[termPts.length - 1][0], closeY)
          ctx.lineTo(termPts[0][0], closeY)
          ctx.closePath()
          ctx.fillStyle = 'rgba(2, 6, 16, 0.46)'
          ctx.fill()

          // Twilight glow along curve
          ctx.beginPath()
          ctx.moveTo(termPts[0][0], termPts[0][1])
          for (let i = 1; i < termPts.length; i++) {
            ctx.lineTo(termPts[i][0], termPts[i][1])
          }
          ctx.strokeStyle = 'rgba(251, 191, 36, 0.18)'
          ctx.lineWidth = p.compact ? 2.2 : 4.0
          ctx.stroke()
          ctx.strokeStyle = 'rgba(125, 211, 252, 0.16)'
          ctx.lineWidth = p.compact ? 0.8 : 1.2
          ctx.stroke()

          // Subtle night city warmth
          const [svx, svy, svz] = solar.vec
          for (let i = 0; i < NIGHT_CITY_VECS.length; i++) {
            const [nvx, nvy, nvz, cLon, cLat] = NIGHT_CITY_VECS[i]
            const sunDot = nvx * svx + nvy * svy + nvz * svz
            if (sunDot >= -0.02) continue
            const [gx, gy] = toScreen2D(cLon, cLat)
            if (gx < -10 || gx > w + 10 || gy < -10 || gy > h + 10) continue
            const warmth = Math.min(1, -sunDot * 4)
            ctx.fillStyle = `rgba(251, 191, 36, ${(0.22 * warmth).toFixed(3)})`
            ctx.beginPath()
            ctx.arc(gx, gy, p.compact ? 2.4 : 4.0, 0, Math.PI * 2)
            ctx.fill()
            ctx.fillStyle = `rgba(254, 243, 199, ${(0.62 * warmth).toFixed(3)})`
            ctx.beginPath()
            ctx.arc(gx, gy, p.compact ? 0.85 : 1.3, 0, Math.PI * 2)
            ctx.fill()
          }
          ctx.restore()
        }

        // Server hub markers on 2D map
        const labelRects: Array<{ x: number; y: number; w: number; h: number }> = []
        for (let i = 0; i < p.countryNodes.length; i++) {
          const node = p.countryNodes[i]
          const [mx, my] = toScreen2D(node.meta.lon, node.meta.lat)
          if (mx < -16 || mx > w + 16 || my < -16 || my > h + 16) continue
          screenMarkers.push({ iso2: node.iso2, node, x: mx, y: my })

          const isActiveNode = p.hasRoute && node.iso2 === p.destCode
          const isHoveredNode = cam.hoveredIso2 === node.iso2
          const tc = getTierColors(node.tier)
          const dotR = isActiveNode
            ? p.compact
              ? 3.2
              : 4.5
            : isHoveredNode
              ? p.compact
                ? 3.0
                : 4.2
              : p.compact
                ? 2.2
                : 3.2

          ctx.fillStyle = tc.glow
          ctx.beginPath()
          ctx.arc(mx, my, dotR * (isHoveredNode ? 2.8 : 2.2), 0, Math.PI * 2)
          ctx.fill()

          ctx.fillStyle = tc.fill
          ctx.beginPath()
          ctx.arc(mx, my, dotR, 0, Math.PI * 2)
          ctx.fill()
          ctx.strokeStyle = isHoveredNode ? '#FFFFFF' : '#090D14'
          ctx.lineWidth = isHoveredNode ? 1.3 : 1
          ctx.stroke()

          if ((!p.compact || cam.zoom2D >= 2.0) && !isActiveNode) {
            const lw = 22
            const lh = 12
            const lx = mx + dotR + 4
            const ly = my - 6
            let overlaps = false
            for (const r of labelRects) {
              if (lx < r.x + r.w && lx + lw > r.x && ly < r.y + r.h && ly + lh > r.y) {
                overlaps = true
                break
              }
            }
            if (!overlaps) {
              labelRects.push({ x: lx, y: ly, w: lw, h: lh })
              ctx.font = '600 9px "JetBrains Mono", ui-monospace, monospace'
              ctx.fillStyle = isHoveredNode ? '#F8FAFC' : 'rgba(226, 232, 240, 0.78)'
              ctx.fillText(node.iso2, lx, my + 3)
            }
          }
        }

        // Geodesic Route Arc on 2D map
        if (p.hasRoute && samples.length > 1) {
          const pts2D: Array<{ x: number; y: number; lon: number }> = samples.map((s) => {
            const [sx, sy] = toScreen2D(s.lon, s.lat)
            return { x: sx, y: sy, lon: s.lon }
          })

          const traceArc2D = (progress = 1) => {
            const maxIdx = Math.max(1, Math.floor((pts2D.length - 1) * progress))
            ctx.beginPath()
            for (let i = 0; i <= maxIdx; i++) {
              const jump = i > 0 && Math.abs(pts2D[i].lon - pts2D[i - 1].lon) > 170
              if (i === 0 || jump) ctx.moveTo(pts2D[i].x, pts2D[i].y)
              else ctx.lineTo(pts2D[i].x, pts2D[i].y)
            }
          }

          const firstPt = pts2D[0]
          const lastPt = pts2D[pts2D.length - 1]
          const arcGrad = ctx.createLinearGradient(firstPt.x, firstPt.y, lastPt.x, lastPt.y)
          arcGrad.addColorStop(0, '#38BDF8')
          arcGrad.addColorStop(1, routeAccent)

          if (beamDrawProgress < 1) {
            traceArc2D(1)
            ctx.strokeStyle = `rgba(${accentRgb}, 0.16)`
            ctx.lineWidth = p.compact ? 1.1 : 1.5
            ctx.setLineDash(p.compact ? [3, 3] : [5, 4])
            ctx.stroke()
            ctx.setLineDash([])
          }

          traceArc2D(beamDrawProgress)
          ctx.strokeStyle = p.isConnected
            ? 'rgba(16, 185, 129, 0.28)'
            : `rgba(${accentRgb}, 0.26)`
          ctx.lineWidth = p.compact ? 4.2 : 6.2
          ctx.lineCap = 'round'
          ctx.setLineDash([])
          ctx.stroke()

          traceArc2D(beamDrawProgress)
          ctx.strokeStyle = arcGrad
          ctx.lineWidth = p.isConnected
            ? p.compact
              ? 2.0
              : 2.6
            : p.compact
              ? 1.5
              : 2.0
          ctx.lineCap = 'round'
          if (!p.isConnected) {
            ctx.setLineDash(p.compact ? [4, 3] : [6, 4])
            if (p.isConnecting) ctx.lineDashOffset = -cam.pulsePhase * 48
          } else {
            ctx.setLineDash([])
          }
          ctx.stroke()
          ctx.setLineDash([])

          if (beamDrawProgress < 1 && !cam.reducedMotion) {
            const headF = beamDrawProgress * (pts2D.length - 1)
            const hi0 = Math.floor(headF)
            const hi1 = Math.min(pts2D.length - 1, hi0 + 1)
            const hf = headF - hi0
            const h0 = pts2D[hi0]
            const h1 = pts2D[hi1]
            if (Math.abs(h1.lon - h0.lon) <= 170) {
              const hx = h0.x + (h1.x - h0.x) * hf
              const hy = h0.y + (h1.y - h0.y) * hf
              ctx.fillStyle = 'rgba(52, 211, 153, 0.45)'
              ctx.beginPath()
              ctx.arc(hx, hy, p.compact ? 6.6 : 9.8, 0, Math.PI * 2)
              ctx.fill()
              ctx.fillStyle = '#FFFFFF'
              ctx.beginPath()
              ctx.arc(hx, hy, p.compact ? 2.3 : 3.4, 0, Math.PI * 2)
              ctx.fill()
            }
          }

          if ((p.isConnecting || (p.isConnected && inConnectAnim && beamDrawProgress >= 0.9)) && !cam.reducedMotion) {
            const particleCount = p.isConnecting ? 3 : 2
            for (let k = 0; k < particleCount; k++) {
              const ptT = (cam.pulsePhase + k / particleCount) % 1
              const idxF = ptT * (pts2D.length - 1)
              const idx0 = Math.floor(idxF)
              const idx1 = Math.min(pts2D.length - 1, idx0 + 1)
              const frac = idxF - idx0
              const a0 = pts2D[idx0]
              const a1 = pts2D[idx1]
              if (Math.abs(a1.lon - a0.lon) <= 170) {
                const px = a0.x + (a1.x - a0.x) * frac
                const py = a0.y + (a1.y - a0.y) * frac
                ctx.fillStyle = p.isConnected
                  ? 'rgba(52, 211, 153, 0.44)'
                  : `rgba(${accentRgb}, 0.44)`
                ctx.beginPath()
                ctx.arc(px, py, p.compact ? 4.6 : 6.6, 0, Math.PI * 2)
                ctx.fill()
                ctx.fillStyle = '#F8FAFC'
                ctx.beginPath()
                ctx.arc(px, py, p.compact ? 1.7 : 2.4, 0, Math.PI * 2)
                ctx.fill()
              }
            }
          }

          // Origin anchor + connecting launch pulse
          if (p.isConnecting && !cam.reducedMotion) {
            const oPhase = (cam.pulsePhase * 1.4) % 1
            ctx.strokeStyle = `rgba(56, 189, 248, ${(1 - oPhase) * 0.65})`
            ctx.lineWidth = p.compact ? 1.2 : 1.6
            ctx.beginPath()
            ctx.arc(firstPt.x, firstPt.y, (p.compact ? 4 : 6) + oPhase * (p.compact ? 11 : 17), 0, Math.PI * 2)
            ctx.stroke()
          }
          ctx.fillStyle = '#0F172A'
          ctx.beginPath()
          ctx.arc(firstPt.x, firstPt.y, p.compact ? 2.5 : 3.6, 0, Math.PI * 2)
          ctx.fill()
          ctx.strokeStyle = '#38BDF8'
          ctx.lineWidth = p.compact ? 1.3 : 1.7
          ctx.stroke()

          // Active destination beacon + connecting sonar & arrival shockwave rings
          if (p.isConnecting && !cam.reducedMotion) {
            for (let r = 0; r < 2; r++) {
              const rp = (cam.pulsePhase * 1.25 + r * 0.5) % 1
              ctx.strokeStyle = `rgba(${accentRgb}, ${((1 - rp) * 0.78).toFixed(3)})`
              ctx.lineWidth = p.compact ? 1.4 : 1.9
              ctx.beginPath()
              ctx.arc(lastPt.x, lastPt.y, (p.compact ? 4.5 : 6.5) + rp * (p.compact ? 16 : 26), 0, Math.PI * 2)
              ctx.stroke()
            }
          } else if (arrivalProgress >= 0 && !cam.reducedMotion) {
            for (let r = 0; r < 3; r++) {
              const localT = arrivalProgress * 1.35 - r * 0.18
              if (localT > 0 && localT < 1) {
                const easeOut = 1 - (1 - localT) ** 2
                ctx.strokeStyle = `rgba(52, 211, 153, ${((1 - localT) * 0.85).toFixed(3)})`
                ctx.lineWidth = (p.compact ? 1.6 : 2.2) * (1 - localT * 0.45)
                ctx.beginPath()
                ctx.arc(lastPt.x, lastPt.y, (p.compact ? 5 : 7) + easeOut * (p.compact ? 20 : 34), 0, Math.PI * 2)
                ctx.stroke()
              }
            }
          }
          const pulseExpand =
            (p.isConnecting || inConnectAnim) && !cam.reducedMotion
              ? 1 + Math.sin(cam.pulsePhase * Math.PI * 2) * 0.28
              : 1
          ctx.fillStyle = p.isConnected
            ? 'rgba(16, 185, 129, 0.28)'
            : `rgba(${accentRgb}, 0.26)`
          ctx.beginPath()
          ctx.arc(
            lastPt.x,
            lastPt.y,
            (p.compact ? 7.2 : 10.8) * pulseExpand,
            0,
            Math.PI * 2,
          )
          ctx.fill()

          ctx.fillStyle = routeAccent
          ctx.beginPath()
          ctx.arc(lastPt.x, lastPt.y, p.compact ? 3.1 : 4.5, 0, Math.PI * 2)
          ctx.fill()
          ctx.strokeStyle = '#090B0E'
          ctx.lineWidth = 1.2
          ctx.stroke()

          if (!p.compact) {
            ctx.font = '600 10px "JetBrains Mono", ui-monospace, monospace'
            ctx.fillStyle = '#F8FAFC'
            ctx.fillText(p.destCode, lastPt.x + 8, lastPt.y + 3.5)
          }
        }
      }

      cam.screenMarkers = screenMarkers
    }, [clampPan2D, get2DMetrics])

    const needsContinuousLoop = useCallback(() => {
      const cam = camRef.current
      const p = propsRef.current
      if (p.paused || cam.docHidden) return false
      if (cam.anim !== null) return true
      if (
        p.mode === '3d' &&
        (Math.abs(cam.velLon) > 0.004 || Math.abs(cam.velLat) > 0.004)
      ) {
        return true
      }
      if (
        p.mode === '2d' &&
        (Math.abs(cam.velPanX) > 0.02 || Math.abs(cam.velPanY) > 0.02)
      ) {
        return true
      }
      // Codex #3: Keep 0 RAF/s in steady-state connected idle!
      // Animate route pulse ONLY while connecting or during the brief 1.4s connect arrival burst.
      if (p.hasRoute && !cam.reducedMotion) {
        if (p.isConnecting) return true
        if (p.isConnected && cam.connectBurstUntilMs > performance.now()) return true
      }
      return false
    }, [])

    const startLoopIfNeeded = useCallback(() => {
      if (rafIdRef.current !== 0) return
      const cam = camRef.current
      if (propsRef.current.paused || cam.docHidden) return

      const step = (now: number) => {
        rafIdRef.current = 0
        const c = camRef.current
        const p = propsRef.current
        if (p.paused || c.docHidden) return

        const dt = c.lastFrameMs > 0 ? Math.min(48, Math.max(1, now - c.lastFrameMs)) : 16.67
        c.lastFrameMs = now

        let activeMotion = false

        // 1. Camera fly-to / zoom tween animation
        if (c.anim) {
          activeMotion = true
          const rawT = Math.min(1, (now - c.anim.startMs) / c.anim.durationMs)
          // Cubic ease-out
          const ease = 1 - (1 - rawT) ** 3
          c.centerLon = wrapLon(
            c.anim.fromLon + shortestLonDelta(c.anim.fromLon, c.anim.toLon) * ease,
          )
          c.centerLat = c.anim.fromLat + (c.anim.toLat - c.anim.fromLat) * ease
          c.zoom3D = c.anim.fromZoom3D + (c.anim.toZoom3D - c.anim.fromZoom3D) * ease
          c.zoom2D = c.anim.fromZoom2D + (c.anim.toZoom2D - c.anim.fromZoom2D) * ease
          const nextPan = clampPan2D(
            c.anim.fromPanX + (c.anim.toPanX - c.anim.fromPanX) * ease,
            c.anim.fromPanY + (c.anim.toPanY - c.anim.fromPanY) * ease,
            c.zoom2D,
          )
          c.panX = nextPan.x
          c.panY = nextPan.y
          reportZoomIfChanged(p.mode === '3d' ? c.zoom3D : c.zoom2D)
          if (rawT >= 1) {
            c.anim = null
          }
        } else if (!c.dragging) {
          // 2. Smooth velocity inertia damping after pointer release
          const damp = Math.pow(0.91, dt / 16.67)
          if (
            p.mode === '3d' &&
            (Math.abs(c.velLon) > 0.004 || Math.abs(c.velLat) > 0.004)
          ) {
            activeMotion = true
            c.centerLon = wrapLon(c.centerLon + c.velLon * dt)
            c.centerLat = Math.max(-78, Math.min(78, c.centerLat + c.velLat * dt))
            c.velLon *= damp
            c.velLat *= damp
            if (Math.abs(c.velLon) <= 0.004) c.velLon = 0
            if (Math.abs(c.velLat) <= 0.004) c.velLat = 0
          }
          if (
            p.mode === '2d' &&
            (Math.abs(c.velPanX) > 0.02 || Math.abs(c.velPanY) > 0.02)
          ) {
            activeMotion = true
            const clamped = clampPan2D(
              c.panX + c.velPanX * dt,
              c.panY + c.velPanY * dt,
              c.zoom2D,
            )
            c.panX = clamped.x
            c.panY = clamped.y
            c.velPanX *= damp
            c.velPanY *= damp
            if (Math.abs(c.velPanX) <= 0.02) c.velPanX = 0
            if (Math.abs(c.velPanY) <= 0.02) c.velPanY = 0
          }
        }

        // 3. Finite connecting / arrival route pulse (strictly 0 RAF/s once connected steady-state settles)
        const pulseActive =
          p.hasRoute &&
          !c.reducedMotion &&
          (p.isConnecting || (p.isConnected && c.connectBurstUntilMs > now))
        let shouldDraw = activeMotion || c.dragging || c.pendingFrameRedraw
        c.pendingFrameRedraw = false

        if (pulseActive) {
          const speed = p.isConnecting ? 0.00055 : 0.00048
          c.pulsePhase = (c.pulsePhase + dt * speed) % 1
          if (activeMotion || c.dragging || now - c.lastPulseDrawMs >= 32) {
            shouldDraw = true
            c.lastPulseDrawMs = now
          }
        }

        if (shouldDraw) {
          drawFrame()
        }

        if (needsContinuousLoop()) {
          rafIdRef.current = window.requestAnimationFrame(step)
        } else {
          c.lastFrameMs = 0
        }
      }

      cam.lastFrameMs = 0
      rafIdRef.current = window.requestAnimationFrame(step)
    }, [clampPan2D, drawFrame, needsContinuousLoop, reportZoomIfChanged])

    // Codex #11: Coalesce high-frequency wheel/pointermove updates into at most 1 RAF draw per frame
    const scheduleCoalescedRedraw = useCallback(() => {
      const cam = camRef.current
      if (propsRef.current.paused || cam.docHidden) return
      cam.pendingFrameRedraw = true
      startLoopIfNeeded()
    }, [startLoopIfNeeded])

    const scheduleSingleRedraw = useCallback(() => {
      if (propsRef.current.paused || camRef.current.docHidden) return
      drawFrame()
      if (needsContinuousLoop()) {
        startLoopIfNeeded()
      }
    }, [drawFrame, needsContinuousLoop, startLoopIfNeeded])

    // Trigger smooth beam draw-in + arrival shockwave animation on CONNECTING/CONNECTED (then settle to 0 RAF/s!)
    useEffect(() => {
      const now = performance.now()
      if (isConnecting && !prevConnectingRef.current) {
        camRef.current.pulsePhase = 0
        startLoopIfNeeded()
      }
      if (isConnected && !prevConnectedRef.current && !camRef.current.reducedMotion) {
        camRef.current.connectAnimStartMs = now
        camRef.current.connectBurstUntilMs = now + 2600
        camRef.current.pulsePhase = 0
        startLoopIfNeeded()
      } else if (!isConnected) {
        camRef.current.connectAnimStartMs = 0
        camRef.current.connectBurstUntilMs = 0
      }
      prevConnectingRef.current = isConnecting
      prevConnectedRef.current = isConnected
    }, [isConnected, isConnecting, startLoopIfNeeded])

    const animateCameraTo = useCallback(
      (target: {
        lon?: number
        lat?: number
        zoom3D?: number
        panX?: number
        panY?: number
        zoom2D?: number
        durationMs?: number
      }) => {
        const cam = camRef.current
        cam.velLon = 0
        cam.velLat = 0
        cam.velPanX = 0
        cam.velPanY = 0

        const toLon = target.lon !== undefined ? wrapLon(target.lon) : cam.centerLon
        const toLat =
          target.lat !== undefined ? Math.max(-78, Math.min(78, target.lat)) : cam.centerLat
        const toZoom3D =
          target.zoom3D !== undefined ? Math.max(1.0, Math.min(3.8, target.zoom3D)) : cam.zoom3D
        const toZoom2D =
          target.zoom2D !== undefined ? Math.max(1.0, Math.min(6.0, target.zoom2D)) : cam.zoom2D
        const rawPanX = target.panX !== undefined ? target.panX : cam.panX
        const rawPanY = target.panY !== undefined ? target.panY : cam.panY
        const clamped = clampPan2D(rawPanX, rawPanY, toZoom2D)

        if (cam.reducedMotion) {
          cam.anim = null
          cam.centerLon = toLon
          cam.centerLat = toLat
          cam.zoom3D = toZoom3D
          cam.zoom2D = toZoom2D
          cam.panX = clamped.x
          cam.panY = clamped.y
          reportZoomIfChanged(propsRef.current.mode === '3d' ? toZoom3D : toZoom2D)
          scheduleSingleRedraw()
          return
        }

        cam.anim = {
          startMs: performance.now(),
          durationMs: target.durationMs ?? 480,
          fromLon: cam.centerLon,
          toLon,
          fromLat: cam.centerLat,
          toLat,
          fromZoom3D: cam.zoom3D,
          toZoom3D,
          fromPanX: cam.panX,
          toPanX: clamped.x,
          fromPanY: cam.panY,
          toPanY: clamped.y,
          fromZoom2D: cam.zoom2D,
          toZoom2D,
        }
        startLoopIfNeeded()
      },
      [clampPan2D, reportZoomIfChanged, scheduleSingleRedraw, startLoopIfNeeded],
    )

    const flyToRoute = useCallback(() => {
      const p = propsRef.current
      const framing = computeRouteFraming(p.dest, !p.compact)
      const pan2D = compute2DPanForLonLat(framing.lon, framing.lat, framing.zoom2D)
      animateCameraTo({
        lon: framing.lon,
        lat: framing.lat,
        zoom3D: framing.zoom3D,
        zoom2D: framing.zoom2D,
        panX: pan2D.x,
        panY: pan2D.y,
        durationMs: 520,
      })
    }, [animateCameraTo, compute2DPanForLonLat])

    const flyToCountry = useCallback(
      (iso2: string) => {
        const meta = COUNTRY_META[iso2.toUpperCase()]
        if (!meta) return
        const isFull = !propsRef.current.compact
        const targetZoom3D = isFull ? 2.15 : 1.75
        const targetZoom2D = isFull ? 3.0 : 2.2
        const pan2D = compute2DPanForLonLat(meta.lon, meta.lat, targetZoom2D)
        animateCameraTo({
          lon: meta.lon,
          lat: meta.lat,
          zoom3D: targetZoom3D,
          zoom2D: targetZoom2D,
          panX: pan2D.x,
          panY: pan2D.y,
          durationMs: 520,
        })
      },
      [animateCameraTo, compute2DPanForLonLat],
    )

    const zoomByFactor = useCallback(
      (factor: number) => {
        const cam = camRef.current
        const p = propsRef.current
        if (p.mode === '3d') {
          const baseZoom = cam.anim ? cam.anim.toZoom3D : cam.zoom3D
          const next = Math.max(1.0, Math.min(3.8, baseZoom * factor))
          animateCameraTo({ zoom3D: next, durationMs: 220 })
        } else {
          const baseZoom = cam.anim ? cam.anim.toZoom2D : cam.zoom2D
          const next = Math.max(1.0, Math.min(6.0, baseZoom * factor))
          const ratio = next / baseZoom
          const basePanX = cam.anim ? cam.anim.toPanX : cam.panX
          const basePanY = cam.anim ? cam.anim.toPanY : cam.panY
          animateCameraTo({
            zoom2D: next,
            panX: basePanX * ratio,
            panY: basePanY * ratio,
            durationMs: 220,
          })
        }
      },
      [animateCameraTo],
    )

    const resetView = useCallback(() => {
      const p = propsRef.current
      const framing = computeRouteFraming(p.dest, false)
      animateCameraTo({
        lon: framing.lon,
        lat: framing.lat,
        zoom3D: 1.0,
        zoom2D: 1.0,
        panX: 0,
        panY: 0,
        durationMs: 420,
      })
    }, [animateCameraTo])

    useImperativeHandle(
      ref,
      () => ({
        zoomIn: () => zoomByFactor(1.38),
        zoomOut: () => zoomByFactor(1 / 1.38),
        flyToRoute,
        flyToCountry,
        resetView,
      }),
      [flyToCountry, flyToRoute, resetView, zoomByFactor],
    )

    // Preload 50m high-res atlas immediately when preferHighRes (FullMapModal) is set
    useEffect(() => {
      if (preferHighRes) {
        if (cachedAtlas50m) {
          setAtlas(cachedAtlas50m)
          onHighResChange?.(true)
        } else {
          triggerHighResLoad()
        }
      }
    }, [preferHighRes, triggerHighResLoad, onHighResChange])

    // Fly-to automatically and replay connect beam animation when active destination changes
    useEffect(() => {
      const key = `${destCode}:${dest.lat}:${dest.lon}`
      if (prevDestKeyRef.current !== key) {
        prevDestKeyRef.current = key
        if (propsRef.current.isConnected && !camRef.current.reducedMotion) {
          const now = performance.now()
          camRef.current.connectAnimStartMs = now
          camRef.current.connectBurstUntilMs = now + 2600
          camRef.current.pulsePhase = 0
        }
        flyToRoute()
      }
    }, [destCode, dest.lat, dest.lon, flyToRoute])

    // Sync zoom readout when switching between 3D and 2D modes
    useEffect(() => {
      const cam = camRef.current
      reportZoomIfChanged(mode === '3d' ? cam.zoom3D : cam.zoom2D)
      scheduleSingleRedraw()
    }, [mode, reportZoomIfChanged, scheduleSingleRedraw])

    // Redraw on visual state / data updates and start/stop loop cleanly
    useEffect(() => {
      if (paused) {
        if (rafIdRef.current !== 0) {
          window.cancelAnimationFrame(rafIdRef.current)
          rafIdRef.current = 0
        }
        return
      }
      scheduleSingleRedraw()
    }, [
      atlas,
      dayNight,
      destCode,
      dest.lat,
      dest.lon,
      hasRoute,
      isConnected,
      isConnecting,
      countryNodes,
      paused,
      scheduleSingleRedraw,
    ])

    // Refresh solar terminator every 60s ONLY when Day/Night is enabled & active (0% idle CPU otherwise)
    useEffect(() => {
      if (!dayNight || paused) return
      const id = window.setInterval(() => {
        if (!document.hidden && !propsRef.current.paused) {
          drawFrame()
        }
      }, 60_000)
      return () => window.clearInterval(id)
    }, [dayNight, paused, drawFrame])

    // Pause immediately on document.hidden, honor prefers-reduced-motion + .vt-no-anim, and track live theme accent
    useEffect(() => {
      const onVis = () => {
        camRef.current.docHidden = document.hidden
        if (document.hidden) {
          if (rafIdRef.current !== 0) {
            window.cancelAnimationFrame(rafIdRef.current)
            rafIdRef.current = 0
          }
        } else {
          scheduleSingleRedraw()
        }
      }
      const syncMotionAndTheme = () => {
        const nextReduced = readNoAnimPreference()
        const nextAccent = readThemeAccent()
        const cam = camRef.current
        const changed =
          cam.reducedMotion !== nextReduced ||
          cam.accent.hex !== nextAccent.hex ||
          cam.accent.rgb !== nextAccent.rgb
        cam.reducedMotion = nextReduced
        cam.accent = nextAccent
        if (nextReduced) {
          cam.velLon = 0
          cam.velLat = 0
          cam.velPanX = 0
          cam.velPanY = 0
        }
        if (changed) {
          scheduleSingleRedraw()
        }
      }
      const mq = window.matchMedia?.('(prefers-reduced-motion: reduce)')
      document.addEventListener('visibilitychange', onVis)
      mq?.addEventListener?.('change', syncMotionAndTheme)

      let mo: MutationObserver | null = null
      if (typeof MutationObserver !== 'undefined') {
        mo = new MutationObserver(syncMotionAndTheme)
        mo.observe(document.documentElement, {
          attributes: true,
          attributeFilter: ['class', 'style'],
        })
      }

      return () => {
        document.removeEventListener('visibilitychange', onVis)
        mq?.removeEventListener?.('change', syncMotionAndTheme)
        mo?.disconnect()
        if (rafIdRef.current !== 0) {
          window.cancelAnimationFrame(rafIdRef.current)
          rafIdRef.current = 0
        }
        if (clickTimerRef.current !== null) {
          window.clearTimeout(clickTimerRef.current)
          clickTimerRef.current = null
        }
      }
    }, [scheduleSingleRedraw])

    // High-DPI ResizeObserver using layout clientWidth/clientHeight (immune to modal CSS transform scale!)
    useEffect(() => {
      const container = containerRef.current
      const canvas = canvasRef.current
      if (!container || !canvas) return

      const updateSize = () => {
        const w = Math.floor(container.clientWidth)
        const h = Math.floor(container.clientHeight)
        if (w <= 0 || h <= 0) return
        const isCompact = propsRef.current.compact
        const maxDpr = isCompact ? 1.5 : 1.75
        const maxPixels = isCompact ? 500_000 : 3_000_000
        const budgetDpr = Math.sqrt(maxPixels / Math.max(1, w * h))
        const dpr = Math.max(1, Math.min(window.devicePixelRatio || 1, maxDpr, budgetDpr))
        const physW = Math.round(w * dpr)
        const physH = Math.round(h * dpr)
        const cam = camRef.current
        if (
          cam.width === w &&
          cam.height === h &&
          Math.abs(cam.dpr - dpr) < 0.005 &&
          canvas.width === physW &&
          canvas.height === physH
        ) {
          return
        }
        cam.width = w
        cam.height = h
        cam.dpr = dpr
        if (canvas.width !== physW) canvas.width = physW
        if (canvas.height !== physH) canvas.height = physH
        // Re-center 2D pan nicely on initial sizing if active route framing requested zoom2D > 1
        if (cam.zoom2D > 1 && cam.panX === 0 && cam.panY === 0) {
          const p2 = compute2DPanForLonLat(cam.centerLon, cam.centerLat, cam.zoom2D)
          cam.panX = p2.x
          cam.panY = p2.y
        }
        scheduleSingleRedraw()
      }

      updateSize()
      const ro = new ResizeObserver(updateSize)
      ro.observe(container)
      window.addEventListener('resize', updateSize)
      return () => {
        ro.disconnect()
        window.removeEventListener('resize', updateSize)
      }
    }, [compute2DPanForLonLat, scheduleSingleRedraw])

    // Hit-test pointer coordinates against server hubs and country polygons
    const hitTestPointer = useCallback(
      (mx: number, my: number): MapHoverInfo | null => {
        const cam = camRef.current
        const p = propsRef.current
        if (cam.width <= 0 || cam.height <= 0) return null

        // 1. Check glowing server hub markers first
        const hitRadius = p.compact ? 11 : 15
        let bestMarker: ScreenMarker | null = null
        let bestDist = hitRadius
        for (let i = 0; i < cam.screenMarkers.length; i++) {
          const m = cam.screenMarkers[i]
          const d = Math.hypot(mx - m.x, my - m.y)
          if (d <= bestDist) {
            bestDist = d
            bestMarker = m
          }
        }
        if (bestMarker) {
          const n = bestMarker.node
          return {
            isoNum: n.meta.isoNum,
            iso2: n.iso2,
            name: n.meta.label,
            nodeCount: n.nodeCount,
            bestPingMs: n.bestPingMs,
            tier: n.tier,
            clickable: Boolean(p.onSelectCountry),
            x: mx,
            y: my,
          }
        }

        // 2. Invert canvas point to geographic (lon, lat)
        let lon: number | null = null
        let lat: number | null = null

        if (p.mode === '3d') {
          const cx = cam.width / 2
          const cy = cam.height / 2
          const radius = Math.min(cam.width * 0.445, cam.height * 0.455) * cam.zoom3D
          const nx = (mx - cx) / radius
          const ny = (cy - my) / radius
          const r2 = nx * nx + ny * ny
          if (r2 > 1) return null
          const nz = Math.sqrt(Math.max(0, 1 - r2))
          const basis = computeViewBasis3D(cam.centerLon, cam.centerLat)
          const vx = nx * basis.rx + ny * basis.ux + nz * basis.fx
          const vy = nx * basis.ry + ny * basis.uy + nz * basis.fy
          const vz = nx * basis.rz + ny * basis.uz + nz * basis.fz
          lat = Math.asin(Math.max(-1, Math.min(1, vz))) / DEG
          lon = Math.atan2(vy, vx) / DEG
        } else {
          const { scale } = get2DMetrics(cam.width, cam.height, cam.zoom2D)
          const originX = cam.width / 2 + cam.panX - (MAP_W / 2) * scale
          const originY = cam.height / 2 + cam.panY - (MAP_H / 2) * scale
          const normX = (mx - originX) / scale
          const normY = (my - originY) / scale
          if (normX < 0 || normX > MAP_W || normY < 0 || normY > MAP_H) return null
          lon = normX - 180
          lat = MAP_MAX_LAT - normY
        }

        if (lon === null || lat === null) return null
        const country = hitTestCountryAtLonLat(p.atlas, lon, lat)
        if (!country) return null

        const nodeInfo = country.iso2 ? countryNodesMapRef.current.get(country.iso2) : undefined
        return {
          isoNum: country.id,
          iso2: country.iso2,
          name: country.name,
          nodeCount: nodeInfo?.nodeCount ?? 0,
          bestPingMs: nodeInfo?.bestPingMs ?? null,
          tier: nodeInfo?.tier ?? 'unprobed',
          clickable: Boolean(nodeInfo && p.onSelectCountry),
          x: mx,
          y: my,
        }
      },
      [get2DMetrics],
    )

    const clearHover = useCallback(() => {
      const cam = camRef.current
      if (cam.hoveredIsoNum !== '' || cam.hoveredIso2 !== '') {
        cam.hoveredIsoNum = ''
        cam.hoveredIso2 = ''
        setHoverCard(null)
        propsRef.current.onHoverChange?.(null)
        scheduleSingleRedraw()
      }
      if (!cam.dragging) setCursorStyle('grab')
    }, [scheduleSingleRedraw])

    // Codex #7: Map pointer client coordinates into canvas logical dimensions cleanly even during CSS scale transitions
    const toCanvasCoords = useCallback((clientX: number, clientY: number) => {
      const canvas = canvasRef.current
      const cam = camRef.current
      if (!canvas) return { mx: 0, my: 0 }
      const rect = canvas.getBoundingClientRect()
      const sx = rect.width > 0 && cam.width > 0 ? cam.width / rect.width : 1
      const sy = rect.height > 0 && cam.height > 0 ? cam.height / rect.height : 1
      return {
        mx: (clientX - rect.left) * sx,
        my: (clientY - rect.top) * sy,
      }
    }, [])

    // Non-passive wheel handler for smooth 3D zoom and cursor-centered 2D zoom (RAF-coalesced!)
    useEffect(() => {
      const canvas = canvasRef.current
      if (!canvas) return

      const onWheel = (e: WheelEvent) => {
        e.preventDefault()
        e.stopPropagation()
        const cam = camRef.current
        const p = propsRef.current
        cam.anim = null
        cam.velLon = 0
        cam.velLat = 0
        cam.velPanX = 0
        cam.velPanY = 0

        const { mx, my } = toCanvasCoords(e.clientX, e.clientY)
        const factor = Math.exp(-e.deltaY * 0.00145)

        if (p.mode === '3d') {
          cam.zoom3D = Math.max(1.0, Math.min(3.8, cam.zoom3D * factor))
          reportZoomIfChanged(cam.zoom3D)
        } else {
          const oldZoom = cam.zoom2D
          const newZoom = Math.max(1.0, Math.min(6.0, oldZoom * factor))
          if (Math.abs(newZoom - oldZoom) > 1e-4) {
            const { scale: oldScale } = get2DMetrics(cam.width, cam.height, oldZoom)
            const { scale: newScale } = get2DMetrics(cam.width, cam.height, newZoom)
            const normX = MAP_W / 2 + (mx - cam.width / 2 - cam.panX) / oldScale
            const normY = MAP_H / 2 + (my - cam.height / 2 - cam.panY) / oldScale
            const rawPanX = mx - cam.width / 2 - (normX - MAP_W / 2) * newScale
            const rawPanY = my - cam.height / 2 - (normY - MAP_H / 2) * newScale
            const clamped = clampPan2D(rawPanX, rawPanY, newZoom)
            cam.zoom2D = newZoom
            cam.panX = clamped.x
            cam.panY = clamped.y
            reportZoomIfChanged(newZoom)
          }
        }
        scheduleCoalescedRedraw()
      }

      canvas.addEventListener('wheel', onWheel, { passive: false })
      return () => canvas.removeEventListener('wheel', onWheel)
    }, [clampPan2D, get2DMetrics, reportZoomIfChanged, scheduleCoalescedRedraw, toCanvasCoords])

    const cancelPendingClick = useCallback(() => {
      if (clickTimerRef.current !== null) {
        window.clearTimeout(clickTimerRef.current)
        clickTimerRef.current = null
      }
    }, [])

    const handlePointerDown = (e: React.PointerEvent<HTMLCanvasElement>) => {
      if (e.button !== 0 && e.pointerType === 'mouse') return
      const canvas = canvasRef.current
      if (!canvas) return
      if (e.detail >= 2) {
        cancelPendingClick()
      }
      const { mx, my } = toCanvasCoords(e.clientX, e.clientY)
      const cam = camRef.current

      cam.dragging = true
      cam.dragMoved = false
      cam.pointerId = e.pointerId
      cam.startX = mx
      cam.startY = my
      cam.lastX = mx
      cam.lastY = my
      cam.lastMoveMs = performance.now()
      cam.anim = null
      cam.velLon = 0
      cam.velLat = 0
      cam.velPanX = 0
      cam.velPanY = 0
      setCursorStyle('grabbing')
      try {
        canvas.setPointerCapture(e.pointerId)
      } catch {}
    }

    const handlePointerMove = (e: React.PointerEvent<HTMLCanvasElement>) => {
      const canvas = canvasRef.current
      if (!canvas) return
      const { mx, my } = toCanvasCoords(e.clientX, e.clientY)
      const cam = camRef.current
      const p = propsRef.current

      if (cam.dragging && cam.pointerId === e.pointerId) {
        const dx = mx - cam.lastX
        const dy = my - cam.lastY
        const now = performance.now()
        const dt = Math.max(4, now - cam.lastMoveMs)

        if (!cam.dragMoved && Math.hypot(mx - cam.startX, my - cam.startY) > 4) {
          cam.dragMoved = true
          cancelPendingClick()
          if (cam.hoveredIsoNum !== '' || cam.hoveredIso2 !== '') {
            cam.hoveredIsoNum = ''
            cam.hoveredIso2 = ''
            setHoverCard(null)
            p.onHoverChange?.(null)
          }
        }

        if (p.mode === '3d') {
          const radius = Math.max(24, Math.min(cam.width * 0.445, cam.height * 0.455) * cam.zoom3D)
          const degPerPx = 180 / (Math.PI * radius)
          const dLon = -dx * degPerPx
          const dLat = dy * degPerPx
          cam.centerLon = wrapLon(cam.centerLon + dLon)
          cam.centerLat = Math.max(-78, Math.min(78, cam.centerLat + dLat))
          cam.velLon = cam.velLon * 0.55 + (dLon / dt) * 0.45
          cam.velLat = cam.velLat * 0.55 + (dLat / dt) * 0.45
        } else {
          const clamped = clampPan2D(cam.panX + dx, cam.panY + dy, cam.zoom2D)
          const appliedDx = clamped.x - cam.panX
          const appliedDy = clamped.y - cam.panY
          cam.panX = clamped.x
          cam.panY = clamped.y
          cam.velPanX = cam.velPanX * 0.55 + (appliedDx / dt) * 0.45
          cam.velPanY = cam.velPanY * 0.55 + (appliedDy / dt) * 0.45
        }

        cam.lastX = mx
        cam.lastY = my
        cam.lastMoveMs = now
        scheduleCoalescedRedraw()
        return
      }

      // Hover hit-testing (no drag)
      const hit = hitTestPointer(mx, my)
      const nextIsoNum = hit?.isoNum ?? ''
      const nextIso2 = hit?.iso2 ?? ''
      const changed = nextIsoNum !== cam.hoveredIsoNum || nextIso2 !== cam.hoveredIso2

      if (hit) {
        cam.hoveredIsoNum = nextIsoNum
        cam.hoveredIso2 = nextIso2
        setCursorStyle(hit.clickable ? 'pointer' : 'grab')
        setHoverCard(hit)
        if (changed) {
          p.onHoverChange?.(hit)
          scheduleCoalescedRedraw()
        }
      } else {
        clearHover()
      }
    }

    // Codex #6: Separate pointer cancellation / lost capture from pointer-up so aborted gestures NEVER select a hub
    const cancelDrag = (e: React.PointerEvent<HTMLCanvasElement>) => {
      cancelPendingClick()
      const cam = camRef.current
      if (!cam.dragging || cam.pointerId !== e.pointerId) return
      const canvas = canvasRef.current
      if (canvas) {
        try {
          canvas.releasePointerCapture(e.pointerId)
        } catch {}
      }
      cam.dragging = false
      cam.dragMoved = false
      cam.pointerId = -1
      cam.velLon = 0
      cam.velLat = 0
      cam.velPanX = 0
      cam.velPanY = 0
      setCursorStyle('grab')
    }

    const finishDrag = (e: React.PointerEvent<HTMLCanvasElement>) => {
      const cam = camRef.current
      if (!cam.dragging || cam.pointerId !== e.pointerId) return
      const canvas = canvasRef.current
      if (canvas) {
        try {
          canvas.releasePointerCapture(e.pointerId)
        } catch {}
      }

      const wasClick = !cam.dragMoved
      cam.dragging = false
      cam.pointerId = -1
      setCursorStyle('grab')

      if (wasClick) {
        cam.velLon = 0
        cam.velLat = 0
        cam.velPanX = 0
        cam.velPanY = 0
        // Double-click second tap must never trigger country selection
        if (e.detail >= 2) {
          cancelPendingClick()
          return
        }
        if (canvas) {
          const { mx, my } = toCanvasCoords(e.clientX, e.clientY)
          const hit = hitTestPointer(mx, my)
          if (hit && hit.iso2 && hit.nodeCount > 0 && propsRef.current.onSelectCountry) {
            const targetIso2 = hit.iso2
            cancelPendingClick()
            clickTimerRef.current = window.setTimeout(() => {
              clickTimerRef.current = null
              propsRef.current.onSelectCountry?.(targetIso2)
            }, 220)
          }
        }
        return
      }

      // Apply inertia coasting only if pointer was moving right before release
      const idleGap = performance.now() - cam.lastMoveMs
      if (idleGap > 90 || cam.reducedMotion) {
        cam.velLon = 0
        cam.velLat = 0
        cam.velPanX = 0
        cam.velPanY = 0
      } else {
        // Clamp peak velocity to keep inertia dignified and controllable
        cam.velLon = Math.max(-0.45, Math.min(0.45, cam.velLon))
        cam.velLat = Math.max(-0.35, Math.min(0.35, cam.velLat))
        cam.velPanX = Math.max(-2.2, Math.min(2.2, cam.velPanX))
        cam.velPanY = Math.max(-2.2, Math.min(2.2, cam.velPanY))
        startLoopIfNeeded()
      }
    }

    const handleDoubleClick = (e: React.MouseEvent<HTMLCanvasElement>) => {
      cancelPendingClick()
      const canvas = canvasRef.current
      if (!canvas) return
      const { mx, my } = toCanvasCoords(e.clientX, e.clientY)
      const cam = camRef.current
      const p = propsRef.current

      if (p.mode === '3d') {
        const cx = cam.width / 2
        const cy = cam.height / 2
        const radius = Math.min(cam.width * 0.445, cam.height * 0.455) * cam.zoom3D
        const nx = (mx - cx) / radius
        const ny = (cy - my) / radius
        const r2 = nx * nx + ny * ny
        const targetZoom = cam.zoom3D >= 3.3 ? 1.05 : Math.min(3.8, cam.zoom3D * 1.65)
        if (r2 <= 1) {
          const nz = Math.sqrt(Math.max(0, 1 - r2))
          const basis = computeViewBasis3D(cam.centerLon, cam.centerLat)
          const vx = nx * basis.rx + ny * basis.ux + nz * basis.fx
          const vy = nx * basis.ry + ny * basis.uy + nz * basis.fy
          const vz = nx * basis.rz + ny * basis.uz + nz * basis.fz
          const lat = Math.asin(Math.max(-1, Math.min(1, vz))) / DEG
          const lon = Math.atan2(vy, vx) / DEG
          animateCameraTo({ lon, lat, zoom3D: targetZoom, durationMs: 360 })
        } else {
          animateCameraTo({ zoom3D: targetZoom, durationMs: 300 })
        }
      } else {
        const oldZoom = cam.zoom2D
        const targetZoom = oldZoom >= 5.2 ? 1.0 : Math.min(6.0, oldZoom * 1.8)
        const { scale: oldScale } = get2DMetrics(cam.width, cam.height, oldZoom)
        const { scale: newScale } = get2DMetrics(cam.width, cam.height, targetZoom)
        const normX = MAP_W / 2 + (mx - cam.width / 2 - cam.panX) / oldScale
        const normY = MAP_H / 2 + (my - cam.height / 2 - cam.panY) / oldScale
        const rawPanX = -(normX - MAP_W / 2) * newScale
        const rawPanY = -(normY - MAP_H / 2) * newScale
        animateCameraTo({ zoom2D: targetZoom, panX: rawPanX, panY: rawPanY, durationMs: 340 })
      }
    }

    // Clamp floating hover card cleanly inside canvas viewport bounds
    const hoverOverlayPos = useMemo(() => {
      if (!hoverCard) return null
      const w = camRef.current.width || 280
      const h = camRef.current.height || 136
      const cardW = compact ? 156 : 190
      const left = Math.max(8, Math.min(w - cardW - 8, hoverCard.x + 12))
      const placeAbove = hoverCard.y > h * 0.58
      const top = placeAbove
        ? Math.max(8, hoverCard.y - (compact ? 42 : 54))
        : Math.min(h - (compact ? 42 : 54), hoverCard.y + 12)
      return { left, top }
    }, [hoverCard, compact])

    return (
      <div
        ref={containerRef}
        data-wails-no-drag=""
        style={{ ['--wails-draggable' as string]: 'no-drag' }}
        className={`relative w-full h-full overflow-hidden select-none ${className}`}
      >
        <canvas
          ref={canvasRef}
          data-wails-no-drag=""
          role="img"
          aria-label={
            mode === '3d'
              ? `Интерактивный 3D глобус маршрута до ${dest.label}`
              : `Интерактивная 2D карта мира до ${dest.label}`
          }
          onPointerDown={handlePointerDown}
          onPointerMove={handlePointerMove}
          onPointerUp={finishDrag}
          onPointerCancel={cancelDrag}
          onLostPointerCapture={cancelDrag}
          onPointerLeave={clearHover}
          onDoubleClick={handleDoubleClick}
          style={{
            cursor: cursorStyle,
            touchAction: 'none',
            ['--wails-draggable' as string]: 'no-drag',
          }}
          className="block w-full h-full"
        />

        {/* Crisp pointer-following hover card (only shown when hovering country or server hub) */}
        {hoverCard && hoverOverlayPos && (
          <div
            style={{ left: hoverOverlayPos.left, top: hoverOverlayPos.top }}
            className="pointer-events-none absolute z-20 max-w-[200px] rounded-lg bg-[#0D131D]/[0.92] backdrop-blur-md border border-white/[0.12] px-2.5 py-1.5 shadow-[0_10px_24px_rgba(0,0,0,0.72)]"
          >
            <div className="flex items-center gap-1.5 min-w-0">
              {hoverCard.nodeCount > 0 && (
                <span
                  className="w-1.5 h-1.5 rounded-full shrink-0"
                  style={{ backgroundColor: getTierColors(hoverCard.tier).fill }}
                />
              )}
              <span className="text-[11px] font-medium text-[#F8FAFC] truncate">
                {hoverCard.name}
              </span>
              {hoverCard.iso2 && (
                <span className="text-[9px] font-mono text-[#64748B] shrink-0">
                  {hoverCard.iso2}
                </span>
              )}
            </div>
            {hoverCard.nodeCount > 0 && (
              <div className="mt-0.5 flex items-center gap-1.5 text-[10px] font-mono text-[#94A3B8]">
                <span>{hoverCard.nodeCount} узл.</span>
                <span>·</span>
                <span className={getTierColors(hoverCard.tier).text}>
                  {hoverCard.bestPingMs !== null ? `${hoverCard.bestPingMs} мс` : 'нет пинга'}
                </span>
              </div>
            )}
            {!compact && hoverCard.clickable && (
              <div className="mt-0.5 text-[9px] font-mono text-valtis-cyan/80">
                Клик для выбора страны
              </div>
            )}
          </div>
        )}
      </div>
    )
  },
)

export const RouteMapStage: React.FC<RouteMapStageProps> = ({
  countryCode,
  serverName,
  latencyText,
  state,
  profiles,
  probeResults,
  onSelectCountry,
}) => {
  const appearance = useAppearanceStore((s) => s.appearance)
  const updateAppearance = useAppearanceStore((s) => s.update)
  const is3D = (appearance.routeMapMode || '3d') !== '2d'
  const collapsed = Boolean(appearance.routeMapCollapsed)

  const [dayNight, setDayNight] = useState<boolean>(() => {
    try {
      return window.localStorage.getItem(STORAGE_DAYNIGHT_KEY) === '1'
    } catch {
      return false
    }
  })
  const [fullMapOpen, setFullMapOpen] = useState(false)
  const [hoverInfo, setHoverInfo] = useState<MapHoverInfo | null>(null)
  const canvasCtrlRef = useRef<MapCanvasHandle | null>(null)

  const setIs3D = useCallback(
    (next: boolean | ((prev: boolean) => boolean)) => {
      const val = typeof next === 'function' ? next(is3D) : next
      void updateAppearance({ routeMapMode: val ? '3d' : '2d' })
    },
    [is3D, updateAppearance],
  )

  const toggleDayNight = useCallback(() => {
    setDayNight((prev) => {
      const next = !prev
      try {
        window.localStorage.setItem(STORAGE_DAYNIGHT_KEY, next ? '1' : '0')
      } catch {}
      return next
    })
  }, [])

  const toggleCollapsed = () => {
    const next = !collapsed
    try {
      window.localStorage.setItem(STORAGE_COLLAPSED_KEY, next ? '1' : '0')
    } catch {}
    void updateAppearance({ routeMapCollapsed: next })
  }

  const isConnected = state === 'CONNECTED'
  const isConnecting = state === 'CONNECTING' || state === 'RECONNECTING'

  const rawCode = (countryCode || '').trim().toUpperCase()
  const knownDest = rawCode && rawCode !== 'GL' ? COUNTRY_META[rawCode] : undefined
  const code = knownDest ? rawCode : rawCode || 'GL'
  const dest = knownDest || COUNTRY_META.EU
  const hasRoute = Boolean(serverName && knownDest)

  const distanceKm = useMemo(
    () => (hasRoute ? computeGreatCircleKm(ORIGIN_GEO.lat, ORIGIN_GEO.lon, dest.lat, dest.lon) : 0),
    [hasRoute, dest.lat, dest.lon],
  )

  const countryNodes = useMemo(
    () => buildCountryNodes(profiles, probeResults),
    [profiles, probeResults],
  )

  const closeFullMap = useCallback(() => setFullMapOpen(false), [])

  const headerLabel = hoverInfo
    ? hoverInfo.nodeCount > 0
      ? `${hoverInfo.name} · ${hoverInfo.nodeCount} узл.${hoverInfo.bestPingMs !== null ? ` · ${hoverInfo.bestPingMs} мс` : ''}`
      : hoverInfo.name
    : hasRoute
      ? `~RU -> ${dest.label} (${code})`
      : serverName
        ? `Маршрут · ${code}`
        : 'Карта мира'

  return (
    <div className="relative w-full shrink-0 rounded-xl vt-panel-inset overflow-hidden select-none">
      {/* Compact Header Bar */}
      <div className="relative z-10 px-2.5 py-2 flex items-center justify-between gap-1.5">
        <div className="flex items-center gap-1.5 min-w-0">
          {is3D ? (
            <Globe2 className="w-3 h-3 text-[var(--vt-fg-muted,#B8C6D8)] shrink-0" strokeWidth={1.6} />
          ) : (
            <MapIcon className="w-3 h-3 text-[var(--vt-fg-muted,#B8C6D8)] shrink-0" strokeWidth={1.6} />
          )}
          <span
            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
              isConnected ? 'bg-[#10B981]' : isConnecting ? 'bg-valtis-cyan' : 'bg-[#94A3B8]'
            }`}
          />
          <span className="text-[10px] font-mono text-[var(--vt-fg-muted,#B8C6D8)] truncate">{headerLabel}</span>
        </div>

        <div className="flex items-center gap-1 shrink-0">
          {!collapsed && (
            <>
              <Tooltip
                content={dayNight ? 'Отключить слой День/Ночь' : 'Показать границу дня и ночи'}
                side="bottom"
              >
                <button
                  type="button"
                  aria-label="Переключить отображение дня и ночи"
                  aria-pressed={dayNight}
                  onClick={toggleDayNight}
                  className={`vt-btn px-1.5 py-0.5 text-[10px] rounded ${
                    dayNight ? 'vt-btn-accent-soft' : 'vt-btn-ghost'
                  }`}
                >
                  {dayNight ? (
                    <Moon className="w-3 h-3" strokeWidth={1.7} />
                  ) : (
                    <Sun className="w-3 h-3" strokeWidth={1.6} />
                  )}
                </button>
              </Tooltip>

              <Tooltip content="Центрировать на активном маршруте" side="bottom">
                <button
                  type="button"
                  aria-label="Центрировать карту на маршруте"
                  onClick={() => canvasCtrlRef.current?.flyToRoute()}
                  className="vt-btn vt-btn-ghost px-1.5 py-0.5 text-[10px] rounded"
                >
                  <Crosshair className="w-3 h-3" strokeWidth={1.6} />
                </button>
              </Tooltip>

              <Tooltip
                content={is3D ? 'Переключить в плоскую 2D карту мира' : 'Переключить в 3D глобус'}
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

              <Tooltip content="Открыть карту на весь экран" side="bottom">
                <button
                  type="button"
                  aria-label="На весь экран"
                  onClick={() => setFullMapOpen(true)}
                  className="vt-btn vt-btn-ghost px-1.5 py-0.5 text-[10px] rounded"
                >
                  <Maximize2 className="w-3 h-3" strokeWidth={1.6} />
                </button>
              </Tooltip>
            </>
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

      {/* Interactive High-DPI Canvas Stage (3D Orthographic Globe OR 2D World Map) */}
      {!collapsed && (
        <>
          <div className="relative h-[136px] w-full">
            <InteractiveMapCanvas
              ref={canvasCtrlRef}
              mode={is3D ? '3d' : '2d'}
              destCode={code}
              dest={dest}
              hasRoute={hasRoute}
              isConnected={isConnected}
              isConnecting={isConnecting}
              dayNight={dayNight}
              countryNodes={countryNodes}
              paused={fullMapOpen}
              compact
              onSelectCountry={onSelectCountry}
              onHoverChange={setHoverInfo}
            />

            {/* Unobtrusive micro zoom controls */}
            <div className="absolute right-1.5 bottom-1.5 z-10 flex items-center gap-0.5 rounded-md bg-[#0B1018]/80 backdrop-blur-sm border border-white/[0.10] p-0.5">
              <Tooltip content="Приблизить карту" side="left">
                <button
                  type="button"
                  aria-label="Приблизить карту"
                  onClick={() => canvasCtrlRef.current?.zoomIn()}
                  className="vt-btn vt-btn-ghost w-5 h-5 p-0 rounded text-[#CBD5E1] hover:text-white"
                >
                  <Plus className="w-3 h-3" strokeWidth={1.8} />
                </button>
              </Tooltip>
              <Tooltip content="Отдалить карту" side="left">
                <button
                  type="button"
                  aria-label="Отдалить карту"
                  onClick={() => canvasCtrlRef.current?.zoomOut()}
                  className="vt-btn vt-btn-ghost w-5 h-5 p-0 rounded text-[#CBD5E1] hover:text-white"
                >
                  <Minus className="w-3 h-3" strokeWidth={1.8} />
                </button>
              </Tooltip>
            </div>
          </div>

          <div className="px-2.5 py-1.5 border-t border-white/[0.08] bg-black/25 backdrop-blur-sm flex items-center justify-between gap-2 text-[10px] font-mono">
            <span className="text-[var(--vt-fg-muted,#B8C6D8)] truncate">
              {isConnected
                ? 'Шифрованный канал'
                : isConnecting
                  ? 'Рукопожатие TLS/uTLS...'
                  : 'Готов к подключению'}
            </span>
            <div className="flex items-center gap-1.5 shrink-0 tabular-nums">
              {hasRoute && (
                <>
                  <span className="text-[var(--vt-fg-muted,#B8C6D8)]">{formatDistanceKm(distanceKm)}</span>
                  <span className="text-white/25">·</span>
                </>
              )}
              <span
                className={`transition-opacity duration-200 ${
                  isConnected ? 'text-[#34D399]' : 'text-[#E2E8F0]'
                }`}
              >
                {latencyText || '--'}
              </span>
            </div>
          </div>
        </>
      )}

      {/* Fullscreen Interactive Map Modal (lazy-loaded on demand via React Portal) */}
      {fullMapOpen && (
        <Suspense fallback={null}>
          <LazyFullMapModal
            open={fullMapOpen}
            onClose={closeFullMap}
            mode={is3D ? '3d' : '2d'}
            onModeChange={(nextMode) => setIs3D(nextMode === '3d')}
            dayNight={dayNight}
            onToggleDayNight={toggleDayNight}
            countryCode={code}
            dest={dest}
            serverName={hasRoute ? serverName : ''}
            latencyText={latencyText}
            state={state}
            distanceKm={distanceKm}
            countryNodes={countryNodes}
            onSelectCountry={onSelectCountry}
          />
        </Suspense>
      )}
    </div>
  )
}
