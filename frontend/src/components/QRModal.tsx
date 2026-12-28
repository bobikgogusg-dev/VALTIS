import React, { useEffect, useRef, useState } from 'react'
import { Camera, Check, Copy, Lock, QrCode, Upload, X } from 'lucide-react'
import {
  EncryptSubscriptionLink,
  GenerateProfileQR,
  ScanQRFromBase64Image,
  ScanQRFromScreen,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { Profile } from '../../wailsjs/valtis-next/backend/core/models'
import { useServersStore } from '../stores/useServersStore'
import { copyWithToast } from '../utils/clipboard'
import { useToastStore } from '../stores/useToastStore'
import { TactileButton } from './ui/Controls'

interface QRModalProps {
  open: boolean
  initialMode: 'scan' | 'show'
  profile?: Profile | null
  onClose: () => void
}

export const QRModal: React.FC<QRModalProps> = ({ open, initialMode, profile, onClose }) => {
  const [tab, setTab] = useState<'scan' | 'show' | 'encrypt'>(initialMode)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [okMsg, setOkMsg] = useState('')
  const [qrDataUrl, setQrDataUrl] = useState('')
  const [encInput, setEncInput] = useState('')
  const [encHwid, setEncHwid] = useState('')
  const [encResult, setEncResult] = useState('')
  const fileRef = useRef<HTMLInputElement | null>(null)
  const sync = useServersStore((s) => s.sync)

  const loadProfileQR = (target: Profile) => {
    setBusy(true)
    setErr('')
    setQrDataUrl('')
    void GenerateProfileQR(target.id || target.rawUri)
      .then((img) => setQrDataUrl(img || ''))
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)))
      .finally(() => setBusy(false))
  }

  useEffect(() => {
    if (!open) return
    setTab(initialMode)
    setErr('')
    setOkMsg('')
    setQrDataUrl('')
    setEncResult('')
    if (initialMode === 'show' && profile) {
      loadProfileQR(profile)
    }
  }, [open, initialMode, profile])

  useEffect(() => {
    if (!open) return
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  if (!open) return null

  const handleScreenScan = async () => {
    setBusy(true)
    setErr('')
    setOkMsg('')
    try {
      const res = await ScanQRFromScreen()
      await sync()
      const msg = res?.message || `Импортировано: ${res?.importedCount ?? 0}`
      setOkMsg(msg)
      useToastStore.getState().push({ kind: 'success', title: 'QR-код распознан', message: msg })
    } catch (e: unknown) {
      setErr(String(e))
    } finally {
      setBusy(false)
    }
  }

  const handleFileChange = (ev: React.ChangeEvent<HTMLInputElement>) => {
    const f = ev.target.files?.[0]
    if (!f) return
    setBusy(true)
    setErr('')
    setOkMsg('')
    const reader = new FileReader()
    reader.onload = async () => {
      try {
        const res = await ScanQRFromBase64Image(String(reader.result || ''))
        await sync()
        const msg = res?.message || `Импортировано: ${res?.importedCount ?? 0}`
        setOkMsg(msg)
        useToastStore.getState().push({ kind: 'success', title: 'QR-код из файла импортирован', message: msg })
      } catch (e: unknown) {
        setErr(String(e))
      } finally {
        setBusy(false)
        if (fileRef.current) fileRef.current.value = ''
      }
    }
    reader.onerror = () => {
      setBusy(false)
      setErr('Не удалось прочитать выбранное изображение')
    }
    reader.readAsDataURL(f)
  }

  const handleEncrypt = async () => {
    if (!encInput.trim()) return
    setBusy(true)
    setErr('')
    try {
      const out = await EncryptSubscriptionLink(encInput.trim(), encHwid.trim(), 'VALTIS Protected')
      setEncResult(out)
      const qr = await GenerateProfileQR(out)
      setQrDataUrl(qr)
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
      <div className="w-full max-w-md max-h-[calc(100vh-2rem)] flex flex-col rounded-xl border border-[#262626] bg-[#111318] shadow-2xl overflow-hidden">
        <div className="shrink-0 flex items-center justify-between px-4 py-3 border-b border-[#22252D]">
          <div className="flex items-center gap-2">
            <QrCode className="w-4 h-4 text-[#00FFFF]" strokeWidth={1.7} />
            <h3 className="text-sm font-semibold text-[#EDEDED]">
              {tab === 'show' ? 'QR-код локации' : tab === 'encrypt' ? 'Защищенная ссылка valtis://crypt' : 'Импорт по QR-коду'}
            </h3>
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

        <div className="shrink-0 flex border-b border-[#22252D] px-4 pt-2 gap-1">
          <button
            type="button"
            onClick={() => {
              setTab('scan')
              setErr('')
              setOkMsg('')
            }}
            className={`px-3 py-1.5 text-xs font-medium rounded-t-md border-b-2 transition-colors ${
              tab === 'scan' ? 'border-[#00FFFF] text-[#00FFFF]' : 'border-transparent text-[#8A8A8A] hover:text-[#EDEDED]'
            }`}
          >
            Сканировать
          </button>
          {profile && (
            <button
              type="button"
              onClick={() => {
                setTab('show')
                setErr('')
                loadProfileQR(profile)
              }}
              className={`px-3 py-1.5 text-xs font-medium rounded-t-md border-b-2 transition-colors ${
                tab === 'show' ? 'border-[#00FFFF] text-[#00FFFF]' : 'border-transparent text-[#8A8A8A] hover:text-[#EDEDED]'
              }`}
            >
              Показать QR
            </button>
          )}
          <button
            type="button"
            onClick={() => {
              setTab('encrypt')
              setErr('')
              setOkMsg('')
            }}
            className={`px-3 py-1.5 text-xs font-medium rounded-t-md border-b-2 transition-colors ${
              tab === 'encrypt' ? 'border-[#00FFFF] text-[#00FFFF]' : 'border-transparent text-[#8A8A8A] hover:text-[#EDEDED]'
            }`}
          >
            Шифрование
          </button>
        </div>

        <div className="p-4 space-y-3 overflow-y-auto flex-1">
          {tab === 'scan' && (
            <>
              <p className="text-xs text-[#94A3B8] leading-relaxed">
                Откройте QR-код подписки или ключа (VLESS, WireGuard, AmneziaWG, Clash, valtis://crypt) на экране или загрузите картинку.
              </p>
              <div className="grid grid-cols-2 gap-2.5">
                <TactileButton
                  variant="accent"
                  loading={busy}
                  onClick={() => void handleScreenScan()}
                  icon={<Camera className="w-4 h-4" strokeWidth={1.6} />}
                >
                  <span>С экрана</span>
                </TactileButton>
                <TactileButton
                  variant="secondary"
                  disabled={busy}
                  onClick={() => fileRef.current?.click()}
                  icon={<Upload className="w-4 h-4" strokeWidth={1.6} />}
                >
                  <span>Из файла</span>
                </TactileButton>
              </div>
              <input
                ref={fileRef}
                type="file"
                accept="image/png,image/jpeg"
                className="hidden"
                onChange={handleFileChange}
              />
            </>
          )}

          {tab === 'show' && profile && (
            <div className="flex flex-col items-center space-y-3">
              <div className="text-xs font-medium text-[#EDEDED] text-center truncate max-w-full">{profile.name}</div>
              {qrDataUrl ? (
                <div className="p-3 bg-white rounded-xl border border-[#262626]">
                  <img src={qrDataUrl} alt="QR-код профиля" className="w-56 h-56 block" />
                </div>
              ) : (
                <div className="w-56 h-56 rounded-xl border border-[#262626] bg-[#161922] flex items-center justify-center text-xs text-[#64748B]">
                  {busy ? 'Генерация QR...' : 'Нет данных для QR'}
                </div>
              )}
              {profile.rawUri && (
                <TactileButton
                  variant="secondary"
                  size="sm"
                  onClick={() => void copyWithToast(profile.rawUri, 'ключ профиля')}
                  icon={<Copy className="w-3.5 h-3.5" />}
                >
                  <span>Копировать ключ</span>
                </TactileButton>
              )}
            </div>
          )}

          {tab === 'encrypt' && (
            <div className="space-y-2.5">
              <p className="text-xs text-[#94A3B8]">
                Создайте зашифрованную ссылку <span className="font-mono text-[#00FFFF]">valtis://crypt/...</span> (AES-256-GCM) с опциональной привязкой к HWID устройства.
              </p>
              <input
                value={encInput}
                onChange={(e) => setEncInput(e.target.value)}
                placeholder="https://... или vless://..."
                aria-label="Исходная ссылка для шифрования"
                className="vt-input w-full px-3 py-2 text-xs font-mono"
              />
              <input
                value={encHwid}
                onChange={(e) => setEncHwid(e.target.value)}
                placeholder="HWID устройства (опционально, оставьте пустым для всех)"
                aria-label="HWID привязка"
                className="vt-input w-full px-3 py-2 text-xs font-mono"
              />
              <TactileButton
                variant="accent"
                size="sm"
                loading={busy}
                disabled={!encInput.trim()}
                onClick={() => void handleEncrypt()}
                icon={<Lock className="w-3.5 h-3.5" />}
              >
                <span>Зашифровать и создать QR</span>
              </TactileButton>
              {encResult && (
                <div className="space-y-2 pt-1">
                  <div className="p-2 rounded-lg bg-[#0A0C10] border border-[#262626] text-[11px] font-mono text-[#00FFAA] break-all max-h-24 overflow-y-auto">
                    {encResult}
                  </div>
                  {qrDataUrl && (
                    <div className="flex justify-center">
                      <div className="p-2 bg-white rounded-lg">
                        <img src={qrDataUrl} alt="Зашифрованный QR" className="w-40 h-40 block" />
                      </div>
                    </div>
                  )}
                  <TactileButton
                    variant="secondary"
                    size="sm"
                    onClick={() => void copyWithToast(encResult, 'valtis://crypt ссылку')}
                    icon={<Copy className="w-3.5 h-3.5" />}
                  >
                    <span>Копировать ссылку</span>
                  </TactileButton>
                </div>
              )}
            </div>
          )}

          {okMsg && (
            <div className="flex items-center gap-2 px-3 py-2 rounded-lg bg-[#22C55E]/10 border border-[#22C55E]/30 text-xs text-[#4ADE80]">
              <Check className="w-4 h-4 shrink-0" />
              <span>{okMsg}</span>
            </div>
          )}
          {err && (
            <div className="px-3 py-2 rounded-lg bg-[#EF4444]/10 border border-[#EF4444]/30 text-xs text-[#FCA5A5]">
              {err}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
