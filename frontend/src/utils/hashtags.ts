import type { Profile, Subscription } from '../../wailsjs/valtis-next/backend/core/models'
import type { LocationOverride } from '../../wailsjs/valtis-next/backend/custom/models'
import { QuickStatus, type ProbeResult } from '../../wailsjs/valtis-next/backend/probe/models'

export interface TagChipInfo {
  tag: string
  count: number
  kind: 'builtin' | 'custom'
  tone: 'cyan' | 'emerald' | 'amber' | 'violet' | 'rose' | 'gold' | 'slate'
  tooltip: string
}

export const PRESET_LOCATION_TAGS = [
  'Авто',
  'Игры',
  'YouTube',
  'AI',
  'LTE',
  '4K',
  'Работа',
  'Резерв',
]

interface SmartTagRule {
  tag: string
  tone: TagChipInfo['tone']
  tooltip: string
  match: (nameLow: string, p: Profile, pr?: ProbeResult) => boolean
}

const NUMBERED_LTE_RE = /(?:^|[^a-zа-я0-9])(?:lte|лте|4g|5g)[0-9+]*(?:gb|гб)?(?:$|[^a-zа-я0-9])/i
const EXPLICIT_HASHTAG_RE = /(?:^|\s)#([\p{L}\p{N}_-]{2,24})/gu

export type ProbeOutcomeClass = 'working' | 'light_ok' | 'timeout' | 'dead' | 'config_error' | 'untested'

export function isNonTransportProbeReason(reasonRaw?: string): boolean {
  const r = (reasonRaw || '').toLowerCase().trim()
  if (!r) return false
  if (r.startsWith('http_') || r.startsWith('ssrf_') || r.startsWith('dual_')) return true
  return (
    r.includes('custom_url_missing') ||
    r.includes('blocked_by_ip_policy') ||
    r.includes('blocked_by_policy') ||
    r.includes('urltest_unsupported') ||
    r.includes('profile_not_found') ||
    r.includes('html_captive_portal') ||
    r.includes('body_too_large')
  )
}

/**
 * Unified classification shared by subscription counters, smart hashtags (#Работают / #Таймаут / #Не работают),
 * and filters so numbers and badges never contradict each other.
 */
export function classifyProbeOutcome(p: Profile, pr?: ProbeResult): ProbeOutcomeClass {
  if (!pr) {
    if (p.latencyMs > 0) return 'working'
    if (p.latencyMs < 0) return 'timeout'
    return 'untested'
  }
  if (pr.quickStatus === QuickStatus.QuickStatusUnknown) {
    return 'untested'
  }
  const isPositive =
    !pr.autoDisabled &&
    pr.latencyMs >= 0 &&
    (pr.protocolTested
      ? pr.protocolWorking
      : pr.quickStatus === QuickStatus.QuickStatusOK || pr.quickStatus === QuickStatus.QuickStatusDegraded)

  if (isPositive) {
    // Bare TCP port check or direct Handshake does NOT confirm full VPN exit routing.
    if (pr.quickMode === 'tcp_only' || pr.quickMode === 'protocol_handshake') {
      return 'light_ok'
    }
    return 'working'
  }

  const reason = (pr.healthReason || '').toLowerCase()
  if (isNonTransportProbeReason(reason)) {
    return 'config_error'
  }

  const isHardDead =
    !pr.tcpFallbackOk &&
    (Boolean(pr.autoDisabled) ||
      reason.includes('refused') ||
      reason.includes('tls_handshake_fail') ||
      reason.includes('config_invalid') ||
      reason.includes('unsupported_transport') ||
      reason.includes('xray_missing'))

  if (isHardDead) {
    return 'dead'
  }
  return 'timeout'
}

const SMART_TAG_RULES: SmartTagRule[] = [
  {
    tag: 'Работают',
    tone: 'emerald',
    tooltip: 'Локации с подтвержденным проходом через VPN-туннель',
    match: (_n, p, pr) => classifyProbeOutcome(p, pr) === 'working',
  },
  {
    tag: 'Таймаут',
    tone: 'amber',
    tooltip: 'Таймаут замера пинга (не удалось замерить за отведенное время, но локация может работать)',
    match: (_n, p, pr) => classifyProbeOutcome(p, pr) === 'timeout',
  },
  {
    tag: 'Не работают',
    tone: 'rose',
    tooltip: '100% нерабочие локации (отказ сервера, битый конфиг, ошибка TLS/REALITY или 3 отказа подряд)',
    match: (_n, p, pr) => classifyProbeOutcome(p, pr) === 'dead',
  },
  {
    tag: 'Авто',
    tone: 'cyan',
    tooltip: 'Автоматические и балансируемые профили (Авто #1..#5, Auto)',
    match: (n) => /(?:^|[^a-zа-я0-9])(авто|auto)(?:$|[^a-zа-я0-9])/i.test(n) || n.includes('автовыбор'),
  },
  {
    tag: 'LTE',
    tone: 'amber',
    tooltip: 'Мобильные и LTE-локации (белые списки, 4G/5G)',
    match: (n) =>
      (NUMBERED_LTE_RE.test(n) && !/(?:^|[^a-z0-9])(4gb|5gb)(?:$|[^a-z0-9])/i.test(n)) ||
      n.includes('мобильн') ||
      n.includes('белые списки') ||
      n.includes('белый список') ||
      n.includes('whitelist'),
  },
  {
    tag: 'Игры',
    tone: 'violet',
    tooltip: 'Игровые узлы с низким джиттером (Игровой, Gaming, Steam)',
    match: (n) => n.includes('игр') || n.includes('game') || n.includes('gaming') || n.includes('steam') || n.includes('🎮'),
  },
  {
    tag: 'YouTube',
    tone: 'rose',
    tooltip: 'Узлы для YouTube, 4K-видео и стриминга',
    match: (n) =>
      n.includes('youtube') ||
      n.includes('ютуб') ||
      n.includes('стрим') ||
      n.includes('stream') ||
      n.includes('4k') ||
      n.includes('netflix'),
  },
  {
    tag: 'AI',
    tone: 'emerald',
    tooltip: 'Узлы для ИИ-сервисов (ChatGPT, Claude, Gemini, Google, AntiGravity)',
    match: (n) =>
      /(?:^|[^a-zа-я0-9])(ai|ии|gpt|chatgpt|openai|claude|gemini|antigravity|google)(?:$|[^a-zа-я0-9])/i.test(n),
  },
]

function extractInlineHashtags(name: string): string[] {
  const out: string[] = []
  let m: RegExpExecArray | null
  EXPLICIT_HASHTAG_RE.lastIndex = 0
  while ((m = EXPLICIT_HASHTAG_RE.exec(name)) !== null) {
    const raw = (m[1] || '').trim()
    // Ignore pure numeric labels like "#1", "#2" (e.g. "Авто #1")
    if (raw && !/^\d+$/.test(raw)) {
      out.push(raw)
    }
  }
  return out
}

/**
 * Computes all effective hashtags for a single profile:
 * 1) User/owner explicit tags on the profile override and parent subscription,
 * 2) Inline `#tag` tokens inside the server name (excluding `#1`, `#2`),
 * 3) Smart proxy-client auto-tags (`Авто`, `Игры`, `YouTube`, `AI`, `LTE`, `РУ-Мост`, `Прямой`, `VIP`, `Работают`).
 */
export function getEffectiveProfileTags(
  p: Profile,
  override?: LocationOverride,
  subTags?: string[],
  pr?: ProbeResult,
): Set<string> {
  const tags = new Set<string>()
  for (const t of override?.tags || []) {
    if (t.trim()) tags.add(t.trim())
  }
  for (const t of subTags || []) {
    if (t.trim()) tags.add(t.trim())
  }

  const displayName = (override?.customName || p.name || '').trim()
  for (const inline of extractInlineHashtags(displayName)) {
    tags.add(inline)
  }

  const low = displayName.toLowerCase()
  for (const rule of SMART_TAG_RULES) {
    if (rule.match(low, p, pr)) {
      tags.add(rule.tag)
    }
  }
  return tags
}

/**
 * Builds the live hashtag filter bar like Happ / Clash / Hiddify:
 * shows ONLY non-empty smart hashtags and user/owner hashtags with exact live counts
 * (zero dead empty chips!).
 */
export function buildHashtagChips(
  profiles: Profile[],
  subscriptions: Subscription[],
  overrides: Record<string, LocationOverride | undefined>,
  probeResults: Record<string, ProbeResult>,
): { chips: TagChipInfo[]; tagsByProfileId: Map<string, Set<string>> } {
  const subTagsById = new Map<string, string[]>()
  const explicitTags = new Set<string>()
  for (const s of subscriptions) {
    const st = s.tags || []
    subTagsById.set(s.id, st)
    for (const t of st) {
      if (t.trim()) explicitTags.add(t.trim())
    }
  }
  for (const ov of Object.values(overrides)) {
    for (const t of ov?.tags || []) {
      if (t.trim()) explicitTags.add(t.trim())
    }
  }

  const counts = new Map<string, number>()
  const tagsByProfileId = new Map<string, Set<string>>()

  for (const p of profiles) {
    const set = getEffectiveProfileTags(
      p,
      overrides[p.id],
      p.subId ? subTagsById.get(p.subId) : undefined,
      probeResults[p.id],
    )
    tagsByProfileId.set(p.id, set)
    for (const t of set) {
      counts.set(t, (counts.get(t) || 0) + 1)
    }
  }

  const smartOrder = new Map<string, SmartTagRule>()
  for (const r of SMART_TAG_RULES) {
    smartOrder.set(r.tag, r)
  }

  const chips: TagChipInfo[] = []
  const emitted = new Set<string>()

  // 1) User & subscription-owner custom tags first (always visible if assigned)
  for (const t of Array.from(explicitTags)) {
    const rule = smartOrder.get(t)
    chips.push({
      tag: t,
      count: counts.get(t) || 0,
      kind: 'custom',
      tone: rule?.tone || 'cyan',
      tooltip: rule?.tooltip || `Пользовательский/подписочный тег #${t}`,
    })
    emitted.add(t)
  }

  // 2) Smart proxy-client auto-tags that actually match >= 1 location (zero dead empty chips!)
  for (const rule of SMART_TAG_RULES) {
    if (emitted.has(rule.tag)) continue
    const cnt = counts.get(rule.tag) || 0
    if (cnt === 0) continue
    // Hide "Работают" chip if it equals every single node when all are already visible, and mark emitted so step 3 never re-adds it!
    if (rule.tag === 'Работают' && cnt === profiles.length && profiles.length > 0) {
      emitted.add(rule.tag)
      continue
    }
    chips.push({
      tag: rule.tag,
      count: cnt,
      kind: 'builtin',
      tone: rule.tone,
      tooltip: rule.tooltip,
    })
    emitted.add(rule.tag)
  }

  // 3) Any inline `#tag` discovered inside location names
  for (const [t, cnt] of counts.entries()) {
    if (emitted.has(t) || cnt <= 0) continue
    chips.push({
      tag: t,
      count: cnt,
      kind: 'custom',
      tone: 'slate',
      tooltip: `Тег из названия локации #${t}`,
    })
    emitted.add(t)
  }

  return { chips, tagsByProfileId }
}

export function tagToneClasses(tone: TagChipInfo['tone'], active: boolean): string {
  if (active) {
    switch (tone) {
      case 'emerald':
        return 'bg-emerald-500/20 border-emerald-400/60 text-emerald-200'
      case 'amber':
        return 'bg-amber-500/20 border-amber-400/60 text-amber-200'
      case 'violet':
        return 'bg-violet-500/20 border-violet-400/60 text-violet-200'
      case 'rose':
        return 'bg-rose-500/20 border-rose-400/60 text-rose-200'
      case 'gold':
        return 'bg-yellow-500/20 border-yellow-400/60 text-yellow-200'
      case 'cyan':
        return 'bg-[#00FFFF]/15 border-[#00FFFF]/60 text-[#00FFFF]'
      default:
        return 'bg-white/15 border-white/40 text-white'
    }
  }
  switch (tone) {
    case 'emerald':
      return 'bg-[#11161F] border-emerald-500/20 text-emerald-300/80 hover:border-emerald-400/45 hover:text-emerald-200'
    case 'amber':
      return 'bg-[#11161F] border-amber-500/20 text-amber-300/80 hover:border-amber-400/45 hover:text-amber-200'
    case 'violet':
      return 'bg-[#11161F] border-violet-500/20 text-violet-300/80 hover:border-violet-400/45 hover:text-violet-200'
    case 'rose':
      return 'bg-[#11161F] border-rose-500/20 text-rose-300/80 hover:border-rose-400/45 hover:text-rose-200'
    case 'gold':
      return 'bg-[#11161F] border-yellow-500/20 text-yellow-300/80 hover:border-yellow-400/45 hover:text-yellow-200'
    case 'cyan':
      return 'bg-[#11161F] border-[#00FFFF]/20 text-[#94A3B8] hover:border-[#00FFFF]/45 hover:text-[#EDEDED]'
    default:
      return 'bg-[#11161F] border-white/10 text-[#94A3B8] hover:border-white/25 hover:text-[#EDEDED]'
  }
}
