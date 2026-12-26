import React, { useEffect, useMemo, useRef, useState } from 'react'
import {
  Activity,
  BookOpen,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  ClipboardPaste,
  HelpCircle,
  KeyRound,
  Network,
  Palette,
  Route,
  Search,
  Shield,
  Sparkles,
  Volume2,
  X,
} from 'lucide-react'
import { useAppearanceStore } from '../stores/useAppearanceStore'
import { pushToast } from '../stores/useToastStore'
import { TactileButton } from './ui/Controls'

interface BeginnerGuideModalProps {
  open: boolean
  onClose: () => void
  onPasteClipboard: () => Promise<void>
  onRunSmartPing: () => Promise<void>
  onOpenAdvancedTab: (tab: string) => void
}

interface TourStep {
  id: string
  title: string
  subtitle: string
  body: string
  tip: string
  actionLabel?: string
  actionId?: 'paste' | 'ping' | 'routing' | 'security' | 'notifications' | 'custom'
}

const TOUR_STEPS: TourStep[] = [
  {
    id: 'step-1',
    title: 'Шаг 1 из 6 · Добавьте ключ или подписку',
    subtitle: 'Скопируйте ссылку подписки (https://...) или VPN-ключ в буфер обмена',
    body: 'Нажмите зеленую кнопку «Из буфера» на главном экране или «+ Ключ» справа. VALTIS сам распознает ссылку подписки, Happ/V2RayTun/Hiddify-ссылку, QR-код или список ключей.',
    tip: 'Совет: можно добавить сразу несколько разных подписок. При добавлении 2-го ключа настройки 1-го ключа полностью сохраняются и не сбрасываются.',
    actionLabel: 'Вставить ключ из буфера сейчас',
    actionId: 'paste',
  },
  {
    id: 'step-2',
    title: 'Шаг 2 из 6 · Проверьте пинг (Умный режим)',
    subtitle: 'Нажмите «Пинг» для точного замера или «Доступность» для быстрой проверки',
    body: 'По умолчанию включен режим Топ #1 «Умный авто»: он прогоняет реальный запрос через сам VPN-туннель (сначала URL владельца ключа, потом Cloudflare 204, а при его блокировке честно переходит на Google 204).',
    tip: 'Кнопка «Доступность» проверяет большой список из 50-100 локаций в 2-3 раза быстрее, когда нужно просто понять, какие узлы живы.',
    actionLabel: 'Запустить умный пинг сейчас',
    actionId: 'ping',
  },
  {
    id: 'step-3',
    title: 'Шаг 3 из 6 · Подключитесь к VPN',
    subtitle: 'Выберите «Автовыбор» или любую страну и нажмите круглую кнопку «ПОДКЛЮЧИТЬ»',
    body: '«Автовыбор» сам найдет самый быстрый и стабильный сервер. В режиме TUN весь трафик компьютера (игры, браузеры, приложения) идет через туннель, а в режиме System Proxy работают браузеры без прав администратора.',
    tip: 'Если на ПК запущен другой VPN (например, Happ), закройте его перед подключением, чтобы не было конфликта сетевых адаптеров.',
  },
  {
    id: 'step-4',
    title: 'Шаг 4 из 6 · Как понимать статусы пинга',
    subtitle: 'Честные статусы без фейковых чисел',
    body: 'Зеленые миллисекунды (например, 65ms) означают быстрый рабочий туннель. «TCP ОК (пинг н/д)» значит, что локация ЖИВАЯ и подключается, просто тестовый сайт не ответил. «Таймаут замера» НЕ значит, что сервер сломан (часто бывает при уже включенном VPN). «Не работает» значит, что сервер реально отказал.',
    tip: 'Нажмите на значок (i) рядом с пингом или на саму задержку, чтобы увидеть полные детали проверки и причину скачков пинга.',
  },
  {
    id: 'step-5',
    title: 'Шаг 5 из 6 · Раздельные настройки для разных ключей',
    subtitle: 'Каждый ключ живет в своей изолированной ячейке',
    body: 'Откройте «Настройки» и выберите нужную подписку в верхней панели. Вы можете задать отдельный режим пинга, маршруты, DNS, туннель и защиту ТСПУ для 1-го ключа и другие параметры для 2-го. Если владелец ключа заблокировал раздел, VALTIS честно покажет причину и даст переключиться на другой ключ.',
    tip: 'Все настройки шифруются локально через Windows DPAPI и сохраняются при обновлении программы.',
    actionLabel: 'Открыть Защиту ТСПУ 16 КБ',
    actionId: 'security',
  },
  {
    id: 'step-6',
    title: 'Шаг 6 из 6 · Российские банки, звуки и внешний вид',
    subtitle: 'Настройте VALTIS под себя за 1 минуту',
    body: 'Чтобы банки, Госуслуги и локальные сайты открывались без отключения VPN, включите профиль маршрутизации «RU Direct» или «Smart». В разделе «Уведомления» можно загрузить свои звуки (.wav/.mp3/.ogg), а в «Кастомизации» сменить цвет акцента и плотность списка.',
    tip: 'В любой момент вы можете нажать Ctrl+K, чтобы быстро найти любую локацию или настройку.',
    actionLabel: 'Открыть Маршруты (РФ-банки)',
    actionId: 'routing',
  },
]

interface FaqItem {
  id: string
  q: string
  a: string
  tags: string[]
  actionLabel?: string
  actionId?: 'paste' | 'ping' | 'routing' | 'security' | 'notifications' | 'custom' | 'tunnel'
}

const FAQ_ITEMS: FaqItem[] = [
  {
    id: 'faq-timeout',
    q: 'Почему при тесте пинга появляется «Таймаут замера»?',
    a: 'Таймаут замера означает, что тестовый адрес не успел ответить за отведенное время. Это НЕ значит, что локация не работает: чаще всего такое бывает при уже включенном другом VPN или временной фильтрации Cloudflare. Попробуйте режим «Умный авто» (Топ #1) или «Доступность», либо просто подключитесь к узлу.',
    tags: ['пинг', 'таймаут', 'не работает', 'ping'],
    actionLabel: 'Запустить Умный пинг',
    actionId: 'ping',
  },
  {
    id: 'faq-banks',
    q: 'Как открывать российские банки и Госуслуги, не выключая VPN?',
    a: 'Перейдите в Настройки -> Маршруты и включите режим «RU Direct» или «Smart». Тогда российские сайты и банки пойдут напрямую мимо VPN, а зарубежные сервисы через туннель.',
    tags: ['банки', 'рф', 'госуслуги', 'маршруты', 'smart'],
    actionLabel: 'Открыть Маршруты',
    actionId: 'routing',
  },
  {
    id: 'faq-two-keys',
    q: 'Что будет, если добавить 2-й ключ? Настройки 1-го сбросятся?',
    a: 'Нет. Каждый ключ (подписка) хранит свои настройки (пинг, маршруты, DNS, туннель, ТСПУ, иконки и порядок) изолированно. Вверху экрана «Настройки» есть переключатель подписок, где можно настроить каждый ключ отдельно.',
    tags: ['два ключа', 'подписка', 'настройки', 'сброс'],
    actionLabel: 'Открыть Настройки',
    actionId: 'security',
  },
  {
    id: 'faq-tun-vs-proxy',
    q: 'В чем разница между TUN и System Proxy?',
    a: 'TUN создает виртуальный сетевой адаптер (valtis-tun0) и шифрует весь трафик ПК, включая игры, Discord, Telegram и CLI-утилиты. System Proxy перенаправляет только браузеры и программы, уважающие системный прокси Windows, но не требует службы.',
    tags: ['tun', 'proxy', 'игры', 'туннель'],
    actionLabel: 'Настройки туннеля',
    actionId: 'tunnel',
  },
  {
    id: 'faq-tspu',
    q: 'Что такое защита ТСПУ 16 КБ и когда ее включать?',
    a: 'На мобильной связи (LTE) и части провайдеров фильтры могут обрывать длинные потоки после первых 16 КБ. Встроенный щит ТСПУ (фрагментация ClientHello + XHTTP padding + адаптивные передачи VALTIS-Aegis) автоматически обходит такие обрывы.',
    tags: ['тспу', '16 кб', 'lte', 'обрыв', 'ркн'],
    actionLabel: 'Открыть Защиту ТСПУ',
    actionId: 'security',
  },
  {
    id: 'faq-sounds',
    q: 'Как поставить свои звуки уведомлений и поменять цвет интерфейса?',
    a: 'В Настройки -> Уведомления выберите один из 5 звуковых пресетов или загрузите свой файл .wav/.mp3/.ogg (до 2 МБ) на каждое событие. В Настройки -> Кастомизация можно сменить акцентный цвет, плотность списка и включить/выключить виджеты главного экрана.',
    tags: ['звук', 'тема', 'цвет', 'кастомизация', 'уведомления'],
    actionLabel: 'Открыть Уведомления и звуки',
    actionId: 'notifications',
  },
  {
    id: 'faq-hide-ip',
    q: 'Почему написано «IP скрыт владельцем ключа»?',
    a: 'Администратор вашей подписки включил политику скрытия IP-адресов серверов, чтобы защитить инфраструктуру от утечек и блокировок. Вы по-прежнему можете спокойно подключаться и проверять пинг через туннель, просто сырой IP не отображается в интерфейсе.',
    tags: ['ip', 'скрыт', 'замок', 'владелец'],
  },
  {
    id: 'faq-smartscreen',
    q: 'Почему Windows SmartScreen показывает предупреждение при первом запуске установщика?',
    a: 'VALTIS это независимый открытый проект с исходным кодом на GitHub и публикацией контрольных сумм SHA256SUMS.txt. Пока у проекта нет дорогого коммерческого EV-сертификата, Windows может показать синее окно SmartScreen. Проверьте хэш файла по SHA256SUMS.txt в релизе GitHub, затем нажмите «Подробнее -> Выполнить в любом случае».',
    tags: ['антивирус', 'smartscreen', 'установщик', 'windows'],
  },
]

export const BeginnerGuideModal: React.FC<BeginnerGuideModalProps> = ({
  open,
  onClose,
  onPasteClipboard,
  onRunSmartPing,
  onOpenAdvancedTab,
}) => {
  const [tab, setTab] = useState<'tour' | 'faq'>('tour')
  const [stepIdx, setStepIdx] = useState(0)
  const [query, setQuery] = useState('')
  const dialogRef = useRef<HTMLDivElement | null>(null)
  const updateAppearance = useAppearanceStore((s) => s.update)

  useEffect(() => {
    if (!open) return
    const prev = document.activeElement as HTMLElement | null
    dialogRef.current?.focus()
    return () => {
      prev?.focus?.()
    }
  }, [open])

  const filteredFaq = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return FAQ_ITEMS
    return FAQ_ITEMS.filter(
      (item) =>
        item.q.toLowerCase().includes(q) ||
        item.a.toLowerCase().includes(q) ||
        item.tags.some((t) => t.toLowerCase().includes(q)),
    )
  }, [query])

  if (!open) return null

  const step = TOUR_STEPS[stepIdx] || TOUR_STEPS[0]

  const runAction = async (actionId?: string) => {
    if (!actionId) return
    switch (actionId) {
      case 'paste':
        onClose()
        await onPasteClipboard()
        break
      case 'ping':
        onClose()
        await onRunSmartPing()
        break
      case 'routing':
      case 'security':
      case 'notifications':
      case 'custom':
      case 'tunnel':
        onClose()
        onOpenAdvancedTab(actionId)
        break
    }
  }

  const finishTour = async () => {
    await updateAppearance({ beginnerTourCompleted: true })
    pushToast({ kind: 'success', message: 'Тур завершен! Вы всегда можете открыть «Я новичок» в верхней панели.' })
    onClose()
  }

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Гид для новичков и ответы на вопросы"
      className="fixed inset-0 z-[90] flex items-center justify-center bg-black/75 backdrop-blur-[2px] p-4"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <div
        ref={dialogRef}
        tabIndex={-1}
        className="w-full max-w-[680px] max-h-[86vh] flex flex-col rounded-2xl bg-[#0F131A] border border-white/[0.12] shadow-[0_24px_80px_rgba(0,0,0,0.85)] overflow-hidden focus:outline-none"
      >
        {/* Header */}
        <div className="px-5 py-4 border-b border-white/[0.08] flex items-center justify-between gap-3 bg-[#131822]">
          <div className="flex items-center gap-2.5">
            <div className="w-8 h-8 rounded-lg bg-[var(--valtis-primary)]/15 border border-[var(--valtis-primary)]/40 flex items-center justify-center">
              <HelpCircle className="w-4 h-4 text-[var(--valtis-primary)]" strokeWidth={1.8} />
            </div>
            <div>
              <h2 className="text-sm font-semibold text-[#F8FAFC]">Гид VALTIS · Помощь новичку</h2>
              <p className="text-[11px] text-[#94A3B8]">Пошаговый старт за 1 минуту и быстрые ответы на частые вопросы</p>
            </div>
          </div>

          <button
            type="button"
            aria-label="Закрыть гид"
            onClick={onClose}
            className="p-1.5 rounded-lg text-[#94A3B8] hover:text-[#F8FAFC] hover:bg-white/[0.08] transition-colors"
          >
            <X className="w-4 h-4" strokeWidth={1.7} />
          </button>
        </div>

        {/* Tab switcher */}
        <div className="px-5 pt-3 flex items-center gap-2 border-b border-white/[0.06] pb-3 bg-[#0D1117]">
          <button
            type="button"
            onClick={() => setTab('tour')}
            className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border transition-colors ${
              tab === 'tour'
                ? 'bg-[var(--valtis-primary)]/15 border-[var(--valtis-primary)]/50 text-[#F8FAFC]'
                : 'bg-[#141922] border-white/[0.08] text-[#94A3B8] hover:text-[#F8FAFC]'
            }`}
          >
            <Sparkles className="w-3.5 h-3.5" strokeWidth={1.7} />
            <span>Пошаговый тур (6 шагов)</span>
          </button>
          <button
            type="button"
            onClick={() => setTab('faq')}
            className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium border transition-colors ${
              tab === 'faq'
                ? 'bg-[var(--valtis-primary)]/15 border-[var(--valtis-primary)]/50 text-[#F8FAFC]'
                : 'bg-[#141922] border-white/[0.08] text-[#94A3B8] hover:text-[#F8FAFC]'
            }`}
          >
            <BookOpen className="w-3.5 h-3.5" strokeWidth={1.7} />
            <span>Частые вопросы (FAQ)</span>
          </button>
        </div>

        {/* Body */}
        <div className="flex-1 overflow-y-auto p-5">
          {tab === 'tour' ? (
            <div className="space-y-4">
              {/* Step indicators */}
              <div className="flex items-center gap-1.5">
                {TOUR_STEPS.map((st, idx) => (
                  <button
                    key={st.id}
                    type="button"
                    aria-label={`Перейти к шагу ${idx + 1}`}
                    onClick={() => setStepIdx(idx)}
                    className={`h-1.5 flex-1 rounded-full transition-all ${
                      idx === stepIdx
                        ? 'bg-[var(--valtis-primary)]'
                        : idx < stepIdx
                          ? 'bg-emerald-500/60'
                          : 'bg-white/10 hover:bg-white/20'
                    }`}
                  />
                ))}
              </div>

              <div className="vt-panel rounded-xl p-5 space-y-3 border border-white/[0.09]">
                <div className="flex items-center gap-2 text-xs font-mono text-[var(--valtis-primary)]">
                  {stepIdx === 0 && <ClipboardPaste className="w-4 h-4" strokeWidth={1.7} />}
                  {stepIdx === 1 && <Activity className="w-4 h-4" strokeWidth={1.7} />}
                  {stepIdx === 2 && <Network className="w-4 h-4" strokeWidth={1.7} />}
                  {stepIdx === 3 && <CheckCircle2 className="w-4 h-4" strokeWidth={1.7} />}
                  {stepIdx === 4 && <KeyRound className="w-4 h-4" strokeWidth={1.7} />}
                  {stepIdx === 5 && <Route className="w-4 h-4" strokeWidth={1.7} />}
                  <span>{step.title}</span>
                </div>

                <h3 className="text-base font-semibold text-[#F8FAFC]">{step.subtitle}</h3>
                <p className="text-xs leading-relaxed text-[#CBD5E1]">{step.body}</p>

                <div className="p-3 rounded-lg bg-[#0B0E13] border border-white/[0.07] text-[11px] text-[#94A3B8]">
                  {step.tip}
                </div>

                {step.actionLabel && step.actionId && (
                  <div className="pt-1">
                    <TactileButton
                      variant="accent"
                      size="sm"
                      onClick={() => void runAction(step.actionId)}
                    >
                      <span>{step.actionLabel}</span>
                    </TactileButton>
                  </div>
                )}
              </div>

              {/* Quick jump pills */}
              <div className="grid grid-cols-2 sm:grid-cols-3 gap-2 pt-1">
                <button
                  type="button"
                  onClick={() => void runAction('security')}
                  className="p-2.5 rounded-lg bg-[#141922] hover:bg-[#1B2230] border border-white/[0.07] text-left text-[11px] text-[#CBD5E1] flex items-center gap-2"
                >
                  <Shield className="w-3.5 h-3.5 text-[var(--valtis-primary)] shrink-0" strokeWidth={1.6} />
                  <span>Защита ТСПУ 16 КБ</span>
                </button>
                <button
                  type="button"
                  onClick={() => void runAction('notifications')}
                  className="p-2.5 rounded-lg bg-[#141922] hover:bg-[#1B2230] border border-white/[0.07] text-left text-[11px] text-[#CBD5E1] flex items-center gap-2"
                >
                  <Volume2 className="w-3.5 h-3.5 text-emerald-400 shrink-0" strokeWidth={1.6} />
                  <span>Свои звуки</span>
                </button>
                <button
                  type="button"
                  onClick={() => void runAction('custom')}
                  className="p-2.5 rounded-lg bg-[#141922] hover:bg-[#1B2230] border border-white/[0.07] text-left text-[11px] text-[#CBD5E1] flex items-center gap-2"
                >
                  <Palette className="w-3.5 h-3.5 text-violet-400 shrink-0" strokeWidth={1.6} />
                  <span>Цвет и вид UI</span>
                </button>
              </div>
            </div>
          ) : (
            <div className="space-y-3">
              <div className="relative">
                <Search className="w-3.5 h-3.5 text-[#64748B] absolute left-3 top-1/2 -translate-y-1/2" strokeWidth={1.7} />
                <input
                  type="text"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder="Поиск по вопросам (например: таймаут, банки, 2 ключа, звук, TUN)..."
                  className="w-full pl-9 pr-3 py-2 rounded-lg bg-[#0B0E13] border border-white/10 text-xs text-[#F8FAFC] placeholder-[#64748B]"
                />
              </div>

              {filteredFaq.length === 0 ? (
                <div className="py-8 text-center text-xs text-[#64748B]">
                  Ничего не найдено по запросу «{query}». Попробуйте другие слова.
                </div>
              ) : (
                <div className="space-y-2.5">
                  {filteredFaq.map((item) => (
                    <div key={item.id} className="vt-panel rounded-xl p-3.5 space-y-2 border border-white/[0.08]">
                      <div className="text-xs font-semibold text-[#F8FAFC]">{item.q}</div>
                      <div className="text-[11px] leading-relaxed text-[#CBD5E1]">{item.a}</div>
                      {item.actionLabel && item.actionId && (
                        <div>
                          <button
                            type="button"
                            onClick={() => void runAction(item.actionId)}
                            className="px-2.5 py-1 rounded-md bg-[var(--valtis-primary)]/10 hover:bg-[var(--valtis-primary)]/20 border border-[var(--valtis-primary)]/35 text-[11px] font-medium text-[var(--valtis-primary)] transition-colors"
                          >
                            {item.actionLabel}
                          </button>
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="px-5 py-3 border-t border-white/[0.08] bg-[#131822] flex items-center justify-between gap-2">
          {tab === 'tour' ? (
            <>
              <TactileButton
                variant="secondary"
                size="xs"
                disabled={stepIdx === 0}
                onClick={() => setStepIdx((i) => Math.max(0, i - 1))}
                icon={<ChevronLeft className="w-3.5 h-3.5" strokeWidth={1.6} />}
              >
                <span>Назад</span>
              </TactileButton>
              <span className="text-[11px] font-mono text-[#64748B]">
                {stepIdx + 1} / {TOUR_STEPS.length}
              </span>
              {stepIdx < TOUR_STEPS.length - 1 ? (
                <TactileButton
                  variant="accent"
                  size="xs"
                  onClick={() => setStepIdx((i) => Math.min(TOUR_STEPS.length - 1, i + 1))}
                >
                  <span>Далее</span>
                  <ChevronRight className="w-3.5 h-3.5" strokeWidth={1.6} />
                </TactileButton>
              ) : (
                <TactileButton variant="accent" size="xs" onClick={() => void finishTour()}>
                  <CheckCircle2 className="w-3.5 h-3.5" strokeWidth={1.7} />
                  <span>Завершить тур</span>
                </TactileButton>
              )}
            </>
          ) : (
            <div className="w-full flex items-center justify-between">
              <span className="text-[11px] text-[#64748B]">Подсказка: нажмите Ctrl+K для быстрого поиска по всему приложению</span>
              <TactileButton variant="secondary" size="xs" onClick={onClose}>
                <span>Закрыть</span>
              </TactileButton>
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
