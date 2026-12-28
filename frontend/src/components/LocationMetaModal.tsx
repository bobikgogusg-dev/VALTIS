import React, { useEffect, useState } from 'react'
import { Folder, Save, Tag, X } from 'lucide-react'
import type { Profile } from '../../wailsjs/valtis-next/backend/core/models'
import type { LocationOverride } from '../../wailsjs/valtis-next/backend/custom/models'
import { PRESET_LOCATION_TAGS } from '../utils/hashtags'
import { stripFlagEmojis } from './ServerIcon'

const PRESET_TAGS = PRESET_LOCATION_TAGS

interface LocationMetaModalProps {
  open: boolean
  profile: Profile | null
  current?: LocationOverride
  groups: string[]
  onSave: (profileId: string, ov: LocationOverride) => Promise<void>
  onClose: () => void
}

export const LocationMetaModal: React.FC<LocationMetaModalProps> = ({
  open,
  profile,
  current,
  groups,
  onSave,
  onClose,
}) => {
  const [customName, setCustomName] = useState('')
  const [tags, setTags] = useState<string[]>([])
  const [customTag, setCustomTag] = useState('')
  const [group, setGroup] = useState('')
  const [saving, setSaving] = useState(false)
  const [err, setErr] = useState('')

  useEffect(() => {
    if (!open || !profile) return
    setCustomName(current?.customName || '')
    setTags(current?.tags || [])
    setGroup(current?.group || '')
    setCustomTag('')
    setErr('')
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, profile, current, onClose])

  if (!open || !profile) return null

  const toggleTag = (t: string) => {
    setTags((prev) => (prev.includes(t) ? prev.filter((x) => x !== t) : [...prev, t]))
  }

  const addCustomTag = () => {
    const v = customTag.trim()
    if (!v) return
    if (!tags.includes(v)) setTags((prev) => [...prev, v])
    setCustomTag('')
  }

  const handleSave = async () => {
    if (saving) return
    setSaving(true)
    setErr('')
    try {
      await onSave(profile.id, {
        customName: customName.trim(),
        tags,
        group: group.trim(),
      })
      onClose()
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4" onClick={onClose}>
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Редактирование локации"
        className="vt-panel vt-modal-enter w-full max-w-md max-h-[calc(100vh-2rem)] flex flex-col rounded-xl overflow-hidden"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="shrink-0 px-4 py-3 border-b border-valtis-cyan/15 flex items-center justify-between bg-black/40">
          <div className="min-w-0">
            <div className="text-[10px] font-mono text-valtis-cyan uppercase">Переименование, теги и группа</div>
            <div className="text-sm font-semibold text-white truncate">{stripFlagEmojis(profile.name)}</div>
          </div>
          <button type="button" onClick={onClose} aria-label="Закрыть" className="p-1.5 rounded-lg text-slate-400 hover:text-white hover:bg-white/10">
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="p-4 space-y-3 text-xs overflow-y-auto">
          <label className="block space-y-1">
            <span className="text-slate-400">Локальное имя (сохраняется при обновлении подписки)</span>
            <input
              value={customName}
              onChange={(e) => setCustomName(e.target.value)}
              placeholder={stripFlagEmojis(profile.name)}
              className="w-full p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 text-white"
            />
          </label>

          <div className="space-y-1.5">
            <div className="flex items-center gap-1 text-slate-400">
              <Tag className="w-3.5 h-3.5 text-valtis-mint" />
              <span>Теги локации</span>
            </div>
            <div className="flex flex-wrap gap-1.5">
              {PRESET_TAGS.map((t) => (
                <button
                  key={t}
                  type="button"
                  onClick={() => toggleTag(t)}
                  className={`px-2.5 py-1 rounded-lg border font-mono text-[11px] transition-colors ${
                    tags.includes(t)
                      ? 'bg-valtis-cyan/20 border-valtis-cyan/50 text-valtis-cyan'
                      : 'bg-white/5 border-white/10 text-slate-300 hover:text-white'
                  }`}
                >
                  {t}
                </button>
              ))}
              {tags
                .filter((t) => !PRESET_TAGS.includes(t))
                .map((t) => (
                  <button
                    key={t}
                    type="button"
                    onClick={() => toggleTag(t)}
                    className="px-2.5 py-1 rounded-lg border border-valtis-mint/45 bg-valtis-mint/15 text-valtis-mint font-mono text-[11px]"
                  >
                    {t} ×
                  </button>
                ))}
            </div>
            <div className="flex gap-1.5">
              <input
                value={customTag}
                onChange={(e) => setCustomTag(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault()
                    addCustomTag()
                  }
                }}
                placeholder="Свой тег..."
                className="flex-1 p-2 rounded-xl bg-valtis-bg border border-white/10 text-white"
              />
              <button
                type="button"
                onClick={addCustomTag}
                className="px-3 py-1.5 rounded-xl bg-white/10 hover:bg-valtis-cyan/20 text-valtis-cyan font-medium"
              >
                Добавить
              </button>
            </div>
          </div>

          <label className="block space-y-1">
            <span className="flex items-center gap-1 text-slate-400">
              <Folder className="w-3.5 h-3.5 text-valtis-cyan" />
              <span>Группа (папка)</span>
            </span>
            <input
              list="valtis-groups-list"
              value={group}
              onChange={(e) => setGroup(e.target.value)}
              placeholder="Европа / Игры / Работа..."
              className="w-full p-2 rounded-xl bg-valtis-bg border border-valtis-cyan/25 text-white"
            />
            <datalist id="valtis-groups-list">
              {groups.map((g) => (
                <option key={g} value={g} />
              ))}
            </datalist>
          </label>

          {err && (
            <div className="p-2 rounded-lg bg-rose-500/10 border border-rose-500/40 font-mono text-[11px] text-rose-300">
              {err}
            </div>
          )}

          <div className="flex justify-end gap-2 pt-2">
            <button type="button" onClick={onClose} className="px-3 py-1.5 rounded-lg text-slate-400 hover:text-white">
              Отмена
            </button>
            <button
              type="button"
              disabled={saving}
              onClick={() => void handleSave()}
              className="vt-btn vt-btn-primary px-4 py-1.5 disabled:opacity-45"
            >
              <Save className="w-3.5 h-3.5" />
              <span>{saving ? 'Сохранение...' : 'Сохранить'}</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  )
}
