import type { Profile } from '../../wailsjs/valtis-next/backend/core/models'

const CANONICAL_NAMES: Record<string, string> = {
  'valtis-aegis': 'VALTIS-Aegis',
  aegis: 'VALTIS-Aegis',
  anytls: 'AnyTLS',
  vless: 'VLESS',
  vmess: 'VMess',
  trojan: 'Trojan',
  shadowsocks: 'Shadowsocks',
  hysteria2: 'Hysteria2',
  tuic: 'TUIC',
  wireguard: 'WireGuard',
  amneziawg: 'AmneziaWG',
  socks: 'SOCKS5',
}

const AEGIS_GEAR_LABELS: Record<string, string> = {
  'xhttp-reality': 'XHTTP',
  xhttp: 'XHTTP',
  'vision-reality': 'Vision',
  vision: 'Vision',
  'anytls-pad': 'AnyTLS',
  anytls: 'AnyTLS',
  'xhttp-cdn': 'CDN',
  cdn: 'CDN',
  'ru-bridge': 'RU-Мост',
  bridge: 'RU-Мост',
}

function queryParamFromRawURI(rawUri: string | undefined, key: string): string {
  if (!rawUri) return ''
  const qIdx = rawUri.indexOf('?')
  if (qIdx < 0) return ''
  const hashIdx = rawUri.indexOf('#', qIdx)
  const qs = hashIdx >= 0 ? rawUri.slice(qIdx + 1, hashIdx) : rawUri.slice(qIdx + 1)
  try {
    return (new URLSearchParams(qs).get(key) || '').trim().toLowerCase()
  } catch {
    return ''
  }
}

function rawQueryParamFromRawURI(rawUri: string | undefined, key: string): string {
  if (!rawUri) return ''
  const qIdx = rawUri.indexOf('?')
  if (qIdx < 0) return ''
  const hashIdx = rawUri.indexOf('#', qIdx)
  const qs = hashIdx >= 0 ? rawUri.slice(qIdx + 1, hashIdx) : rawUri.slice(qIdx + 1)
  try {
    return (new URLSearchParams(qs).get(key) || '').trim()
  } catch {
    return ''
  }
}

function decodeBase64UrlJson(b64: string): Record<string, unknown> | null {
  try {
    const norm = b64.replace(/-/g, '+').replace(/_/g, '/')
    const pad = norm.length % 4 === 0 ? '' : '='.repeat(4 - (norm.length % 4))
    const decoded = atob(norm + pad)
    if (!decoded.startsWith('{')) return null
    return JSON.parse(decoded) as Record<string, unknown>
  } catch {
    return null
  }
}

function hasAegisXHTTPExtraSignature(rawUri: string | undefined): boolean {
  const extraRaw = rawQueryParamFromRawURI(rawUri, 'extra')
  if (!extraRaw || !extraRaw.startsWith('{')) return false
  try {
    const ex = JSON.parse(extraRaw) as Record<string, unknown>
    return ex.xPaddingKey === 'x_pad' && ex.xPaddingObfsMode === true && ex.noGRPCHeader === true
  } catch {
    return false
  }
}

/**
 * Returns the canonical VALTIS-Aegis gear ID if and only if the profile is a native
 * `valtis-aegis://` / `aegis://` link or an exported VALTIS-Aegis compatibility URI.
 * Returns empty string for third-party subscriptions so their true wire protocol stays intact.
 */
export function detectAegisGear(p: Profile | null | undefined): string {
  if (!p) return ''
  const protoKey = (p.protocol || '').toLowerCase()
  const raw = (p.rawUri || '').trim()
  const rawLower = raw.toLowerCase()
  const ob = (p.outbound || {}) as Record<string, unknown>

  const isNativeAegis =
    protoKey === 'valtis-aegis' ||
    protoKey === 'aegis' ||
    rawLower.startsWith('valtis-aegis://') ||
    rawLower.startsWith('aegis://')

  if (isNativeAegis) {
    if (typeof ob.active_gear === 'string' && ob.active_gear.trim()) {
      return ob.active_gear.trim().toLowerCase()
    }
    const qGear = queryParamFromRawURI(raw, 'gear')
    if (qGear) return qGear

    // Parse valtis-aegis://<base64url-json>#Name payload to read active_gear accurately
    const schemeEnd = raw.indexOf('://')
    if (schemeEnd >= 0) {
      let body = raw.slice(schemeEnd + 3)
      const hashIdx = body.indexOf('#')
      if (hashIdx >= 0) body = body.slice(0, hashIdx)
      if (body && !body.includes('@') && !body.includes(':')) {
        const parsed = decodeBase64UrlJson(body)
        if (parsed && typeof parsed.active_gear === 'string' && parsed.active_gear.trim()) {
          return parsed.active_gear.trim().toLowerCase()
        }
      }
    }
    return 'xhttp-reality'
  }

  // Exported VALTIS-Aegis compat URI (?aegis=<gear>) or preserved outbound metadata when rawUri is hidden (hide-server-ip=1)
  const aegisParam = queryParamFromRawURI(raw, 'aegis')
  if (aegisParam && AEGIS_GEAR_LABELS[aegisParam]) {
    return aegisParam
  }
  const obAegisGear =
    typeof ob.aegis_gear === 'string' && ob.aegis_gear.trim()
      ? ob.aegis_gear.trim().toLowerCase()
      : typeof ob.active_gear === 'string' && ob.active_gear.trim()
        ? ob.active_gear.trim().toLowerCase()
        : ''
  if (obAegisGear && AEGIS_GEAR_LABELS[obAegisGear]) {
    return obAegisGear
  }

  // Legacy pre-1.1.7 exported Aegis XHTTP links (strict exact extra-JSON fingerprint)
  if (protoKey === 'vless' && hasAegisXHTTPExtraSignature(raw)) {
    const uriSec = queryParamFromRawURI(raw, 'security')
    return uriSec === 'tls' ? 'xhttp-cdn' : 'xhttp-reality'
  }

  return ''
}

export function isAegisProfile(p: Profile | null | undefined): boolean {
  return detectAegisGear(p) !== ''
}

export function formatAegisGearShort(gear: string): string {
  return AEGIS_GEAR_LABELS[(gear || '').toLowerCase()] || ''
}

export function formatProtocolLabel(p: Profile | null | undefined): string {
  if (!p) return 'VALTIS-Aegis'

  const aegisGear = detectAegisGear(p)
  if (aegisGear) {
    const gearLabel = formatAegisGearShort(aegisGear)
    return gearLabel ? `VALTIS-Aegis · ${gearLabel}` : 'VALTIS-Aegis'
  }

  const protoKey = (p.protocol || '').toLowerCase()
  const base = CANONICAL_NAMES[protoKey] || p.protocol.toUpperCase()

  // Hysteria2, TUIC, Shadowsocks, SOCKS5, and native VALTIS protocols are self-explanatory
  if (
    protoKey === 'hysteria2' ||
    protoKey === 'tuic' ||
    protoKey === 'shadowsocks' ||
    protoKey === 'wireguard' ||
    protoKey === 'amneziawg' ||
    protoKey === 'socks' ||
    protoKey.startsWith('valtis-')
  ) {
    return base
  }

  const ob = (p.outbound || {}) as Record<string, unknown>
  const tls = (ob.tls || {}) as Record<string, unknown>
  const reality = (tls.reality || {}) as Record<string, unknown>
  const transport = (ob.transport || {}) as Record<string, unknown>

  const uriSec = queryParamFromRawURI(p.rawUri, 'security')
  const uriType = queryParamFromRawURI(p.rawUri, 'type')
  const uriFlow = queryParamFromRawURI(p.rawUri, 'flow')
  const uriEnc = queryParamFromRawURI(p.rawUri, 'encryption')

  const parts: string[] = [base]

  if (reality.enabled || uriSec === 'reality') {
    parts.push('Reality')
  } else if (tls.enabled || uriSec === 'tls') {
    parts.push('TLS')
  }

  // Prefer exact URI transport label (distinguishes XHTTP vs HTTPUpgrade vs gRPC vs WS)
  const obTr = typeof transport.type === 'string' ? transport.type.toLowerCase() : ''
  const tr = uriType || obTr
  if (tr === 'xhttp' || tr === 'splithttp') {
    parts.push('XHTTP')
  } else if (tr === 'grpc') {
    parts.push('gRPC')
  } else if (tr === 'ws') {
    parts.push('WS')
  } else if (tr === 'httpupgrade') {
    parts.push('HTTPUpgrade')
  } else if (tr === 'http' || tr === 'h2') {
    parts.push('HTTP/2')
  } else if (uriFlow.includes('vision') || (typeof ob.flow === 'string' && ob.flow.includes('vision'))) {
    parts.push('Vision')
  }
  const obEnc = typeof ob.encryption === 'string' ? ob.encryption.trim().toLowerCase() : ''
  const effectiveEnc = uriEnc || obEnc
  if (protoKey === 'vless' && effectiveEnc && effectiveEnc !== 'none') {
    parts.push('ML-KEM')
  }

  return parts.join(' · ')
}
