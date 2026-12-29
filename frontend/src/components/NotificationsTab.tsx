import React, { useEffect, useRef, useState } from 'react'
import { AlertTriangle, Bell, BellOff, Monitor, Play, RefreshCw, Trash2, Upload, Volume2 } from 'lucide-react'
import type { NotificationSettings } from '../../wailsjs/valtis-next/backend/core/models'
import { useNotificationsStore } from '../stores/useNotificationsStore'
import { pushToast } from '../stores/useToastStore'
import { playSoundEffect, type SoundKind, type SoundPreset } from '../utils/sounds'
import { TactileButton, ToggleSwitch } from './ui/Controls'
import { Tooltip } from './ui/Tooltip'

const SOUND_PRESETS: { id: SoundPreset; label: string; desc: string }[] = [
  { id: 'glass', label: 'Glass (по умолч.)', desc: 'Кристальный студийный CC0' },
  { id: 'soft', label: 'Soft', desc: 'Мягкий теплый студийный' },
  { id: 'minimal', label: 'Минимал', desc: 'Четкий короткий сигнал' },
  { id: 'tech', label: 'Tech', desc: 'Футуристичный цифровой' },
  { id: 'classic', label: 'Classic', desc: 'Чистый студийный аккорд' },
  { id: 'silent', label: 'Тихо', desc: 'Без встроенных звуков' },
]

const SOUND_EVENTS: { id: SoundKind; label: string; desc: string }[] = [
  { id: 'connect', label: 'Старт подключения', desc: 'Клик при нажатии Подключить' },
  { id: 'connected', label: 'Успешное подключение', desc: 'Туннель поднят (CONNECTED)' },
  { id: 'disconnect', label: 'Отключение VPN', desc: 'Остановка туннеля' },
  { id: 'switch', label: 'Переключение локации', desc: 'Быстрый переход на другой сервер (1 клик)' },
  { id: 'announcement', label: 'Объявление владельца ключа', desc: 'Новое важное сообщение на колокольчике' },
  { id: 'error', label: 'Ошибка / конфликт', desc: 'Сбой подключения, сети или запрет владельца' },
  { id: 'subscription', label: 'Обновление подписки', desc: 'Синхронизация локаций' },
  { id: 'degradation', label: 'Предупреждение / авто-смена', desc: 'Деградация узла или TUN' },
]

const TEMPLATE_EVENTS: { id: SoundKind; label: string; placeholder: string }[] = [
  { id: 'connect', label: 'Подключение', placeholder: 'По умолчанию: Подключено к {message}' },
  { id: 'disconnect', label: 'Отключение', placeholder: 'По умолчанию: Туннель остановлен' },
  { id: 'error', label: 'Ошибка', placeholder: 'По умолчанию: Ошибка подключения: {message}' },
  { id: 'subscription', label: 'Подписка', placeholder: 'По умолчанию: Подписка обновлена' },
]

const TOAST_POSITIONS = [
  { id: 'bottom-right', label: 'Снизу справа' },
  { id: 'top-right', label: 'Сверху справа' },
  { id: 'bottom-left', label: 'Снизу слева' },
  { id: 'top-left', label: 'Сверху слева' },
]

export const NotificationsTab: React.FC = () => {
  const cfg = useNotificationsStore((s) => s.cfg)
  const initialized = useNotificationsStore((s) => s.initialized)
  const loadError = useNotificationsStore((s) => s.loadError)
  const pendingOps = useNotificationsStore((s) => s.pendingOps)
  const syncNotifications = useNotificationsStore((s) => s.sync)
  const updateNotifications = useNotificationsStore((s) => s.update)
  const uploadSound = useNotificationsStore((s) => s.uploadSound)
  const deleteSound = useNotificationsStore((s) => s.deleteSound)

  const [uploadingEv, setUploadingEv] = useState<string | null>(null)
  const [templateDrafts, setTemplateDrafts] = useState<Record<string, string>>({})
  const [durationDraft, setDurationDraft] = useState<number>(cfg.toastDurationSec || 4)
  const [volumeDraft, setVolumeDraft] = useState<number>(typeof cfg.soundVolume === 'number' ? cfg.soundVolume : 70)
  const sliderTimerRef = useRef<number | null>(null)
  const pendingSliderPatchRef = useRef<Partial<NotificationSettings>>({})
  const fileInputRefs = useRef<Record<string, HTMLInputElement | null>>({})

  useEffect(() => {
    setDurationDraft(cfg.toastDurationSec || 4)
  }, [cfg.toastDurationSec])

  useEffect(() => {
    setVolumeDraft(typeof cfg.soundVolume === 'number' ? cfg.soundVolume : 70)
  }, [cfg.soundVolume])

  useEffect(() => {
    return () => {
      if (sliderTimerRef.current !== null) window.clearTimeout(sliderTimerRef.current)
    }
  }, [])

  const scheduleSliderPatch = (patch: Partial<NotificationSettings>) => {
    pendingSliderPatchRef.current = { ...pendingSliderPatchRef.current, ...patch }
    if (sliderTimerRef.current !== null) window.clearTimeout(sliderTimerRef.current)
    sliderTimerRef.current = window.setTimeout(() => {
      sliderTimerRef.current = null
      const merged = pendingSliderPatchRef.current
      pendingSliderPatchRef.current = {}
      void applyUpdate(merged)
    }, 220)
  }

  useEffect(() => {
    void syncNotifications()
  }, [syncNotifications])

  useEffect(() => {
    if (!initialized) return
    const cleanTpl: Record<string, string> = {}
    if (cfg.customTemplates) {
      for (const [k, v] of Object.entries(cfg.customTemplates)) {
        if (typeof v === 'string') cleanTpl[k] = v
      }
    }
    setTemplateDrafts(cleanTpl)
  }, [initialized, cfg.customTemplates])

  const applyUpdate = async (patch: Partial<NotificationSettings>): Promise<boolean> => {
    const ok = await updateNotifications(patch)
    if (!ok) {
      pushToast({ kind: 'error', message: 'Не удалось сохранить настройки уведомлений' })
    }
    return ok
  }

  const handleUploadFile = async (ev: SoundKind, file: File | null) => {
    if (!file || !initialized) return
    if (file.size > 2 * 1024 * 1024) {
      pushToast({ kind: 'error', message: 'Файл превышает лимит 2 МБ' })
      return
    }
    setUploadingEv(ev)
    try {
      const dataUrl = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader()
        reader.onload = () => resolve(String(reader.result || ''))
        reader.onerror = () => reject(new Error('Не удалось прочитать файл'))
        reader.readAsDataURL(file)
      })
      const res = await uploadSound(ev, file.name, dataUrl)
      if (!res.ok) {
        pushToast({ kind: 'error', message: res.error || 'Не удалось загрузить звук' })
        return
      }
      pushToast({ kind: 'success', message: `Загружен свой звук «${file.name}» для события ${ev}` })
      if (!cfg.doNotDisturb) playSoundEffect(ev, true)
    } catch (e: unknown) {
      pushToast({ kind: 'error', message: e instanceof Error ? e.message : String(e) })
    } finally {
      setUploadingEv(null)
    }
  }

  const handleDeleteCustomSound = async (ev: SoundKind) => {
    if (!initialized) return
    setUploadingEv(ev)
    try {
      const res = await deleteSound(ev)
      if (!res.ok) {
        pushToast({ kind: 'error', message: res.error || 'Не удалось удалить звук' })
        return
      }
      pushToast({ kind: 'info', message: 'Пользовательский звук удален, используется выбранный пресет' })
    } finally {
      setUploadingEv(null)
    }
  }

  const handleSaveTemplates = async () => {
    const ok = await applyUpdate({ customTemplates: templateDrafts })
    if (ok) {
      pushToast({ kind: 'success', message: 'Пользовательские шаблоны уведомлений сохранены' })
    }
  }

  const disabled = !initialized || pendingOps > 0

  return (
    <div className="space-y-6 text-xs">
      <div className="flex flex-wrap items-center justify-between gap-3 pb-3 border-b border-white/[0.08]">
        <div>
          <h2 className="text-sm font-semibold text-[#F8FAFC]">Уведомления и кастомные звуки</h2>
          <p className="text-[#94A3B8] mt-0.5">
            Настройка Toast, уведомлений Windows, режима «Не беспокоить», 5 студийных CC0 звуковых пакетов (включены по умолчанию) и загрузка своих аудиофайлов (.wav/.mp3/.ogg до 2 МБ).
          </p>
        </div>
        <TactileButton
          variant="secondary"
          size="sm"
          onClick={() => {
            pushToast({
              kind: 'info',
              title: 'Проверка уведомлений',
              message: `Toast работает корректно (позиция: ${cfg.toastPosition || 'bottom-right'}, ${cfg.toastDurationSec || 4}с)`,
            })
            if (cfg.soundEffects && !cfg.doNotDisturb) playSoundEffect('connected', true)
          }}
          icon={<Bell className="w-3.5 h-3.5 text-[var(--valtis-primary)]" strokeWidth={1.6} />}
        >
          <span>Тест Toast</span>
        </TactileButton>
      </div>

      {loadError && !initialized && (
        <div className="vt-panel rounded-xl p-3.5 border border-amber-500/35 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-amber-200">
            <AlertTriangle className="w-4 h-4 shrink-0" strokeWidth={1.7} />
            <span>{loadError}</span>
          </div>
          <TactileButton
            variant="secondary"
            size="xs"
            onClick={() => void syncNotifications()}
            icon={<RefreshCw className="w-3.5 h-3.5" strokeWidth={1.6} />}
          >
            <span>Повторить</span>
          </TactileButton>
        </div>
      )}

      {/* Main Channels & DND */}
      <div className="vt-panel rounded-xl divide-y divide-white/[0.07]">
        <div className="px-4 py-3.5 flex items-center justify-between gap-4">
          <div className="flex items-start gap-2.5">
            <BellOff className="w-4 h-4 text-amber-400 shrink-0 mt-0.5" strokeWidth={1.6} />
            <div>
              <div className="text-[#F8FAFC] font-medium">Режим «Не беспокоить» (DND)</div>
              <div className="text-[11px] text-[#94A3B8] mt-0.5">
                Отключает системные уведомления Windows, звуки и фоновые тосты.
              </div>
            </div>
          </div>
          <ToggleSwitch
            checked={Boolean(cfg.doNotDisturb)}
            disabled={disabled}
            ariaLabel="Режим Не беспокоить"
            onChange={(v) => void applyUpdate({ doNotDisturb: v })}
          />
        </div>

        <div className="px-4 py-3.5 flex items-center justify-between gap-4">
          <div className="flex items-start gap-2.5">
            <Monitor className="w-4 h-4 text-[var(--valtis-primary)] shrink-0 mt-0.5" strokeWidth={1.6} />
            <div>
              <div className="text-[#F8FAFC] font-medium">Уведомления Windows</div>
              <div className="text-[11px] text-[#94A3B8] mt-0.5">
                Системные уведомления в Центре уведомлений Windows (анти-спам: 1 в 30с на тип).
              </div>
            </div>
          </div>
          <ToggleSwitch
            checked={cfg.windowsNative}
            disabled={disabled}
            ariaLabel="Уведомления Windows"
            onChange={(v) => void applyUpdate({ windowsNative: v })}
          />
        </div>

        <div className="px-4 py-3.5 flex items-center justify-between gap-4">
          <div>
            <div className="text-[#F8FAFC] font-medium">Уведомления из трея (Tray)</div>
            <div className="text-[11px] text-[#94A3B8] mt-0.5">
              Показывать статус и системные уведомления при сворачивании в область уведомлений.
            </div>
          </div>
          <ToggleSwitch
            checked={cfg.trayNotifications}
            disabled={disabled}
            ariaLabel="Уведомления из трея"
            onChange={(v) => void applyUpdate({ trayNotifications: v })}
          />
        </div>

        <div className="px-4 py-3.5 grid grid-cols-1 sm:grid-cols-2 gap-4">
          <label htmlFor="toast-pos-select" className="space-y-1">
            <span className="text-[#F8FAFC] font-medium">Позиция Toast на экране</span>
            <select
              id="toast-pos-select"
              disabled={disabled}
              value={cfg.toastPosition || 'bottom-right'}
              onChange={(e) => void applyUpdate({ toastPosition: e.target.value })}
              className="w-full px-2.5 py-1.5 rounded-lg bg-[#0B0E13] border border-white/10 text-xs text-[#F8FAFC]"
            >
              {TOAST_POSITIONS.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.label}
                </option>
              ))}
            </select>
          </label>

          <div className="space-y-1">
            <div className="flex items-center justify-between">
              <label htmlFor="toast-duration-range" className="text-[#F8FAFC] font-medium">
                Длительность показа Toast
              </label>
              <span className="font-mono text-[11px] text-[var(--valtis-primary)]">{durationDraft}с</span>
            </div>
            <input
              id="toast-duration-range"
              type="range"
              min={2}
              max={10}
              step={1}
              disabled={!initialized}
              value={durationDraft}
              onChange={(e) => {
                const n = Number(e.target.value)
                setDurationDraft(n)
                scheduleSliderPatch({ toastDurationSec: n })
              }}
              className="w-full accent-[var(--valtis-primary)]"
            />
          </div>
        </div>
      </div>

      {/* Sound Engine: Presets + Volume + Custom Uploads */}
      <div className="vt-panel rounded-xl p-4 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-start gap-2.5">
            <Volume2 className="w-4 h-4 text-[#34D399] shrink-0 mt-0.5" strokeWidth={1.6} />
            <div>
              <div className="text-[#F8FAFC] font-medium">Звуковые сигналы и свои аудиофайлы</div>
              <div className="text-[11px] text-[#94A3B8] mt-0.5">
                Выберите встроенный набор звуков или загрузите собственный .wav / .mp3 / .ogg на любое событие.
              </div>
            </div>
          </div>
          <ToggleSwitch
            checked={cfg.soundEffects}
            disabled={disabled}
            ariaLabel="Звуковые сигналы"
            onChange={(v) => {
              void applyUpdate({ soundEffects: v })
              if (v && !cfg.doNotDisturb) playSoundEffect('connect', true)
            }}
          />
        </div>

        {/* 6 Presets (5 Studio CC0 packs + Silent) */}
        <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-2">
          {SOUND_PRESETS.map((p) => {
            const active = (cfg.soundPreset || 'glass') === p.id
            return (
              <button
                key={p.id}
                type="button"
                disabled={disabled}
                onClick={() => {
                  void applyUpdate({ soundPreset: p.id })
                  if (p.id !== 'silent' && !cfg.doNotDisturb) playSoundEffect('connected', true, p.id)
                }}
                className={`p-2.5 rounded-lg border text-left transition-colors ${
                  active
                    ? 'bg-[var(--valtis-primary)]/15 border-[var(--valtis-primary)]/50 text-[#F8FAFC]'
                    : 'bg-[#0B0E13] border-white/[0.08] text-[#94A3B8] hover:text-[#F8FAFC]'
                }`}
              >
                <div className="font-medium text-[11px]">{p.label}</div>
                <div className="text-[10px] text-[#64748B] mt-0.5">{p.desc}</div>
              </button>
            )
          })}
        </div>

        {/* Volume */}
        <div className="space-y-1">
          <div className="flex items-center justify-between">
            <label htmlFor="sound-volume-range" className="text-[11px] text-[#94A3B8]">
              Громкость звуков
            </label>
            <span className="font-mono text-[11px] text-[#F8FAFC]">{volumeDraft}%</span>
          </div>
          <input
            id="sound-volume-range"
            type="range"
            min={0}
            max={100}
            step={5}
            disabled={!initialized}
            value={volumeDraft}
            onChange={(e) => {
              const n = Number(e.target.value)
              setVolumeDraft(n)
              scheduleSliderPatch({ soundVolume: n })
            }}
            className="w-full accent-[var(--valtis-primary)]"
          />
        </div>

        {/* Per-event custom sound uploads */}
        <div className="divide-y divide-white/[0.06] rounded-lg border border-white/[0.07] bg-[#0B0E13]">
          {SOUND_EVENTS.map((ev) => {
            const customFile = cfg.customSounds?.[ev.id]
            const busy = uploadingEv === ev.id || !initialized
            return (
              <div key={ev.id} className="px-3 py-2.5 flex flex-wrap items-center justify-between gap-2">
                <div className="min-w-0">
                  <div className="text-[#EDEDED] font-medium flex items-center gap-2">
                    <span>{ev.label}</span>
                    {customFile && (
                      <span className="px-1.5 py-0.5 rounded bg-emerald-500/15 border border-emerald-500/30 text-[10px] font-mono text-emerald-300">
                        {customFile}
                      </span>
                    )}
                  </div>
                  <div className="text-[10px] text-[#64748B]">{ev.desc}</div>
                </div>
                <div className="flex items-center gap-1.5">
                  <Tooltip content="Прослушать звук этого события">
                    <button
                      type="button"
                      onClick={() => playSoundEffect(ev.id, true)}
                      className="inline-flex items-center gap-1 px-2 py-1 rounded bg-[#141922] hover:bg-[#1E2530] border border-white/10 text-[11px] text-[#CBD5E1]"
                    >
                      <Play className="w-3 h-3" strokeWidth={1.7} />
                      <span>Проба</span>
                    </button>
                  </Tooltip>
                  <button
                    type="button"
                    disabled={busy}
                    aria-label={`Загрузить свой аудиофайл для события ${ev.label}`}
                    onClick={() => fileInputRefs.current[ev.id]?.click()}
                    className="inline-flex items-center gap-1 px-2 py-1 rounded bg-[var(--valtis-primary)]/10 hover:bg-[var(--valtis-primary)]/20 border border-[var(--valtis-primary)]/35 text-[11px] text-[var(--valtis-primary)] disabled:opacity-45"
                  >
                    <Upload className="w-3 h-3" strokeWidth={1.7} />
                    <span>{uploadingEv === ev.id ? '...' : 'Свой файл'}</span>
                  </button>
                  <input
                    ref={(el) => {
                      fileInputRefs.current[ev.id] = el
                    }}
                    type="file"
                    accept=".wav,.mp3,.ogg,audio/wav,audio/mpeg,audio/ogg"
                    tabIndex={-1}
                    aria-hidden="true"
                    className="sr-only"
                    disabled={busy}
                    onChange={(e) => {
                      const f = e.target.files?.[0] || null
                      e.target.value = ''
                      void handleUploadFile(ev.id, f)
                    }}
                  />
                  {customFile && (
                    <Tooltip content="Удалить свой файл и вернуть пресет">
                      <button
                        type="button"
                        aria-label={`Удалить звук для ${ev.label}`}
                        disabled={busy}
                        onClick={() => void handleDeleteCustomSound(ev.id)}
                        className="p-1 rounded bg-red-500/10 hover:bg-red-500/20 border border-red-500/30 text-red-300"
                      >
                        <Trash2 className="w-3.5 h-3.5" strokeWidth={1.6} />
                      </button>
                    </Tooltip>
                  )}
                </div>
              </div>
            )
          })}
        </div>
      </div>

      {/* Custom Notification Templates */}
      <div className="vt-panel rounded-xl p-4 space-y-3">
        <div className="flex items-center justify-between gap-2">
          <div>
            <div className="text-[#F8FAFC] font-medium">Свои тексты уведомлений (опционально)</div>
            <div className="text-[11px] text-[#64748B]">
              Оставьте поле пустым для стандартного текста. Можно использовать переменную {'{message}'}.
            </div>
          </div>
          <TactileButton variant="accent" size="xs" disabled={disabled} onClick={() => void handleSaveTemplates()}>
            <span>Сохранить шаблоны</span>
          </TactileButton>
        </div>
        <div className="grid grid-cols-1 md:grid-cols-2 gap-2.5">
          {TEMPLATE_EVENTS.map((row) => (
            <label key={row.id} htmlFor={`tpl-${row.id}`} className="space-y-1">
              <span className="text-[11px] text-[#94A3B8]">{row.label}</span>
              <input
                id={`tpl-${row.id}`}
                type="text"
                disabled={!initialized}
                value={templateDrafts[row.id] || ''}
                onChange={(e) => setTemplateDrafts((prev) => ({ ...prev, [row.id]: e.target.value }))}
                placeholder={row.placeholder}
                className="w-full px-2.5 py-1.5 rounded-lg bg-[#0B0E13] border border-white/10 text-xs text-[#F8FAFC] placeholder-[#475569]"
              />
            </label>
          ))}
        </div>
      </div>

      {/* Event Filters */}
      <div className="space-y-2">
        <h3 className="text-[11px] font-semibold text-[#94A3B8] uppercase tracking-wider">События уведомлений (Toast и Windows)</h3>
        <div className="vt-panel rounded-xl divide-y divide-white/[0.07]">
          {[
            { key: 'notifyConnect' as const, label: 'Подключение установлено', desc: 'При переходе в состояние CONNECTED' },
            { key: 'notifyDisconnect' as const, label: 'Отключение туннеля', desc: 'При остановке VPN и откате прокси' },
            { key: 'notifyErrors' as const, label: 'Ошибки подключения и конфликты', desc: 'При сбое запуска или конфликте портов' },
            { key: 'notifySubscription' as const, label: 'Обновление подписки', desc: 'После успешной синхронизации локаций' },
            { key: 'notifyDegradation' as const, label: 'Деградация сервера и авто-переключение', desc: 'Если HealthMonitor переключил узел' },
          ].map((row) => (
            <div key={row.key} className="px-4 py-3 flex items-center justify-between gap-4">
              <div>
                <div className="text-[#EDEDED] font-medium">{row.label}</div>
                <div className="text-[11px] text-[#64748B]">{row.desc}</div>
              </div>
              <ToggleSwitch
                checked={cfg[row.key]}
                disabled={disabled}
                ariaLabel={row.label}
                onChange={(v) => void applyUpdate({ [row.key]: v })}
              />
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}
