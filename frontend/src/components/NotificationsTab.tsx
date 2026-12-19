import React, { useEffect, useState } from 'react'
import { Bell, Monitor, Volume2 } from 'lucide-react'
import {
  GetNotificationSettings,
  UpdateNotificationSettings,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { NotificationSettings } from '../../wailsjs/valtis-next/backend/core/models'
import { pushToast } from '../stores/useToastStore'
import { playSoundEffect, setSoundEffectsEnabled } from '../utils/sounds'
import { TactileButton, ToggleSwitch } from './ui/Controls'
import { Tooltip } from './ui/Tooltip'

export const NotificationsTab: React.FC = () => {
  const [cfg, setCfg] = useState<NotificationSettings>({
    toastInApp: true,
    windowsNative: true,
    soundEffects: false,
    trayNotifications: true,
    notifyConnect: true,
    notifyDisconnect: true,
    notifyErrors: true,
    notifySubscription: true,
    notifyDegradation: true,
  })
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    void (async () => {
      try {
        const loaded = await GetNotificationSettings()
        if (loaded) {
          setCfg(loaded)
          setSoundEffectsEnabled(loaded.soundEffects)
        }
      } catch {}
    })()
  }, [])

  const applyUpdate = async (patch: Partial<NotificationSettings>) => {
    const next: NotificationSettings = { ...cfg, ...patch, toastInApp: true }
    setCfg(next)
    setSoundEffectsEnabled(next.soundEffects)
    setSaving(true)
    try {
      const saved = await UpdateNotificationSettings(next)
      setCfg(saved)
      setSoundEffectsEnabled(saved.soundEffects)
    } catch {
      pushToast({ kind: 'error', message: 'Не удалось сохранить настройки уведомлений' })
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="space-y-6 text-xs">
      <div className="flex items-center justify-between gap-3 pb-3 border-b border-white/[0.08]">
        <div>
          <h2 className="text-sm font-semibold text-[#F8FAFC]">Уведомления и звуковые сигналы</h2>
          <p className="text-[#94A3B8] mt-0.5">
            Внутриигровые Toast-уведомления, системные уведомления Windows, трей и опциональные звуки. Анти-спам: не чаще 1 раза в 30с на тип.
          </p>
        </div>
        <TactileButton
          variant="secondary"
          size="sm"
          onClick={() => {
            pushToast({
              kind: 'info',
              title: 'Проверка уведомлений',
              message: 'Toast работает корректно (исчезнет через 4с)',
            })
            if (cfg.soundEffects) playSoundEffect('connected', true)
          }}
          icon={<Bell className="w-3.5 h-3.5 text-[#00FFFF]" strokeWidth={1.6} />}
        >
          <span>Тест Toast</span>
        </TactileButton>
      </div>

      {/* Main Channels */}
      <div className="vt-panel rounded-xl divide-y divide-white/[0.07]">
        <div className="px-4 py-3.5 flex items-center justify-between gap-4">
          <div>
            <div className="text-[#F8FAFC] font-medium">Toast (внутри приложения)</div>
            <div className="text-[11px] text-[#94A3B8] mt-0.5">
              Всегда включены для критичной обратной связи: подключение, ошибки, копирование в буфер.
            </div>
          </div>
          <Tooltip content="Toast-уведомления всегда активны для безопасности интерфейса">
            <span>
              <ToggleSwitch checked={true} disabled ariaLabel="Toast внутри приложения (всегда включен)" onChange={() => {}} />
            </span>
          </Tooltip>
        </div>

        <div className="px-4 py-3.5 flex items-center justify-between gap-4">
          <div className="flex items-start gap-2.5">
            <Monitor className="w-4 h-4 text-[#00FFFF] shrink-0 mt-0.5" strokeWidth={1.6} />
            <div>
              <div className="text-[#F8FAFC] font-medium">Уведомления Windows</div>
              <div className="text-[11px] text-[#94A3B8] mt-0.5">
                Системные уведомления в Центре уведомлений Windows при смене статуса VPN или ошибках.
              </div>
            </div>
          </div>
          <ToggleSwitch
            checked={cfg.windowsNative}
            disabled={saving}
            ariaLabel="Уведомления Windows"
            onChange={(v) => void applyUpdate({ windowsNative: v })}
          />
        </div>

        <div className="px-4 py-3.5 flex items-center justify-between gap-4">
          <div className="flex items-start gap-2.5">
            <Volume2 className="w-4 h-4 text-[#34D399] shrink-0 mt-0.5" strokeWidth={1.6} />
            <div>
              <div className="text-[#F8FAFC] font-medium">Звуковые сигналы</div>
              <div className="text-[11px] text-[#94A3B8] mt-0.5">
                Короткий встроенный WAV-сигнал при подключении, успешном соединении и ошибке (по умолчанию выкл).
              </div>
            </div>
          </div>
          <div className="flex items-center gap-2">
            <Tooltip content="Прослушать встроенный WAV-сигнал подключения">
              <button
                type="button"
                onClick={() => playSoundEffect('connected', true)}
                className="px-2 py-1 rounded-md bg-[#141414] border border-[#262626] text-[11px] font-mono text-[#94A3B8] hover:text-[#EDEDED]"
              >
                Проба
              </button>
            </Tooltip>
            <ToggleSwitch
              checked={cfg.soundEffects}
              disabled={saving}
              ariaLabel="Звуковые сигналы"
              onChange={(v) => {
                void applyUpdate({ soundEffects: v })
                if (v) playSoundEffect('connect', true)
              }}
            />
          </div>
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
            disabled={saving}
            ariaLabel="Уведомления из трея"
            onChange={(v) => void applyUpdate({ trayNotifications: v })}
          />
        </div>
      </div>

      {/* Event Filters */}
      <div className="space-y-2">
        <h3 className="text-[11px] font-semibold text-[#94A3B8] uppercase tracking-wider">События Windows-уведомлений</h3>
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
                disabled={saving || !cfg.windowsNative}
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
