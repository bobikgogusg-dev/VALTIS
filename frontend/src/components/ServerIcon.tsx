import React from 'react'
import {
  Compass,
  Crown,
  Flame,
  Gamepad2,
  Gem,
  Ghost,
  Globe,
  Lock,
  Radio,
  Rocket,
  Server,
  Shield,
  Sparkles,
  Star,
  Terminal,
  Zap,
} from 'lucide-react'

export interface CountryMeta {
  code: string
  ru: string
  en: string
}

export const COUNTRIES: CountryMeta[] = [
  { code: 'DE', ru: 'Германия', en: 'Germany' },
  { code: 'NL', ru: 'Нидерланды', en: 'Netherlands' },
  { code: 'FI', ru: 'Финляндия', en: 'Finland' },
  { code: 'US', ru: 'США', en: 'United States' },
  { code: 'GB', ru: 'Великобритания', en: 'United Kingdom' },
  { code: 'FR', ru: 'Франция', en: 'France' },
  { code: 'SE', ru: 'Швеция', en: 'Sweden' },
  { code: 'PL', ru: 'Польша', en: 'Poland' },
  { code: 'TR', ru: 'Турция', en: 'Turkey' },
  { code: 'SG', ru: 'Сингапур', en: 'Singapore' },
  { code: 'JP', ru: 'Япония', en: 'Japan' },
  { code: 'CH', ru: 'Швейцария', en: 'Switzerland' },
  { code: 'KZ', ru: 'Казахстан', en: 'Kazakhstan' },
  { code: 'LV', ru: 'Латвия', en: 'Latvia' },
  { code: 'EE', ru: 'Эстония', en: 'Estonia' },
  { code: 'LT', ru: 'Литва', en: 'Lithuania' },
  { code: 'AT', ru: 'Австрия', en: 'Austria' },
  { code: 'RU', ru: 'Россия', en: 'Russia' },
  { code: 'UA', ru: 'Украина', en: 'Ukraine' },
  { code: 'BY', ru: 'Беларусь', en: 'Belarus' },
  { code: 'CZ', ru: 'Чехия', en: 'Czechia' },
  { code: 'ES', ru: 'Испания', en: 'Spain' },
  { code: 'IT', ru: 'Италия', en: 'Italy' },
  { code: 'CA', ru: 'Канада', en: 'Canada' },
  { code: 'HK', ru: 'Гонконг', en: 'Hong Kong' },
  { code: 'AE', ru: 'ОАЭ', en: 'UAE' },
  { code: 'NO', ru: 'Норвегия', en: 'Norway' },
  { code: 'IE', ru: 'Ирландия', en: 'Ireland' },
  { code: 'BG', ru: 'Болгария', en: 'Bulgaria' },
  { code: 'RO', ru: 'Румыния', en: 'Romania' },
  { code: 'MD', ru: 'Молдова', en: 'Moldova' },
  { code: 'IL', ru: 'Израиль', en: 'Israel' },
  { code: 'KR', ru: 'Южная Корея', en: 'South Korea' },
  { code: 'AU', ru: 'Австралия', en: 'Australia' },
  { code: 'BR', ru: 'Бразилия', en: 'Brazil' },
  { code: 'IN', ru: 'Индия', en: 'India' },
  { code: 'LU', ru: 'Люксембург', en: 'Luxembourg' },
  { code: 'BE', ru: 'Бельгия', en: 'Belgium' },
  { code: 'DK', ru: 'Дания', en: 'Denmark' },
  { code: 'PT', ru: 'Португалия', en: 'Portugal' },
  { code: 'GR', ru: 'Греция', en: 'Greece' },
  { code: 'HU', ru: 'Венгрия', en: 'Hungary' },
  { code: 'SK', ru: 'Словакия', en: 'Slovakia' },
  { code: 'RS', ru: 'Сербия', en: 'Serbia' },
  { code: 'AM', ru: 'Армения', en: 'Armenia' },
  { code: 'GE', ru: 'Грузия', en: 'Georgia' },
  { code: 'CY', ru: 'Кипр', en: 'Cyprus' },
  { code: 'IS', ru: 'Исландия', en: 'Iceland' },
  { code: 'VN', ru: 'Вьетнам', en: 'Vietnam' },
  { code: 'TH', ru: 'Таиланд', en: 'Thailand' },
  { code: 'ID', ru: 'Индонезия', en: 'Indonesia' },
  { code: 'TW', ru: 'Тайвань', en: 'Taiwan' },
  { code: 'AR', ru: 'Аргентина', en: 'Argentina' },
  { code: 'MX', ru: 'Мексика', en: 'Mexico' },
  { code: 'ZA', ru: 'ЮАР', en: 'South Africa' },
  { code: 'HR', ru: 'Хорватия', en: 'Croatia' },
  { code: 'UZ', ru: 'Узбекистан', en: 'Uzbekistan' },
  { code: 'AZ', ru: 'Азербайджан', en: 'Azerbaijan' },
]

export interface IconPreset {
  id: string
  ru: string
  en: string
  bg: string
  fg: string
  Icon: React.ComponentType<{ className?: string }>
}

export const ICON_PRESETS: IconPreset[] = [
  { id: 'shield', ru: 'Защита', en: 'Shield', bg: 'bg-teal-500/15 border-teal-400/35', fg: 'text-teal-400', Icon: Shield },
  { id: 'zap', ru: 'Быстрый', en: 'Fast', bg: 'bg-amber-500/15 border-amber-400/35', fg: 'text-amber-400', Icon: Zap },
  { id: 'rocket', ru: 'Ракета', en: 'Rocket', bg: 'bg-sky-500/15 border-sky-400/35', fg: 'text-sky-400', Icon: Rocket },
  { id: 'gamepad', ru: 'Игры', en: 'Gaming', bg: 'bg-emerald-500/15 border-emerald-400/35', fg: 'text-emerald-400', Icon: Gamepad2 },
  { id: 'star', ru: 'Избранный', en: 'Star', bg: 'bg-yellow-500/15 border-yellow-400/35', fg: 'text-yellow-400', Icon: Star },
  { id: 'crown', ru: 'VIP', en: 'VIP', bg: 'bg-orange-500/15 border-orange-400/35', fg: 'text-orange-400', Icon: Crown },
  { id: 'flame', ru: 'Топ', en: 'Hot', bg: 'bg-rose-500/15 border-rose-400/35', fg: 'text-rose-400', Icon: Flame },
  { id: 'diamond', ru: 'Премиум', en: 'Premium', bg: 'bg-cyan-500/15 border-cyan-400/35', fg: 'text-cyan-400', Icon: Gem },
  { id: 'lock', ru: 'Приват', en: 'Private', bg: 'bg-indigo-500/15 border-indigo-400/35', fg: 'text-indigo-400', Icon: Lock },
  { id: 'ghost', ru: 'Стелс', en: 'Stealth', bg: 'bg-slate-500/20 border-slate-400/35', fg: 'text-slate-300', Icon: Ghost },
  { id: 'server', ru: 'Узел', en: 'Node', bg: 'bg-blue-500/15 border-blue-400/35', fg: 'text-blue-400', Icon: Server },
  { id: 'globe', ru: 'Мир', en: 'Global', bg: 'bg-teal-500/15 border-teal-400/35', fg: 'text-teal-300', Icon: Globe },
  { id: 'compass', ru: 'Маршрут', en: 'Route', bg: 'bg-emerald-500/15 border-emerald-400/35', fg: 'text-emerald-300', Icon: Compass },
  { id: 'radio', ru: 'Стрим', en: 'Stream', bg: 'bg-pink-500/15 border-pink-400/35', fg: 'text-pink-400', Icon: Radio },
  { id: 'terminal', ru: 'Dev', en: 'Dev', bg: 'bg-lime-500/15 border-lime-400/35', fg: 'text-lime-400', Icon: Terminal },
  { id: 'sparkles', ru: 'Ультра', en: 'Ultra', bg: 'bg-sky-500/15 border-sky-400/35', fg: 'text-sky-300', Icon: Sparkles },
]

// Removes raw Unicode regional indicator flag emojis (which Windows renders as ugly "DE", "NL" text)
// so they do not duplicate next to our crisp SVG flag badge.
export function stripFlagEmojis(name: string): string {
  if (!name) return ''
  const cleaned = name.replace(/[\uD83C][\uDDE6-\uDDFF][\uD83C][\uDDE6-\uDDFF]/g, '').trim()
  return cleaned || name
}

function renderFlagPaths(code: string): React.ReactNode | null {
  switch (code) {
    // Horizontal tricolors (viewBox 0 0 28 20)
    case 'DE':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#18181B" />
          <rect width="28" height="6.67" y="6.67" fill="#DC2626" />
          <rect width="28" height="6.67" y="13.33" fill="#FACC15" />
        </>
      )
    case 'NL':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#AE1C28" />
          <rect width="28" height="6.67" y="6.67" fill="#FFFFFF" />
          <rect width="28" height="6.67" y="13.33" fill="#21468B" />
        </>
      )
    case 'RU':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#FFFFFF" />
          <rect width="28" height="6.67" y="6.67" fill="#1D4ED8" />
          <rect width="28" height="6.67" y="13.33" fill="#DC2626" />
        </>
      )
    case 'EE':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#2563EB" />
          <rect width="28" height="6.67" y="6.67" fill="#18181B" />
          <rect width="28" height="6.67" y="13.33" fill="#FFFFFF" />
        </>
      )
    case 'LT':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#FBBF24" />
          <rect width="28" height="6.67" y="6.67" fill="#15803D" />
          <rect width="28" height="6.67" y="13.33" fill="#B91C1C" />
        </>
      )
    case 'AT':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#DC2626" />
          <rect width="28" height="6.67" y="6.67" fill="#FFFFFF" />
          <rect width="28" height="6.67" y="13.33" fill="#DC2626" />
        </>
      )
    case 'LV':
      return (
        <>
          <rect width="28" height="20" fill="#991B1B" />
          <rect width="28" height="4" y="8" fill="#FFFFFF" />
        </>
      )
    case 'LU':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#EF4444" />
          <rect width="28" height="6.67" y="6.67" fill="#FFFFFF" />
          <rect width="28" height="6.67" y="13.33" fill="#38BDF8" />
        </>
      )
    case 'BG':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#FFFFFF" />
          <rect width="28" height="6.67" y="6.67" fill="#16A34A" />
          <rect width="28" height="6.67" y="13.33" fill="#DC2626" />
        </>
      )
    case 'HU':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#CE2939" />
          <rect width="28" height="6.67" y="6.67" fill="#FFFFFF" />
          <rect width="28" height="6.67" y="13.33" fill="#477050" />
        </>
      )
    case 'AM':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#DC2626" />
          <rect width="28" height="6.67" y="6.67" fill="#1D4ED8" />
          <rect width="28" height="6.67" y="13.33" fill="#F59E0B" />
        </>
      )
    case 'PL':
      return (
        <>
          <rect width="28" height="10" y="0" fill="#FFFFFF" />
          <rect width="28" height="10" y="10" fill="#DC2626" />
        </>
      )
    case 'UA':
      return (
        <>
          <rect width="28" height="10" y="0" fill="#2563EB" />
          <rect width="28" height="10" y="10" fill="#FACC15" />
        </>
      )
    case 'ID':
      return (
        <>
          <rect width="28" height="10" y="0" fill="#DC2626" />
          <rect width="28" height="10" y="10" fill="#FFFFFF" />
        </>
      )
    case 'ES':
      return (
        <>
          <rect width="28" height="5" y="0" fill="#C8102E" />
          <rect width="28" height="10" y="5" fill="#FACC15" />
          <rect width="28" height="5" y="15" fill="#C8102E" />
          <rect x="6" y="7.5" width="3" height="5" rx="0.8" fill="#B91C1C" />
        </>
      )
    case 'AR':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#60A5FA" />
          <rect width="28" height="6.67" y="6.67" fill="#FFFFFF" />
          <rect width="28" height="6.67" y="13.33" fill="#60A5FA" />
          <circle cx="14" cy="10" r="2.1" fill="#F59E0B" />
        </>
      )
    case 'IN':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#F97316" />
          <rect width="28" height="6.67" y="6.67" fill="#FFFFFF" />
          <rect width="28" height="6.67" y="13.33" fill="#16A34A" />
          <circle cx="14" cy="10" r="2.2" fill="none" stroke="#1D4ED8" strokeWidth="0.9" />
        </>
      )
    case 'RS':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#C8102E" />
          <rect width="28" height="6.67" y="6.67" fill="#1D4ED8" />
          <rect width="28" height="6.67" y="13.33" fill="#FFFFFF" />
          <rect x="6.5" y="6.5" width="4" height="6" rx="1" fill="#FACC15" stroke="#B91C1C" strokeWidth="0.7" />
        </>
      )
    case 'SK':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#FFFFFF" />
          <rect width="28" height="6.67" y="6.67" fill="#1D4ED8" />
          <rect width="28" height="6.67" y="13.33" fill="#DC2626" />
          <path d="M6.5 6h4.5v4.5c0 2-2.25 3.2-2.25 3.2S6.5 12.5 6.5 10.5V6z" fill="#DC2626" stroke="#FFFFFF" strokeWidth="0.6" />
        </>
      )
    case 'HR':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#DC2626" />
          <rect width="28" height="6.67" y="6.67" fill="#FFFFFF" />
          <rect width="28" height="6.67" y="13.33" fill="#1D4ED8" />
          <rect x="11.5" y="6.5" width="5" height="6.5" rx="0.8" fill="#DC2626" stroke="#FFFFFF" strokeWidth="0.6" />
        </>
      )
    case 'AZ':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#0EA5E9" />
          <rect width="28" height="6.67" y="6.67" fill="#DC2626" />
          <rect width="28" height="6.67" y="13.33" fill="#16A34A" />
          <circle cx="13.5" cy="10" r="2.2" fill="#FFFFFF" />
          <circle cx="14.3" cy="10" r="1.7" fill="#DC2626" />
        </>
      )
    case 'UZ':
      return (
        <>
          <rect width="28" height="6.4" y="0" fill="#0EA5E9" />
          <rect width="28" height="0.8" y="6.4" fill="#DC2626" />
          <rect width="28" height="5.6" y="7.2" fill="#FFFFFF" />
          <rect width="28" height="0.8" y="12.8" fill="#DC2626" />
          <rect width="28" height="6.4" y="13.6" fill="#16A34A" />
        </>
      )
    case 'BY':
      return (
        <>
          <rect width="28" height="13.5" y="0" fill="#CE2029" />
          <rect width="28" height="6.5" y="13.5" fill="#16A34A" />
          <rect width="4" height="20" x="0" fill="#FFFFFF" />
          <rect width="2" height="20" x="1" fill="#CE2029" opacity="0.7" />
        </>
      )
    case 'TH':
      return (
        <>
          <rect width="28" height="3.3" y="0" fill="#DC2626" />
          <rect width="28" height="3.3" y="3.3" fill="#FFFFFF" />
          <rect width="28" height="6.8" y="6.6" fill="#1E3A8A" />
          <rect width="28" height="3.3" y="13.4" fill="#FFFFFF" />
          <rect width="28" height="3.3" y="16.7" fill="#DC2626" />
        </>
      )

    // Vertical tricolors
    case 'FR':
      return (
        <>
          <rect width="9.34" height="20" x="0" fill="#1D4ED8" />
          <rect width="9.34" height="20" x="9.33" fill="#FFFFFF" />
          <rect width="9.34" height="20" x="18.66" fill="#DC2626" />
        </>
      )
    case 'IT':
      return (
        <>
          <rect width="9.34" height="20" x="0" fill="#16A34A" />
          <rect width="9.34" height="20" x="9.33" fill="#FFFFFF" />
          <rect width="9.34" height="20" x="18.66" fill="#DC2626" />
        </>
      )
    case 'IE':
      return (
        <>
          <rect width="9.34" height="20" x="0" fill="#16A34A" />
          <rect width="9.34" height="20" x="9.33" fill="#FFFFFF" />
          <rect width="9.34" height="20" x="18.66" fill="#F97316" />
        </>
      )
    case 'BE':
      return (
        <>
          <rect width="9.34" height="20" x="0" fill="#18181B" />
          <rect width="9.34" height="20" x="9.33" fill="#FACC15" />
          <rect width="9.34" height="20" x="18.66" fill="#DC2626" />
        </>
      )
    case 'RO':
      return (
        <>
          <rect width="9.34" height="20" x="0" fill="#1D4ED8" />
          <rect width="9.34" height="20" x="9.33" fill="#FACC15" />
          <rect width="9.34" height="20" x="18.66" fill="#DC2626" />
        </>
      )
    case 'MD':
      return (
        <>
          <rect width="9.34" height="20" x="0" fill="#1D4ED8" />
          <rect width="9.34" height="20" x="9.33" fill="#FACC15" />
          <rect width="9.34" height="20" x="18.66" fill="#DC2626" />
          <circle cx="14" cy="10" r="2.2" fill="#92400E" />
        </>
      )
    case 'MX':
      return (
        <>
          <rect width="9.34" height="20" x="0" fill="#15803D" />
          <rect width="9.34" height="20" x="9.33" fill="#FFFFFF" />
          <rect width="9.34" height="20" x="18.66" fill="#DC2626" />
          <circle cx="14" cy="10" r="2.2" fill="#78350F" />
        </>
      )
    case 'PT':
      return (
        <>
          <rect width="11" height="20" x="0" fill="#15803D" />
          <rect width="17" height="20" x="11" fill="#DC2626" />
          <circle cx="11" cy="10" r="3.4" fill="#FACC15" />
          <rect x="9.6" y="8.4" width="2.8" height="3.2" rx="0.5" fill="#DC2626" />
        </>
      )
    case 'CA':
      return (
        <>
          <rect width="7" height="20" x="0" fill="#DC2626" />
          <rect width="14" height="20" x="7" fill="#FFFFFF" />
          <rect width="7" height="20" x="21" fill="#DC2626" />
          <path d="M14 5.2l1.2 3.1 2.5-.6-1.3 2.4 1.6 1.2-2.8.8.4 2.7h-3.2l.4-2.7-2.8-.8 1.6-1.2-1.3-2.4 2.5.6z" fill="#DC2626" />
        </>
      )

    // Nordic crosses & Switzerland / Georgia / UK / Greece
    case 'FI':
      return (
        <>
          <rect width="28" height="20" fill="#FFFFFF" />
          <rect width="28" height="4.5" y="7.75" fill="#1D4ED8" />
          <rect width="4.5" height="20" x="8" fill="#1D4ED8" />
        </>
      )
    case 'SE':
      return (
        <>
          <rect width="28" height="20" fill="#0284C7" />
          <rect width="28" height="4" y="8" fill="#FACC15" />
          <rect width="4" height="20" x="8" fill="#FACC15" />
        </>
      )
    case 'DK':
      return (
        <>
          <rect width="28" height="20" fill="#C8102E" />
          <rect width="28" height="3.4" y="8.3" fill="#FFFFFF" />
          <rect width="3.4" height="20" x="8.2" fill="#FFFFFF" />
        </>
      )
    case 'NO':
      return (
        <>
          <rect width="28" height="20" fill="#C8102E" />
          <rect width="28" height="5" y="7.5" fill="#FFFFFF" />
          <rect width="5" height="20" x="7.5" fill="#FFFFFF" />
          <rect width="28" height="2.6" y="8.7" fill="#1E3A8A" />
          <rect width="2.6" height="20" x="8.7" fill="#1E3A8A" />
        </>
      )
    case 'IS':
      return (
        <>
          <rect width="28" height="20" fill="#1D4ED8" />
          <rect width="28" height="5" y="7.5" fill="#FFFFFF" />
          <rect width="5" height="20" x="7.5" fill="#FFFFFF" />
          <rect width="28" height="2.6" y="8.7" fill="#DC2626" />
          <rect width="2.6" height="20" x="8.7" fill="#DC2626" />
        </>
      )
    case 'CH':
      return (
        <>
          <rect width="28" height="20" fill="#DC2626" />
          <rect x="11.6" y="4.5" width="4.8" height="11" fill="#FFFFFF" />
          <rect x="8.5" y="7.6" width="11" height="4.8" fill="#FFFFFF" />
        </>
      )
    case 'GE':
      return (
        <>
          <rect width="28" height="20" fill="#FFFFFF" />
          <rect width="28" height="3.6" y="8.2" fill="#DC2626" />
          <rect width="3.6" height="20" x="12.2" fill="#DC2626" />
          <rect x="5" y="3.5" width="2.4" height="0.9" fill="#DC2626" />
          <rect x="5.75" y="2.75" width="0.9" height="2.4" fill="#DC2626" />
          <rect x="20.6" y="3.5" width="2.4" height="0.9" fill="#DC2626" />
          <rect x="21.35" y="2.75" width="0.9" height="2.4" fill="#DC2626" />
          <rect x="5" y="15.5" width="2.4" height="0.9" fill="#DC2626" />
          <rect x="5.75" y="14.75" width="0.9" height="2.4" fill="#DC2626" />
          <rect x="20.6" y="15.5" width="2.4" height="0.9" fill="#DC2626" />
          <rect x="21.35" y="14.75" width="0.9" height="2.4" fill="#DC2626" />
        </>
      )
    case 'GB':
      return (
        <>
          <rect width="28" height="20" fill="#1E3A8A" />
          <path d="M0 0L28 20M28 0L0 20" stroke="#FFFFFF" strokeWidth="4" />
          <path d="M0 0L28 20M28 0L0 20" stroke="#DC2626" strokeWidth="1.8" />
          <path d="M14 0V20M0 10H28" stroke="#FFFFFF" strokeWidth="6" />
          <path d="M14 0V20M0 10H28" stroke="#DC2626" strokeWidth="3.2" />
        </>
      )
    case 'GR':
      return (
        <>
          <rect width="28" height="20" fill="#1D4ED8" />
          <rect width="28" height="2.2" y="2.2" fill="#FFFFFF" />
          <rect width="28" height="2.2" y="6.6" fill="#FFFFFF" />
          <rect width="28" height="2.2" y="11" fill="#FFFFFF" />
          <rect width="28" height="2.2" y="15.4" fill="#FFFFFF" />
          <rect width="11" height="11" fill="#1D4ED8" />
          <rect x="4.5" y="0" width="2" height="11" fill="#FFFFFF" />
          <rect x="0" y="4.5" width="11" height="2" fill="#FFFFFF" />
        </>
      )

    // Iconic national flags
    case 'US':
      return (
        <>
          <rect width="28" height="20" fill="#FFFFFF" />
          <rect width="28" height="1.6" y="0" fill="#DC2626" />
          <rect width="28" height="1.6" y="3.1" fill="#DC2626" />
          <rect width="28" height="1.6" y="6.2" fill="#DC2626" />
          <rect width="28" height="1.6" y="9.3" fill="#DC2626" />
          <rect width="28" height="1.6" y="12.4" fill="#DC2626" />
          <rect width="28" height="1.6" y="15.5" fill="#DC2626" />
          <rect width="28" height="1.6" y="18.4" fill="#DC2626" />
          <rect width="12.5" height="10.9" fill="#1E3A8A" />
          <circle cx="3" cy="2.6" r="0.7" fill="#FFFFFF" />
          <circle cx="6.2" cy="2.6" r="0.7" fill="#FFFFFF" />
          <circle cx="9.4" cy="2.6" r="0.7" fill="#FFFFFF" />
          <circle cx="4.6" cy="5.4" r="0.7" fill="#FFFFFF" />
          <circle cx="7.8" cy="5.4" r="0.7" fill="#FFFFFF" />
          <circle cx="3" cy="8.2" r="0.7" fill="#FFFFFF" />
          <circle cx="6.2" cy="8.2" r="0.7" fill="#FFFFFF" />
          <circle cx="9.4" cy="8.2" r="0.7" fill="#FFFFFF" />
        </>
      )
    case 'JP':
      return (
        <>
          <rect width="28" height="20" fill="#FFFFFF" />
          <circle cx="14" cy="10" r="5.2" fill="#DC2626" />
        </>
      )
    case 'KR':
      return (
        <>
          <rect width="28" height="20" fill="#FFFFFF" />
          <circle cx="14" cy="10" r="4.6" fill="#DC2626" />
          <path d="M9.4 10a4.6 4.6 0 0 0 9.2 0a2.3 2.3 0 0 1-4.6 0a2.3 2.3 0 0 0-4.6 0z" fill="#1D4ED8" />
          <path d="M5 5l2.5-2M20.5 3l2.5 2M5 15l2.5 2M20.5 17l2.5-2" stroke="#18181B" strokeWidth="1.2" />
        </>
      )
    case 'TR':
      return (
        <>
          <rect width="28" height="20" fill="#DC2626" />
          <circle cx="11.5" cy="10" r="4.4" fill="#FFFFFF" />
          <circle cx="12.9" cy="10" r="3.5" fill="#DC2626" />
          <polygon points="17.8,7.9 18.4,9.4 20,9.5 18.8,10.5 19.2,12 17.8,11.1 16.4,12 16.8,10.5 15.6,9.5 17.2,9.4" fill="#FFFFFF" />
        </>
      )
    case 'SG':
      return (
        <>
          <rect width="28" height="10" y="0" fill="#EF4444" />
          <rect width="28" height="10" y="10" fill="#FFFFFF" />
          <circle cx="7.4" cy="5" r="3" fill="#FFFFFF" />
          <circle cx="8.5" cy="5" r="2.5" fill="#EF4444" />
          <circle cx="10.8" cy="3.6" r="0.6" fill="#FFFFFF" />
          <circle cx="12.4" cy="4.6" r="0.6" fill="#FFFFFF" />
          <circle cx="11.8" cy="6.4" r="0.6" fill="#FFFFFF" />
        </>
      )
    case 'KZ':
      return (
        <>
          <rect width="28" height="20" fill="#0EA5E9" />
          <circle cx="14.5" cy="9.2" r="3.6" fill="#FACC15" />
          <path d="M9.5 13.6c2.5 1.4 7.5 1.4 10 0" stroke="#FACC15" strokeWidth="1.4" fill="none" strokeLinecap="round" />
          <rect x="2.2" y="2" width="1.8" height="16" rx="0.5" fill="#FACC15" opacity="0.85" />
        </>
      )
    case 'CZ':
      return (
        <>
          <rect width="28" height="10" y="0" fill="#FFFFFF" />
          <rect width="28" height="10" y="10" fill="#DC2626" />
          <polygon points="0,0 13,10 0,20" fill="#1D4ED8" />
        </>
      )
    case 'AE':
      return (
        <>
          <rect width="28" height="6.67" y="0" fill="#15803D" />
          <rect width="28" height="6.67" y="6.67" fill="#FFFFFF" />
          <rect width="28" height="6.67" y="13.33" fill="#18181B" />
          <rect width="7.2" height="20" x="0" fill="#DC2626" />
        </>
      )
    case 'IL':
      return (
        <>
          <rect width="28" height="20" fill="#FFFFFF" />
          <rect width="28" height="2.6" y="2.4" fill="#1D4ED8" />
          <rect width="28" height="2.6" y="15" fill="#1D4ED8" />
          <polygon points="14,6.4 17,11.6 11,11.6" fill="none" stroke="#1D4ED8" strokeWidth="1.1" />
          <polygon points="14,13.6 17,8.4 11,8.4" fill="none" stroke="#1D4ED8" strokeWidth="1.1" />
        </>
      )
    case 'HK':
      return (
        <>
          <rect width="28" height="20" fill="#DC2626" />
          <circle cx="14" cy="7.2" r="2.1" fill="#FFFFFF" />
          <circle cx="16.7" cy="9.2" r="2.1" fill="#FFFFFF" />
          <circle cx="15.7" cy="12.3" r="2.1" fill="#FFFFFF" />
          <circle cx="12.3" cy="12.3" r="2.1" fill="#FFFFFF" />
          <circle cx="11.3" cy="9.2" r="2.1" fill="#FFFFFF" />
          <circle cx="14" cy="10" r="1.4" fill="#DC2626" />
        </>
      )
    case 'TW':
      return (
        <>
          <rect width="28" height="20" fill="#DC2626" />
          <rect width="14" height="10" fill="#1E3A8A" />
          <circle cx="7" cy="5" r="2.6" fill="#FFFFFF" />
        </>
      )
    case 'VN':
      return (
        <>
          <rect width="28" height="20" fill="#DC2626" />
          <polygon points="14,4.8 15.3,8.6 19.3,8.6 16.1,11 17.3,14.8 14,12.5 10.7,14.8 11.9,11 8.7,8.6 12.7,8.6" fill="#FACC15" />
        </>
      )
    case 'BR':
      return (
        <>
          <rect width="28" height="20" fill="#16A34A" />
          <polygon points="14,2.5 25,10 14,17.5 3,10" fill="#FACC15" />
          <circle cx="14" cy="10" r="3.7" fill="#1E3A8A" />
          <path d="M10.8 9.2c2.2-.8 4.4-.2 6.4 1.2" stroke="#FFFFFF" strokeWidth="1" fill="none" />
        </>
      )
    case 'AU':
      return (
        <>
          <rect width="28" height="20" fill="#1E3A8A" />
          <rect width="12" height="9" fill="#1E3A8A" />
          <path d="M0 0L12 9M12 0L0 9" stroke="#FFFFFF" strokeWidth="1.8" />
          <path d="M6 0V9M0 4.5H12" stroke="#FFFFFF" strokeWidth="2.8" />
          <path d="M6 0V9M0 4.5H12" stroke="#DC2626" strokeWidth="1.5" />
          <circle cx="6.2" cy="14.5" r="1.4" fill="#FFFFFF" />
          <circle cx="20.5" cy="6.5" r="1" fill="#FFFFFF" />
          <circle cx="23.5" cy="9.5" r="0.9" fill="#FFFFFF" />
          <circle cx="18.2" cy="11.5" r="1" fill="#FFFFFF" />
          <circle cx="21" cy="15.2" r="1.2" fill="#FFFFFF" />
        </>
      )
    case 'CY':
      return (
        <>
          <rect width="28" height="20" fill="#FFFFFF" />
          <path d="M9 11.5c2-2.6 6.2-3.4 10-4.2-1.2 2.4-2.8 4.5-6.2 5.4-1.5.4-3 .1-3.8-1.2z" fill="#D97706" />
          <path d="M10 14.5c2.2 1.2 5.8 1.2 8 0" stroke="#15803D" strokeWidth="1.2" fill="none" strokeLinecap="round" />
        </>
      )
    case 'ZA':
      return (
        <>
          <rect width="28" height="10" y="0" fill="#DC2626" />
          <rect width="28" height="10" y="10" fill="#1D4ED8" />
          <polygon points="0,0 13,10 0,20" fill="#18181B" />
          <path d="M0 0L12 10L0 20M12 10H28" stroke="#FFFFFF" strokeWidth="5.2" fill="none" />
          <path d="M0 0L12 10L0 20M12 10H28" stroke="#15803D" strokeWidth="3.2" fill="none" />
        </>
      )
    default:
      return null
  }
}

export const CountryFlagSVG: React.FC<{
  code: string
  size?: 'xs' | 'sm' | 'md' | 'lg'
  className?: string
}> = ({ code, size = 'md', className = '' }) => {
  const norm = (code || 'GL').toUpperCase()
  const dim =
    size === 'xs'
      ? 'w-5 h-3.5 rounded-[3px]'
      : size === 'sm'
        ? 'w-6 h-[18px] rounded-[4px]'
        : size === 'lg'
          ? 'w-11 h-8 rounded-lg'
          : 'w-8 h-[23px] rounded-[6px]'

  const paths = renderFlagPaths(norm)
  if (!paths) {
    if (norm === 'GL' || norm.length !== 2) {
      return (
        <span
          className={`inline-flex items-center justify-center bg-slate-200/80 dark:bg-[#1B2538] text-teal-600 dark:text-teal-400 ring-1 ring-black/10 dark:ring-white/15 shrink-0 ${dim} ${className}`}
        >
          <Globe className={size === 'xs' ? 'w-3 h-3' : size === 'lg' ? 'w-5 h-5' : 'w-3.5 h-3.5'} />
        </span>
      )
    }
    // Crisp fallback ISO badge for any valid 2-letter country code outside the SVG table
    return (
      <span
        className={`inline-flex items-center justify-center bg-slate-800 text-teal-300 font-mono font-bold tracking-wider ring-1 ring-white/15 shrink-0 ${
          size === 'xs' ? 'text-[8px]' : size === 'lg' ? 'text-xs' : 'text-[10px]'
        } ${dim} ${className}`}
      >
        {norm}
      </span>
    )
  }

  return (
    <span
      className={`inline-flex items-center justify-center overflow-hidden ring-1 ring-black/15 dark:ring-white/20 shadow-sm shrink-0 ${dim} ${className}`}
    >
      <svg viewBox="0 0 28 20" className="w-full h-full block" preserveAspectRatio="xMidYMid slice" aria-hidden="true">
        {paths}
      </svg>
    </span>
  )
}

export const ServerIcon: React.FC<{
  country?: string
  customIcon?: string
  size?: 'xs' | 'sm' | 'md' | 'lg'
  className?: string
}> = ({ country = 'GL', customIcon = '', size = 'md', className = '' }) => {
  const val = (customIcon || '').trim()

  if (val.startsWith('img:data:image/')) {
    const src = val.slice(4)
    const sq =
      size === 'xs'
        ? 'w-5 h-5 rounded-md'
        : size === 'sm'
          ? 'w-6 h-6 rounded-md'
          : size === 'lg'
            ? 'w-11 h-11 rounded-xl'
            : 'w-8 h-8 rounded-lg'
    return (
      <span
        className={`inline-flex items-center justify-center overflow-hidden bg-slate-100 dark:bg-[#0D131F] ring-1 ring-black/15 dark:ring-white/20 shadow-sm shrink-0 ${sq} ${className}`}
      >
        <img src={src} alt="" className="w-full h-full object-cover block" draggable={false} />
      </span>
    )
  }

  if (val.startsWith('icon:')) {
    const id = val.slice(5)
    const preset = ICON_PRESETS.find((p) => p.id === id) || ICON_PRESETS[0]
    const IconComp = preset.Icon
    const sq =
      size === 'xs'
        ? 'w-5 h-5 rounded-md'
        : size === 'sm'
          ? 'w-6 h-6 rounded-md'
          : size === 'lg'
            ? 'w-11 h-11 rounded-xl'
            : 'w-8 h-8 rounded-lg'
    const icDim =
      size === 'xs' ? 'w-3 h-3' : size === 'sm' ? 'w-3.5 h-3.5' : size === 'lg' ? 'w-5 h-5' : 'w-4 h-4'
    return (
      <span
        className={`inline-flex items-center justify-center border shrink-0 ${preset.bg} ${preset.fg} ${sq} ${className}`}
      >
        <IconComp className={icDim} />
      </span>
    )
  }

  const effectiveCode = val.startsWith('flag:') ? val.slice(5).toUpperCase() : (country || 'GL').toUpperCase()
  return <CountryFlagSVG code={effectiveCode} size={size} className={className} />
}
