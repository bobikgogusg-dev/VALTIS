import React from 'react'
import { Keyboard } from 'lucide-react'

const SHORTCUTS = [
  { keys: 'Ctrl + K', scope: 'Глобально', action: 'Открыть палитру команд (поиск локаций, настроек и действий)' },
  { keys: 'Ctrl + ,', scope: 'Глобально', action: 'Открыть или закрыть настройки (Advanced)' },
  { keys: 'Ctrl + Shift + C', scope: 'Глобально', action: 'Подключить / отключить VPN' },
  { keys: 'Ctrl + R', scope: 'Список серверов', action: 'Обновить подписки' },
  { keys: 'Ctrl + Q', scope: 'Глобально', action: 'Выход из приложения (с подтверждением при активном VPN)' },
  { keys: 'Esc', scope: 'Везде', action: 'Закрыть модал, палитру команд или контекстное меню' },
  { keys: 'Стрелка Вверх / Вниз', scope: 'Список серверов', action: 'Навигация по локациям с клавиатуры' },
  { keys: 'Enter', scope: 'Список серверов', action: 'Выбрать и подключиться к выделенной локации' },
  { keys: 'Ctrl + C', scope: 'Список серверов', action: 'Копировать VPN-ключ (URI) выделенной локации в буфер' },
]

export const ShortcutsTab: React.FC = () => {
  return (
    <div className="space-y-5 text-xs">
      <div className="pb-3 border-b border-white/[0.08]">
        <h2 className="text-sm font-semibold text-[#F8FAFC] flex items-center gap-2">
          <Keyboard className="w-4 h-4 text-[#00FFFF]" strokeWidth={1.6} />
          <span>Горячие клавиши</span>
        </h2>
        <p className="text-[#94A3B8] mt-0.5">
          Полная клавиатурная навигация по клиенту и списку локаций. Поддерживается обход элементов через Tab.
        </p>
      </div>

      <div className="vt-panel rounded-xl overflow-hidden divide-y divide-white/[0.07]">
        {SHORTCUTS.map((item) => (
          <div key={item.keys} className="px-4 py-3 flex items-center justify-between gap-4">
            <div className="min-w-0">
              <div className="text-[#EDEDED] font-medium">{item.action}</div>
              <div className="text-[10px] font-mono text-[#64748B] mt-0.5">{item.scope}</div>
            </div>
            <kbd className="shrink-0 px-2 py-1 rounded-md bg-[#0B0E13] border border-[#262626] font-mono text-[11px] text-[#00FFFF]">
              {item.keys}
            </kbd>
          </div>
        ))}
      </div>
    </div>
  )
}
