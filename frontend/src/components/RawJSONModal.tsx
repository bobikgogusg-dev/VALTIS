import React, { useEffect, useState } from 'react'
import { Check, Code2, Copy, Eye, Save, X } from 'lucide-react'
import {
  GetProfileOutboundJSON,
  PreviewProfileFullSingBoxJSON,
  SaveProfileOutboundJSON,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { Profile } from '../../wailsjs/valtis-next/backend/core/models'
import { useServersStore } from '../stores/useServersStore'
import { useToastStore } from '../stores/useToastStore'
import { copyWithToast } from '../utils/clipboard'
import { TactileButton } from './ui/Controls'

interface RawJSONModalProps {
  open: boolean
  profile: Profile | null
  onClose: () => void
}

export const RawJSONModal: React.FC<RawJSONModalProps> = ({ open, profile, onClose }) => {
  const [tab, setTab] = useState<'outbound' | 'full'>('outbound')
  const [draft, setDraft] = useState('')
  const [fullPreview, setFullPreview] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [okMsg, setOkMsg] = useState('')
  const [loadFailed, setLoadFailed] = useState(false)
  const sync = useServersStore((s) => s.sync)

  useEffect(() => {
    if (!open || !profile) return
    setTab('outbound')
    setErr('')
    setOkMsg('')
    setLoadFailed(false)
    setBusy(true)
    void Promise.allSettled([
      GetProfileOutboundJSON(profile.id),
      PreviewProfileFullSingBoxJSON(profile.id),
    ])
      .then(([obRes, fullRes]) => {
        if (obRes.status === 'fulfilled') {
          setDraft(obRes.value || '{}')
        } else {
          setDraft('')
          setLoadFailed(true)
          setErr(obRes.reason instanceof Error ? obRes.reason.message : String(obRes.reason))
        }
        if (fullRes.status === 'fulfilled') {
          setFullPreview(fullRes.value || '{}')
        } else {
          setFullPreview(`// ${fullRes.reason instanceof Error ? fullRes.reason.message : String(fullRes.reason)}`)
        }
      })
      .finally(() => setBusy(false))
  }, [open, profile])

  useEffect(() => {
    if (!open) return
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  if (!open || !profile) return null

  const handleSave = async () => {
    setBusy(true)
    setErr('')
    setOkMsg('')
    try {
      await SaveProfileOutboundJSON(profile.id, draft)
      await sync()
      const nextFull = await PreviewProfileFullSingBoxJSON(profile.id).catch(() => fullPreview)
      setFullPreview(nextFull)
      setOkMsg('Outbound JSON проверен ядром sing-box 1.14 и сохранен.')
      useToastStore.getState().push({
        kind: 'success',
        title: 'JSON сохранен',
        message: `${profile.name} прошел проверку sing-box 1.14`,
      })
    } catch (e: unknown) {
      setErr(String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 backdrop-blur-sm p-4"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <div className="w-full max-w-2xl rounded-xl border border-[#262626] bg-[#111318] shadow-2xl overflow-hidden flex flex-col max-h-[85vh]">
        <div className="flex items-center justify-between px-4 py-3 border-b border-[#22252D] shrink-0">
          <div className="flex items-center gap-2 min-w-0">
            <Code2 className="w-4 h-4 text-[#00FFFF] shrink-0" strokeWidth={1.7} />
            <h3 className="text-sm font-semibold text-[#EDEDED] truncate">JSON редактор · {profile.name}</h3>
          </div>
          <button
            type="button"
            aria-label="Закрыть"
            onClick={onClose}
            className="p-1 rounded-md text-[#8A8A8A] hover:text-[#EDEDED] hover:bg-[#1E1E1E]"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="flex items-center justify-between border-b border-[#22252D] px-4 pt-2 shrink-0">
          <div className="flex gap-1">
            <button
              type="button"
              onClick={() => setTab('outbound')}
              className={`px-3 py-1.5 text-xs font-medium border-b-2 transition-colors ${
                tab === 'outbound' ? 'border-[#00FFFF] text-[#00FFFF]' : 'border-transparent text-[#8A8A8A] hover:text-[#EDEDED]'
              }`}
            >
              Редактор Outbound JSON
            </button>
            <button
              type="button"
              onClick={() => setTab('full')}
              className={`inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium border-b-2 transition-colors ${
                tab === 'full' ? 'border-[#00FFFF] text-[#00FFFF]' : 'border-transparent text-[#8A8A8A] hover:text-[#EDEDED]'
              }`}
            >
              <Eye className="w-3.5 h-3.5" />
              <span>Полный конфиг ядра</span>
            </button>
          </div>
          <button
            type="button"
            onClick={() => void copyWithToast(tab === 'outbound' ? draft : fullPreview, 'JSON конфиг')}
            className="inline-flex items-center gap-1 text-[11px] text-[#94A3B8] hover:text-white pb-1.5"
          >
            <Copy className="w-3.5 h-3.5" />
            <span>Копировать</span>
          </button>
        </div>

        <div className="p-4 flex-1 min-h-0 flex flex-col gap-3">
          {tab === 'outbound' ? (
            <textarea
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              spellCheck={false}
              aria-label="Редактор sing-box Outbound JSON"
              className="flex-1 min-h-[300px] w-full p-3 rounded-lg bg-[#090B0E] border border-[#262626] focus:border-[#00FFFF]/50 focus:outline-none font-mono text-[11px] text-[#E2E8F0] leading-relaxed resize-none"
            />
          ) : (
            <pre className="flex-1 min-h-[300px] overflow-auto p-3 rounded-lg bg-[#090B0E] border border-[#262626] font-mono text-[11px] text-[#94A3B8] leading-relaxed whitespace-pre">
              {fullPreview}
            </pre>
          )}

          {okMsg && (
            <div className="flex items-center gap-2 px-3 py-2 rounded-lg bg-[#22C55E]/10 border border-[#22C55E]/30 text-xs text-[#4ADE80]">
              <Check className="w-4 h-4 shrink-0" />
              <span>{okMsg}</span>
            </div>
          )}
          {err && (
            <div className="px-3 py-2 rounded-lg bg-[#EF4444]/10 border border-[#EF4444]/30 text-xs text-[#FCA5A5] font-mono break-words">
              {err}
            </div>
          )}

          <div className="flex items-center justify-between gap-2 pt-1 shrink-0">
            <span className="text-[11px] text-[#64748B]">
              Перед сохранением выполняется строгая валидация парсером sing-box 1.14
            </span>
            <div className="flex items-center gap-2">
              <TactileButton variant="secondary" size="sm" onClick={onClose}>
                <span>Закрыть</span>
              </TactileButton>
              {tab === 'outbound' && (
                <TactileButton
                  variant="accent"
                  size="sm"
                  loading={busy}
                  disabled={loadFailed || !draft.trim()}
                  onClick={() => void handleSave()}
                  icon={<Save className="w-3.5 h-3.5" />}
                >
                  <span>Проверить и сохранить</span>
                </TactileButton>
              )}
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
