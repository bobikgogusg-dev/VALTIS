import type { Profile, Subscription } from '../../wailsjs/valtis-next/backend/core/models'

export interface AnonymityCheck {
  allowed: boolean
  code: '' | 'auto_mode_blocked' | 'domestic_exit' | 'domestic_bridge_whitelist' | 'unencrypted_or_direct'
  reason: string
}

export interface RestrictionItem {
  id: string
  label: string
  reason: string
  targetTab: 'security' | 'ping' | 'routing' | 'dns' | 'tunnel' | 'auto' | 'custom' | 'split'
  ownerName: string
}

const MAX_ANON_AUTO_RE = /(?:^|[^a-zа-яё0-9])(авто|auto|автовыбор|balancer|баланс|smart\s*auto|best\s*auto)(?:[^a-zа-яё0-9]|$)/i
const MAX_ANON_BRIDGE_RE =
  /(через\s*рф|ру[\s\-·]*мост|ru[\s\-·]*bridge|бел(?:ые|ых|ым|ый)\s+спис(?:ки|ков|кам|ок)|whitelist|мобильн|cellular|(?:^|[^a-zа-яё0-9])(lte\d*|лте\d*|4g\+?|5g\+?)(?:[^a-zа-яё0-9]|$))/i
const MAX_ANON_DOMESTIC_RE =
  /(?:^|[^a-zа-яё0-9])(россия|russia|москва|moscow|спб|санкт[\s\-]*петербург|питер|екатеринбург|новосибирск|казань|direct|прямой\s*выход|без\s*vpn|локальный)(?:[^a-zа-яё0-9]|$)/i

function isPrivateOrLoopbackHost(addrRaw?: string): boolean {
  const host = (addrRaw || '').trim().toLowerCase()
  if (!host || host.includes('скрыт')) return false
  if (host === 'localhost' || host === '::1' || host.endsWith('.local') || host.endsWith('.lan')) return true
  if (host.startsWith('127.') || host.startsWith('10.') || host.startsWith('192.168.') || host.startsWith('169.254.')) {
    return true
  }
  const m172 = /^172\.(\d+)\./.exec(host)
  if (m172) {
    const second = Number(m172[1])
    if (second >= 16 && second <= 31) return true
  }
  return false
}

/**
 * Mirrors backend EvaluateProfileForMaxAnonymity so the UI can immediately gray out and disable
 * any auto-balancer, domestic RU exit, RU-bridge/whitelist/LTE hop, or direct/unencrypted proxy
 * whenever Maximum Anonymity Mode is enabled.
 */
export function evaluateProfileForMaxAnonymity(p: Profile): AnonymityCheck {
  const name = p.name || ''
  const outType =
    p.outbound && typeof p.outbound === 'object' ? String((p.outbound as Record<string, unknown>).type || '').toLowerCase() : ''

  if (
    MAX_ANON_AUTO_RE.test(name) ||
    outType === 'urltest' ||
    outType === 'selector' ||
    (p.rawXrayJson && p.rawXrayJson.toLowerCase().includes('"balancers"') && p.rawXrayJson.toLowerCase().includes('"observatory"'))
  ) {
    return {
      allowed: false,
      code: 'auto_mode_blocked',
      reason: 'Авто-режим заблокирован в Максимальной анонимности (возможен скрытый выбор небезопасного узла).',
    }
  }

  const proto = (p.protocol || '').toLowerCase().trim()
  if (
    !proto ||
    proto === 'direct' ||
    proto === 'block' ||
    proto === 'freedom' ||
    proto === 'socks' ||
    proto === 'socks5' ||
    proto === 'http' ||
    outType === 'direct' ||
    outType === 'block' ||
    outType === 'socks' ||
    outType === 'http'
  ) {
    return {
      allowed: false,
      code: 'unencrypted_or_direct',
      reason: `Незашифрованный или прямой прокси (${(proto || outType || 'DIRECT').toUpperCase()}) не скрывает трафик в Максимальной анонимности.`,
    }
  }

  if (isPrivateOrLoopbackHost(p.address)) {
    return {
      allowed: false,
      code: 'unencrypted_or_direct',
      reason: 'Локальный/приватный адрес сервера не скрывает ваш реальный IP.',
    }
  }

  if (MAX_ANON_BRIDGE_RE.test(name)) {
    return {
      allowed: false,
      code: 'domestic_bridge_whitelist',
      reason: 'РФ-мост / белые списки (LTE) заблокированы в Максимальной анонимности для исключения домашней юрисдикции.',
    }
  }

  const country = (p.country || '').toUpperCase().trim()
  if (country === 'RU' || MAX_ANON_DOMESTIC_RE.test(name)) {
    return {
      allowed: false,
      code: 'domestic_exit',
      reason: 'Выход в РФ / домашнем регионе не скрывает ваше местоположение и отключен в Максимальной анонимности.',
    }
  }

  return { allowed: true, code: '', reason: '' }
}

export function getSubOwnerLabel(sub?: Subscription | null): string {
  if (!sub) return 'ключа'
  const customOwner = (sub.ownerPolicy?.ownerName || '').trim()
  if (customOwner) return customOwner
  return (sub.name || 'ключа').trim()
}

export function getSubscriptionRestrictions(sub: Subscription): RestrictionItem[] {
  const owner = getSubOwnerLabel(sub)
  const op = sub.ownerPolicy
  const out: RestrictionItem[] = []

  if (sub.hideServerIp) {
    out.push({
      id: 'hide_ip',
      label: 'IP и экспорт скрыты',
      reason: sub.hideServerIpReason || `Владелец ключа «${owner}» скрыл IP серверов и запретил экспорт сырых конфигов.`,
      targetTab: 'auto',
      ownerName: owner,
    })
  } else if (op?.lockExport) {
    out.push({
      id: 'export',
      label: 'Экспорт URI/QR/JSON запрещен',
      reason: op.lockExportReason || `Владелец ключа «${owner}» запретил копирование URI, QR-код и просмотр JSON.`,
      targetTab: 'custom',
      ownerName: owner,
    })
  }
  if (sub.lockTspu) {
    out.push({
      id: 'tspu',
      label: 'Защита ТСПУ зафиксирована',
      reason: sub.lockTspuReason || `Владелец ключа «${owner}» зафиксировал параметры защиты ТСПУ 16 КБ.`,
      targetTab: 'security',
      ownerName: owner,
    })
  }
  if (op?.lockPing) {
    out.push({
      id: 'ping',
      label: 'Пинг зафиксирован',
      reason: op.lockPingReason || `Владелец ключа «${owner}» зафиксировал режим/URL проверки пинга.`,
      targetTab: 'ping',
      ownerName: owner,
    })
  }
  if (op?.lockRouting) {
    out.push({
      id: 'routing',
      label: 'Маршрутизация зафиксирована',
      reason: op.lockRoutingReason || `Владелец ключа «${owner}» запретил менять маршрутизацию и Split Tunneling.`,
      targetTab: 'routing',
      ownerName: owner,
    })
  } else if (op?.lockSplitTunneling) {
    out.push({
      id: 'split',
      label: 'Split Tunneling запрещен',
      reason: op.lockSplitTunnelingReason || `Владелец ключа «${owner}» запретил обход VPN через Split Tunneling.`,
      targetTab: 'split',
      ownerName: owner,
    })
  }
  if (op?.lockDns) {
    out.push({
      id: 'dns',
      label: 'DNS зафиксирован',
      reason: op.lockDnsReason || `Владелец ключа «${owner}» зафиксировал настройки DNS.`,
      targetTab: 'dns',
      ownerName: owner,
    })
  }
  if (op?.lockTunnel) {
    out.push({
      id: 'tunnel',
      label: 'Туннель зафиксирован',
      reason: op.lockTunnelReason || `Владелец ключа «${owner}» зафиксировал режим туннеля.`,
      targetTab: 'tunnel',
      ownerName: owner,
    })
  }
  if (op?.lockAutoRefresh) {
    out.push({
      id: 'autorefresh',
      label: 'Автообновление зафиксировано',
      reason: op.lockAutoRefreshReason || `Владелец ключа «${owner}» зафиксировал график автообновления ключа.`,
      targetTab: 'auto',
      ownerName: owner,
    })
  }
  if (op?.lockSpeedTest) {
    out.push({
      id: 'speedtest',
      label: 'Speed Test отключен',
      reason: op.lockSpeedTestReason || `Владелец ключа «${owner}» запретил тест скорости 100 КБ для этого тарифа.`,
      targetTab: 'ping',
      ownerName: owner,
    })
  }
  if (op?.lockCustomization) {
    out.push({
      id: 'custom',
      label: 'Редактирование локаций запрещено',
      reason: op.lockCustomizationReason || `Владелец ключа «${owner}» запретил переименование, иконки и оформление локаций.`,
      targetTab: 'custom',
      ownerName: owner,
    })
  }
  if (op?.lockAutoSwitch) {
    out.push({
      id: 'autoswitch',
      label: 'Автовыбор отключен',
      reason: op.lockAutoSwitchReason || `Владелец ключа «${owner}» запретил автоматическое переключение серверов.`,
      targetTab: 'auto',
      ownerName: owner,
    })
  }
  if (op?.allowedProtocols && op.allowedProtocols.length > 0) {
    out.push({
      id: 'protocols',
      label: `Только: ${op.allowedProtocols.map((p) => p.toUpperCase()).join(', ')}`,
      reason:
        op.allowedProtocolsReason ||
        `Владелец ключа «${owner}» разрешил только протоколы: ${op.allowedProtocols.join(', ')}.`,
      targetTab: 'security',
      ownerName: owner,
    })
  }
  return out
}
