import React, { useEffect, useMemo, useRef, useState } from 'react'
import {
  Activity,
  Bell,
  Command,
  Globe,
  Keyboard,
  Network,
  Power,
  RefreshCw,
  Route,
  Search,
  Settings,
  Shield,
  Stethoscope,
  Terminal,
  Wifi,
  Zap,
} from 'lucide-react'
import type { Profile } from '../../wailsjs/valtis-next/backend/core/models'
import type { ProbeResult } from '../../wailsjs/valtis-next/backend/probe/models'
import { formatProtocolLabel } from '../utils/protocolLabel'
import { ServerIcon, stripFlagEmojis } from './ServerIcon'

export interface PaletteEntry {
  id: string
  category: 'Действия' | 'Настройки' | 'Локации'
  label: string
  subtitle?: string
  keywords: string
  icon?: React.ReactNode
  shortcut?: string
  onExecute: () => void
}

interface CommandPaletteProps {
  open: boolean
  isConnected: boolean
  profiles: Profile[]
  probeResults: Record<string, ProbeResult>
  onClose: () => void
  onToggleConnect: () => void
  onConnectProfile: (profileId: string) => void
  onRefreshSubs: () => void
  onPingAll: () => void
  onOpenSettingsTab: (tab: string) => void
}

function fuzzyScore(query: string, text: string): number {
  const q = query.trim().toLowerCase()
  if (!q) return 1
  const t = text.toLowerCase()
  if (t.includes(q)) {
    return t.startsWith(q) ? 100 : 60
  }
  let qi = 0
  let consecutive = 0
  let score = 0
  for (let ti = 0; ti < t.length && qi < q.length; ti++) {
    if (t[ti] === q[qi]) {
      qi++
      consecutive++
      score += 2 + consecutive
    } else {
      consecutive = 0
    }
  }
  return qi === q.length ? score : 0
}

export const CommandPalette: React.FC<CommandPaletteProps> = ({
  open,
  isConnected,
  profiles,
  probeResults,
  onClose,
  onToggleConnect,
  onConnectProfile,
  onRefreshSubs,
  onPingAll,
  onOpenSettingsTab,
}) => {
  const [query, setQuery] = useState('')
  const [selectedIndex, setSelectedIndex] = useState(0)
  const inputRef = useRef<HTMLInputElement | null>(null)
  const dialogRef = useRef<HTMLDivElement | null>(null)
  const itemRefs = useRef<(HTMLButtonElement | null)[]>([])

  useEffect(() => {
    if (!open) return
    setQuery('')
    setSelectedIndex(0)
    const raf = window.requestAnimationFrame(() => inputRef.current?.focus())
    return () => window.cancelAnimationFrame(raf)
  }, [open])

  const entries = useMemo<PaletteEntry[]>(() => {
    const actions: PaletteEntry[] = [
      {
        id: 'act-toggle',
        category: 'Действия',
        label: isConnected ? 'Отключить VPN' : 'Подключить VPN',
        subtitle: 'Переключить активное соединение',
        keywords: 'connect disconnect vpn toggle подключить отключить',
        icon: <Power className="w-3.5 h-3.5 text-[#00FFFF]" strokeWidth={1.6} />,
        shortcut: 'Ctrl+Shift+C',
        onExecute: onToggleConnect,
      },
      {
        id: 'act-ping',
        category: 'Действия',
        label: 'Проверить пинг всех локаций',
        subtitle: 'Запустить параллельный URLTest / Quick Ping',
        keywords: 'ping probe test latency пинг проверка',
        icon: <Zap className="w-3.5 h-3.5 text-[#F59E0B]" strokeWidth={1.6} />,
        onExecute: onPingAll,
      },
      {
        id: 'act-refresh',
        category: 'Действия',
        label: 'Обновить подписки',
        subtitle: 'Синхронизировать список серверов с HWID',
        keywords: 'refresh update subscription обновить подписку',
        icon: <RefreshCw className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        shortcut: 'Ctrl+R',
        onExecute: onRefreshSubs,
      },
      {
        id: 'act-diag',
        category: 'Действия',
        label: 'Открыть 9-шаговую диагностику',
        subtitle: 'Проверка портов, WinINET, SOCKS5, HTTP и внешнего IP',
        keywords: 'diagnostics tunnel check диагностика 9 шагов',
        icon: <Stethoscope className="w-3.5 h-3.5 text-[#34D399]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('tunnel'),
      },
      {
        id: 'act-lan',
        category: 'Действия',
        label: 'Раздать VPN по Wi-Fi / LAN',
        subtitle: 'Открыть настройки локальной сети и мастер раздачи на телефон / PS5 / TV',
        keywords: 'lan wifi share proxy ps5 tv раздать раздача сеть',
        icon: <Wifi className="w-3.5 h-3.5 text-[#00FFFF]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('tunnel'),
      },
    ]

    const settingsItems: PaletteEntry[] = [
      {
        id: 'set-security',
        category: 'Настройки',
        label: 'Безопасность и защита ТСПУ/РКН',
        subtitle: 'ON/OFF Guard, uTLS, 16 КБ фрагментация, Kill Switch, утечки',
        keywords: 'security kill switch tspu rkn leaks безопасность щит утечки',
        icon: <Shield className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        shortcut: 'Ctrl+,',
        onExecute: () => onOpenSettingsTab('security'),
      },
      {
        id: 'set-tunnel',
        category: 'Настройки',
        label: 'Туннель и порты',
        subtitle: 'Mixed / System Proxy / TUN, порты SOCKS5/HTTP, диагностика',
        keywords: 'tunnel tun proxy socks http ports туннель порты',
        icon: <Network className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('tunnel'),
      },
      {
        id: 'set-routing',
        category: 'Настройки',
        label: 'Маршруты и профили',
        subtitle: 'Global, Direct, RU Direct, Smart, пользовательские правила',
        keywords: 'routing rules geosite geoip маршруты правила',
        icon: <Route className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('routing'),
      },
      {
        id: 'set-dns',
        category: 'Настройки',
        label: 'DNS и блокировка рекламы',
        subtitle: 'DoH, FakeDNS, кастомный сервер',
        keywords: 'dns doh fakedns adblock',
        icon: <Globe className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('dns'),
      },
      {
        id: 'set-ping',
        category: 'Настройки',
        label: 'Пинг и 5-уровневый Probe',
        subtitle: 'Таймауты, слои TCP/TLS/Protocol/ICMP, история задержек',
        keywords: 'ping probe health monitor endpoint пинг пробы',
        icon: <Activity className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('ping'),
      },
      {
        id: 'set-notifications',
        category: 'Настройки',
        label: 'Уведомления и звуки',
        subtitle: 'Toast, Windows уведомления, трей и звуковые сигналы',
        keywords: 'notifications toast tray sound alerts уведомления звуки',
        icon: <Bell className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('notifications'),
      },
      {
        id: 'set-shortcuts',
        category: 'Настройки',
        label: 'Горячие клавиши',
        subtitle: 'Список всех сочетаний клавиш управления',
        keywords: 'shortcuts hotkeys keyboard клавиши',
        icon: <Keyboard className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('shortcuts'),
      },
      {
        id: 'set-logs',
        category: 'Настройки',
        label: 'Логи ядра sing-box',
        subtitle: 'Просмотр логов подключения и probe-движка',
        keywords: 'logs console debug логи',
        icon: <Terminal className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('logs'),
      },
      {
        id: 'set-connections',
        category: 'Настройки',
        label: 'Соединения и активный трафик',
        subtitle: 'Живые потоки sing-box, процессы, быстрые правила Direct/VPN',
        keywords: 'connections traffic monitor flows соединения трафик потоки',
        icon: <Activity className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('connections'),
      },
      {
        id: 'set-split',
        category: 'Настройки',
        label: 'Split Tunneling (раздельное туннелирование)',
        subtitle: 'Выбор приложений для обхода или принудительного VPN',
        keywords: 'split tunnel apps processes bypass приложения процессы',
        icon: <Route className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('split'),
      },
      {
        id: 'set-aegis',
        category: 'Настройки',
        label: 'Протокол VALTIS-Aegis',
        subtitle: '5 передач, мост РФ -> ЕС, автопилот волн, максимум анонимности',
        keywords: 'aegis xhttp vision anytls bridge протокол',
        icon: <Shield className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('aegis'),
      },
      {
        id: 'set-automation',
        category: 'Настройки',
        label: 'Автоматизация и автозапуск',
        subtitle: 'Auto-Switch, автообновление подписок, автозагрузка ОС',
        keywords: 'automation autostart autoswitch refresh автоматизация автозапуск',
        icon: <RefreshCw className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('automation'),
      },
      {
        id: 'set-locations',
        category: 'Настройки',
        label: 'Ключ, подписки и архив локаций',
        subtitle: 'Срок действия, трафик, живые/недоступные узлы, архив 7 дней',
        keywords: 'locations subscriptions keys archive ключи подписки архив',
        icon: <Globe className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('locations'),
      },
      {
        id: 'set-customization',
        category: 'Настройки',
        label: 'Оформление и пресеты настроек',
        subtitle: 'Акцентный цвет, плотность списка, 3D/2D карта, пресеты',
        keywords: 'customization theme appearance presets оформление тема пресеты',
        icon: <Settings className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('customization'),
      },
      {
        id: 'set-diagnostics',
        category: 'Настройки',
        label: 'Диагностика и Speed Test',
        subtitle: 'Health Dashboard 24ч, тест скорости, экспорт ZIP логов',
        keywords: 'diagnostics speedtest health zip диагностика скорость',
        icon: <Stethoscope className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('diagnostics'),
      },
      {
        id: 'set-system',
        category: 'Настройки',
        label: 'Система и язык (RU/EN)',
        subtitle: 'Автообновление, язык интерфейса, crash reports',
        keywords: 'system language ru en update система язык',
        icon: <Settings className="w-3.5 h-3.5 text-[#94A3B8]" strokeWidth={1.6} />,
        onExecute: () => onOpenSettingsTab('system'),
      },
    ]

    const locItems: PaletteEntry[] = profiles.map((p) => {
      const cleanName = stripFlagEmojis(p.name)
      const pr = probeResults[p.id]
      const lat = pr && pr.latencyMs >= 0 ? `${pr.latencyMs}ms` : p.latencyMs > 0 ? `${p.latencyMs}ms` : ''
      const proto = formatProtocolLabel(p)
      const safeAddr = p.address && !p.address.includes('скрыт') ? p.address : ''
      const subParts = [proto, safeAddr || 'IP скрыт', lat].filter(Boolean)
      return {
        id: `loc-${p.id}`,
        category: 'Локации',
        label: cleanName || safeAddr || 'Локация',
        subtitle: subParts.join(' · '),
        keywords: `${cleanName} ${safeAddr} ${p.country} ${proto} ${p.protocol}`,
        icon: <ServerIcon country={p.country} customIcon={p.customIcon} size="sm" />,
        onExecute: () => onConnectProfile(p.id),
      }
    })

    return [...actions, ...settingsItems, ...locItems]
  }, [isConnected, profiles, probeResults, onToggleConnect, onConnectProfile, onRefreshSubs, onPingAll, onOpenSettingsTab])

  const filtered = useMemo(() => {
    const q = query.trim()
    if (!q) {
      // Show actions + top settings + first 12 locations by default
      return entries.slice(0, 25)
    }
    return entries
      .map((item) => ({
        item,
        score: Math.max(
          fuzzyScore(q, item.label) * 1.4,
          fuzzyScore(q, item.subtitle || ''),
          fuzzyScore(q, item.keywords),
        ),
      }))
      .filter((x) => x.score > 0)
      .sort((a, b) => b.score - a.score)
      .slice(0, 30)
      .map((x) => x.item)
  }, [entries, query])

  useEffect(() => {
    setSelectedIndex(0)
  }, [query])

  useEffect(() => {
    if (!open) return
    itemRefs.current[selectedIndex]?.scrollIntoView({ block: 'nearest' })
  }, [open, selectedIndex])

  useEffect(() => {
    if (!open) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        onClose()
        return
      }
      if (e.key === 'ArrowDown') {
        e.preventDefault()
        setSelectedIndex((i) => (filtered.length > 0 ? (i + 1) % filtered.length : 0))
        return
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault()
        setSelectedIndex((i) => (filtered.length > 0 ? (i - 1 + filtered.length) % filtered.length : 0))
        return
      }
      if (e.key === 'Enter' && filtered[selectedIndex]) {
        e.preventDefault()
        const target = filtered[selectedIndex]
        onClose()
        target.onExecute()
      }
      if (e.key === 'Tab' && dialogRef.current) {
        // Basic focus trap keeping Tab inside palette input
        e.preventDefault()
        inputRef.current?.focus()
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [open, filtered, selectedIndex, onClose])

  if (!open) return null

  return (
    <div
      className="fixed inset-0 z-[92] bg-black/70 flex items-start justify-center pt-[12vh] px-4"
      onClick={onClose}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label="Палитра команд и быстрый поиск"
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-[540px] rounded-xl bg-[#141414] border border-[#262626] shadow-[0_24px_64px_rgba(0,0,0,0.85)] overflow-hidden vt-modal-enter"
      >
        <div className="px-3.5 py-3 border-b border-[#262626] flex items-center gap-2.5 bg-[#11151B]">
          <Search className="w-4 h-4 text-[#00FFFF] shrink-0" strokeWidth={1.7} />
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Поиск локаций, настроек или команд..."
            aria-label="Поиск локаций, настроек или команд"
            className="flex-1 bg-transparent text-sm text-[#EDEDED] placeholder-[#64748B] focus:outline-none"
          />
          <kbd className="px-1.5 py-0.5 rounded bg-[#1E1E1E] border border-[#262626] font-mono text-[10px] text-[#8A8A8A]">
            Esc
          </kbd>
        </div>

        <div className="max-h-[min(380px,62vh)] overflow-y-auto py-1.5">
          {filtered.length === 0 ? (
            <div className="py-10 px-4 text-center text-xs text-[#8A8A8A]">
              Ничего не найдено по запросу &laquo;{query}&raquo;
            </div>
          ) : (
            filtered.map((item, idx) => {
              const prev = idx > 0 ? filtered[idx - 1] : null
              const showHeader = !prev || prev.category !== item.category
              const active = idx === selectedIndex
              return (
                <React.Fragment key={item.id}>
                  {showHeader && (
                    <div className="px-3.5 pt-2 pb-1 text-[10px] font-mono uppercase tracking-wider text-[#64748B]">
                      {item.category}
                    </div>
                  )}
                  <button
                    ref={(el) => {
                      itemRefs.current[idx] = el
                    }}
                    type="button"
                    onMouseEnter={() => setSelectedIndex(idx)}
                    onClick={() => {
                      onClose()
                      item.onExecute()
                    }}
                    className={`w-full px-3.5 py-2 text-left flex items-center justify-between gap-3 transition-colors duration-100 ${
                      active ? 'bg-[#1E1E1E] text-[#FFFFFF]' : 'text-[#EDEDED] hover:bg-[#1A1A1A]'
                    }`}
                  >
                    <div className="flex items-center gap-2.5 min-w-0">
                      <span className="shrink-0 flex items-center justify-center w-5">{item.icon}</span>
                      <div className="min-w-0">
                        <div className="text-xs font-medium truncate">{item.label}</div>
                        {item.subtitle && (
                          <div className="text-[11px] font-mono text-[#8A8A8A] truncate">{item.subtitle}</div>
                        )}
                      </div>
                    </div>
                    {item.shortcut && (
                      <kbd className="shrink-0 px-1.5 py-0.5 rounded bg-[#0A0A0A] border border-[#262626] font-mono text-[10px] text-[#8A8A8A]">
                        {item.shortcut}
                      </kbd>
                    )}
                  </button>
                </React.Fragment>
              )
            })
          )}
        </div>

        <div className="px-3.5 py-2 border-t border-[#262626] bg-[#0D1016] flex items-center justify-between text-[10px] font-mono text-[#64748B]">
          <span className="inline-flex items-center gap-1.5">
            <Command className="w-3 h-3 text-[#00FFFF]" strokeWidth={1.6} />
            <span>Стрелки: выбор · Enter: выполнить</span>
          </span>
          <span>{filtered.length} результатов</span>
        </div>
      </div>
    </div>
  )
}
