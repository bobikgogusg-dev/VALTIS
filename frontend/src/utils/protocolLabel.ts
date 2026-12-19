import type { Profile } from '../../wailsjs/valtis-next/backend/core/models'

const CANONICAL_NAMES: Record<string, string> = {
  'valtis-genup': 'VALTIS-GENUP',
  genup: 'VALTIS-GENUP',
  'valtis-ghost': 'VALTIS-GHOST',
  'valtis-anchor': 'VALTIS-ANCHOR',
  'valtis-apex': 'VALTIS-APEX',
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

export function formatProtocolLabel(p: Profile | null | undefined): string {
  if (!p) return 'VALTIS-APEX'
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
    parts.push('Xray')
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
  if (protoKey === 'vless' && uriEnc && uriEnc !== 'none' && !parts.includes('Xray')) {
    parts.push('ML-KEM')
    parts.push('Xray')
  }

  return parts.join(' · ')
}
