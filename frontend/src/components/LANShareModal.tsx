import React, { useEffect, useState } from 'react'
import { Copy, Eye, EyeOff, KeyRound, RefreshCw, Smartphone, Wifi, X } from 'lucide-react'
import { GetLANShareInfo, SetAllowLANSharing } from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { LANShareInfo } from '../../wailsjs/valtis-next/backend/core/models'
import { copyWithToast } from '../utils/clipboard'
import { TactileButton, ToggleSwitch } from './ui/Controls'

interface LANShareModalProps {
  open: boolean
  onClose: () => void
}

export const LANShareModal: React.FC<LANShareModalProps> = ({ open, onClose }) => {
  const [info, setInfo] = useState<LANShareInfo | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [showPass, setShowPass] = useState(false)

  const load = async () => {
    setBusy(true)
    setErr('')
    try {
      setInfo(await GetLANShareInfo())
    } catch (e: unknown) {
      setErr(String(e))
    } finally {
      setBusy(false)
    }
  }

  useEffect(() => {
    if (!open) return
    void load()
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, onClose])

  if (!open) return null

  const handleToggle = async (next: boolean) => {
    setBusy(true)
    setErr('')
    try {
      setInfo(await SetAllowLANSharing(next))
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
      <div className="w-full max-w-lg max-h-[calc(100vh-2rem)] flex flex-col rounded-xl border border-[#262626] bg-[#111318] shadow-2xl overflow-hidden">
        <div className="shrink-0 flex items-center justify-between px-4 py-3 border-b border-[#22252D]">
          <div className="flex items-center gap-2">
            <Wifi className="w-4 h-4 text-[#00FFFF]" strokeWidth={1.7} />
            <h3 className="text-sm font-semibold text-[#EDEDED]">Раздача VPN по Wi-Fi / LAN</h3>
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

        <div className="p-4 space-y-3.5 text-xs overflow-y-auto">
          <div className="flex items-center justify-between gap-3 p-3 rounded-xl bg-[#0B0E13] border border-white/[0.08]">
            <div>
              <div className="text-[#F8FAFC] font-medium">Разрешить подключения из Wi-Fi / LAN</div>
              <div className="text-[11px] text-[#94A3B8]">
                Открывает HTTP и SOCKS5 порты на 0.0.0.0 для телефона, PS5 и Smart TV
              </div>
            </div>
            <ToggleSwitch
              checked={Boolean(info?.allowLan)}
              disabled={busy}
              ariaLabel="Разрешить подключения из LAN"
              onChange={(v) => void handleToggle(v)}
            />
          </div>

          {info && (
            <div className="grid grid-cols-1 sm:grid-cols-[1fr_auto] gap-3 items-center">
              <div className="space-y-2">
                <div className="p-2.5 rounded-lg bg-[#0A0C10] border border-[#262626] space-y-1">
                  <div className="text-[10px] uppercase tracking-wider text-[#64748B]">HTTP Proxy (iPhone / Android / PS5 / TV)</div>
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-mono text-[#00FFFF] truncate">
                      {info.localIp}:{info.httpPort}
                    </span>
                    <button
                      type="button"
                      aria-label="Копировать HTTP Proxy"
                      onClick={() => void copyWithToast(`${info.localIp}:${info.httpPort}`, 'HTTP Proxy')}
                      className="p-1 rounded hover:bg-white/10 text-[#94A3B8] hover:text-white"
                    >
                      <Copy className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>

                <div className="p-2.5 rounded-lg bg-[#0A0C10] border border-[#262626] space-y-1">
                  <div className="text-[10px] uppercase tracking-wider text-[#64748B]">SOCKS5 Proxy (Telegram / Приложения)</div>
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-mono text-[#00FFAA] truncate">
                      {info.localIp}:{info.socks5Port}
                    </span>
                    <button
                      type="button"
                      aria-label="Копировать SOCKS5 Proxy"
                      onClick={() => void copyWithToast(`${info.localIp}:${info.socks5Port}`, 'SOCKS5 Proxy')}
                      className="p-1 rounded hover:bg-white/10 text-[#94A3B8] hover:text-white"
                    >
                      <Copy className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>

                {info.allLanIps && info.allLanIps.length > 1 && (
                  <div className="text-[10px] font-mono text-[#64748B]">
                    Все IP ПК: {info.allLanIps.join(', ')}
                  </div>
                )}

                {(info.username || info.password) && (
                  <div className="p-2.5 rounded-lg bg-[#0A0C10] border border-[#F59E0B]/35 space-y-1.5">
                    <div className="flex items-center justify-between gap-2">
                      <span className="inline-flex items-center gap-1 text-[10px] uppercase tracking-wider text-[#FBBF24]">
                        <KeyRound className="w-3 h-3" />
                        Авторизация прокси (обязательна для LAN)
                      </span>
                      <button
                        type="button"
                        onClick={() => setShowPass((v) => !v)}
                        className="text-[10px] text-[#94A3B8] hover:text-white inline-flex items-center gap-1"
                      >
                        {showPass ? <EyeOff className="w-3 h-3" /> : <Eye className="w-3 h-3" />}
                        <span>{showPass ? 'Скрыть' : 'Показать'}</span>
                      </button>
                    </div>
                    <div className="flex items-center justify-between gap-2 text-[11px]">
                      <span className="text-[#94A3B8]">
                        Логин: <span className="font-mono text-[#F8FAFC]">{info.username}</span>
                      </span>
                      <button
                        type="button"
                        aria-label="Копировать логин LAN прокси"
                        onClick={() => void copyWithToast(info.username || '', 'Логин прокси')}
                        className="p-1 rounded hover:bg-white/10 text-[#94A3B8] hover:text-white"
                      >
                        <Copy className="w-3 h-3" />
                      </button>
                    </div>
                    <div className="flex items-center justify-between gap-2 text-[11px]">
                      <span className="text-[#94A3B8]">
                        Пароль:{' '}
                        <span className="font-mono text-[#F8FAFC]">
                          {showPass ? info.password : '••••••••••••'}
                        </span>
                      </span>
                      <button
                        type="button"
                        aria-label="Копировать пароль LAN прокси"
                        onClick={() => void copyWithToast(info.password || '', 'Пароль прокси')}
                        className="p-1 rounded hover:bg-white/10 text-[#94A3B8] hover:text-white"
                      >
                        <Copy className="w-3 h-3" />
                      </button>
                    </div>
                  </div>
                )}
              </div>

              {info.qrDataUrl ? (
                <div className="flex flex-col items-center gap-1">
                  <div className="p-2 bg-white rounded-lg border border-[#262626]">
                    <img src={info.qrDataUrl} alt="QR Proxy" className="w-32 h-32 block" />
                  </div>
                  <span className="text-[10px] text-[#64748B]">
                    {!info.httpProxyUrl && info.socks5ProxyUrl ? 'SOCKS5 Proxy QR' : 'HTTP Proxy QR'}
                  </span>
                </div>
              ) : (
                <div className="p-2.5 rounded-lg bg-[#0A0C10] border border-white/10 text-[10px] text-[#94A3B8] max-w-[148px] text-center">
                  QR доступен в режимах с активным HTTP/SOCKS5 портом (Mixed, HTTP, SOCKS5).
                </div>
              )}
            </div>
          )}

          <div className="p-3 rounded-xl bg-[#0B0E13] border border-white/[0.06] space-y-1 text-[11px] text-[#94A3B8] leading-relaxed">
            <div className="flex items-center gap-1.5 text-[#EDEDED] font-medium">
              <Smartphone className="w-3.5 h-3.5 text-[#00FFFF]" />
              <span>Как подключить устройство к этому ПК:</span>
            </div>
            <div>1. Подключите телефон, консоль или ТВ к той же Wi-Fi сети, что и ПК.</div>
            <div>2. Включите переключатель выше и подключите VPN в VALTIS (в режиме MIXED или TUN).</div>
            <div>
              3. В настройках Wi-Fi на устройстве выберите <span className="text-[#EDEDED]">Прокси: Вручную</span> и введите хост{' '}
              <span className="font-mono text-[#00FFFF]">{info?.localIp || '192.168.x.x'}</span> и порт{' '}
              <span className="font-mono text-[#00FFFF]">{info?.httpPort || 20809}</span>.
            </div>
          </div>

          {err && (
            <div className="px-3 py-2 rounded-lg bg-[#EF4444]/10 border border-[#EF4444]/30 text-[#FCA5A5]">{err}</div>
          )}

          <div className="flex justify-end gap-2">
            <TactileButton
              variant="secondary"
              size="sm"
              loading={busy}
              onClick={() => void load()}
              icon={<RefreshCw className="w-3.5 h-3.5" />}
            >
              <span>Обновить IP</span>
            </TactileButton>
            <TactileButton variant="primary" size="sm" onClick={onClose}>
              <span>Готово</span>
            </TactileButton>
          </div>
        </div>
      </div>
    </div>
  )
}
