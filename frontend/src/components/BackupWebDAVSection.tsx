import React, { useRef, useState } from 'react'
import { Check, CloudDownload, CloudUpload, Download, Upload } from 'lucide-react'
import {
  ExportBackupJSON,
  ImportBackupJSON,
  WebDAVSyncPull,
  WebDAVSyncPush,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import { useAppearanceStore } from '../stores/useAppearanceStore'
import { useNotificationsStore } from '../stores/useNotificationsStore'
import { useServersStore } from '../stores/useServersStore'
import { useSettingsStore } from '../stores/useSettingsStore'
import { useToastStore } from '../stores/useToastStore'
import { TactileButton } from './ui/Controls'

export const BackupWebDAVSection: React.FC = () => {
  const [davUrl, setDavUrl] = useState('')
  const [davUser, setDavUser] = useState('')
  const [davPass, setDavPass] = useState('')
  const [davFile, setDavFile] = useState('valtis-backup.json')
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState('')
  const [err, setErr] = useState('')
  const fileRef = useRef<HTMLInputElement | null>(null)
  const sync = useServersStore((s) => s.sync)
  const syncAllStores = async () => {
    await Promise.all([
      sync(),
      useSettingsStore.getState().sync(),
      useAppearanceStore.getState().sync(),
      useNotificationsStore.getState().sync(),
    ])
  }

  const handleExportLocal = async () => {
    setBusy(true)
    setErr('')
    setMsg('')
    try {
      const raw = await ExportBackupJSON()
      const blob = new Blob([raw], { type: 'application/json;charset=utf-8' })
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      const stamp = new Date().toISOString().slice(0, 10)
      a.href = url
      a.download = `valtis-${stamp}.valtis-backup`
      document.body.appendChild(a)
      a.click()
      a.remove()
      URL.revokeObjectURL(url)
      setMsg('Файл резервной копии .valtis-backup сохранен.')
    } catch (e: unknown) {
      setErr(String(e))
    } finally {
      setBusy(false)
    }
  }

  const handleImportFile = (ev: React.ChangeEvent<HTMLInputElement>) => {
    const f = ev.target.files?.[0]
    if (!f) return
    setBusy(true)
    setErr('')
    setMsg('')
    const reader = new FileReader()
    reader.onerror = () => {
      setErr('Не удалось прочитать файл резервной копии')
      setBusy(false)
      if (fileRef.current) fileRef.current.value = ''
    }
    reader.onabort = () => {
      setBusy(false)
      if (fileRef.current) fileRef.current.value = ''
    }
    reader.onload = async () => {
      try {
        const res = await ImportBackupJSON(String(reader.result || ''))
        await syncAllStores()
        setMsg(res.message)
        useToastStore.getState().push({ kind: 'success', title: 'Бэкап восстановлен', message: res.message })
      } catch (e: unknown) {
        setErr(String(e))
      } finally {
        setBusy(false)
        if (fileRef.current) fileRef.current.value = ''
      }
    }
    reader.readAsText(f)
  }

  const handleWebDAVPush = async () => {
    setBusy(true)
    setErr('')
    setMsg('')
    try {
      const out = await WebDAVSyncPush({ url: davUrl, username: davUser, password: davPass, filename: davFile })
      setMsg(out)
      useToastStore.getState().push({ kind: 'success', title: 'WebDAV Sync', message: out })
    } catch (e: unknown) {
      setErr(String(e))
    } finally {
      setBusy(false)
    }
  }

  const handleWebDAVPull = async () => {
    setBusy(true)
    setErr('')
    setMsg('')
    try {
      const res = await WebDAVSyncPull({ url: davUrl, username: davUser, password: davPass, filename: davFile })
      await syncAllStores()
      setMsg(res.message)
      useToastStore.getState().push({ kind: 'success', title: 'WebDAV Sync', message: res.message })
    } catch (e: unknown) {
      setErr(String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="rounded-lg border border-[#262626] bg-[#141414] p-4 space-y-3 text-xs">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <div className="text-[#F8FAFC] font-medium">Резервная копия (.valtis-backup) и WebDAV Sync</div>
          <div className="text-[11px] text-[#94A3B8]">
            Экспорт и синхронизация подписок, серверов, маршрутов, DNS и настроек (Яндекс Диск, Nextcloud, OwnCloud)
          </div>
        </div>
        <div className="flex items-center gap-2">
          <TactileButton
            variant="secondary"
            size="sm"
            disabled={busy}
            onClick={() => void handleExportLocal()}
            icon={<Download className="w-3.5 h-3.5 text-[#00FFFF]" />}
          >
            <span>Экспорт .valtis-backup</span>
          </TactileButton>
          <TactileButton
            variant="secondary"
            size="sm"
            disabled={busy}
            onClick={() => fileRef.current?.click()}
            icon={<Upload className="w-3.5 h-3.5 text-[#00FFAA]" />}
          >
            <span>Импорт</span>
          </TactileButton>
          <input
            ref={fileRef}
            type="file"
            accept=".valtis-backup,.json,application/json"
            className="hidden"
            onChange={handleImportFile}
          />
        </div>
      </div>

      <div className="pt-2 border-t border-[#262626] space-y-2">
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
          <input
            value={davUrl}
            onChange={(e) => setDavUrl(e.target.value)}
            placeholder="WebDAV URL (https://webdav.yandex.ru/VALTIS/)"
            aria-label="WebDAV URL"
            className="px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED]"
          />
          <input
            value={davFile}
            onChange={(e) => setDavFile(e.target.value)}
            placeholder="valtis-backup.json"
            aria-label="Имя файла WebDAV"
            className="px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] font-mono text-[#EDEDED]"
          />
          <input
            value={davUser}
            onChange={(e) => setDavUser(e.target.value)}
            placeholder="Логин WebDAV"
            aria-label="Логин WebDAV"
            className="px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] text-[#EDEDED]"
          />
          <input
            type="password"
            value={davPass}
            onChange={(e) => setDavPass(e.target.value)}
            placeholder="Пароль приложения WebDAV"
            aria-label="Пароль приложения WebDAV"
            className="px-2.5 py-1.5 rounded-md bg-[#0A0A0A] border border-[#262626] text-[#EDEDED]"
          />
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <TactileButton
            variant="accent"
            size="sm"
            loading={busy}
            disabled={!davUrl.trim()}
            onClick={() => void handleWebDAVPush()}
            icon={<CloudUpload className="w-3.5 h-3.5" />}
          >
            <span>Отправить в WebDAV</span>
          </TactileButton>
          <TactileButton
            variant="secondary"
            size="sm"
            loading={busy}
            disabled={!davUrl.trim()}
            onClick={() => void handleWebDAVPull()}
            icon={<CloudDownload className="w-3.5 h-3.5" />}
          >
            <span>Загрузить из WebDAV</span>
          </TactileButton>
        </div>
      </div>

      {msg && (
        <div className="flex items-center gap-2 px-3 py-2 rounded-lg bg-[#22C55E]/10 border border-[#22C55E]/30 text-[#4ADE80]">
          <Check className="w-4 h-4 shrink-0" />
          <span>{msg}</span>
        </div>
      )}
      {err && (
        <div className="px-3 py-2 rounded-lg bg-[#EF4444]/10 border border-[#EF4444]/30 text-[#FCA5A5]">{err}</div>
      )}
    </div>
  )
}
