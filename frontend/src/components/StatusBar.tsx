import React from 'react'
import { Activity, Stethoscope, Terminal } from 'lucide-react'
import { Tooltip } from './ui/Tooltip'

function formatSpeed(bps?: number): string {
  const v = bps || 0
  if (v < 1024) return `${v} B/s`
  if (v < 1024 * 1024) return `${(v / 1024).toFixed(0)} KB/s`
  return `${(v / (1024 * 1024)).toFixed(1)} MB/s`
}

interface StatusBarProps {
  brandLabel?: string
  version?: string
  tunnelMode: string
  tunnelPort: string
  state: string
  serverName?: string
  latencyText?: string
  downBps?: number
  upBps?: number
  activeConns?: number
  onOpenConnections?: () => void
  onOpenLogs: () => void
  onOpenDiagnostics: () => void
}

export const StatusBar: React.FC<StatusBarProps> = ({
  brandLabel = 'VALTIS',
  version = '1.1',
  tunnelMode,
  tunnelPort,
  state,
  serverName,
  latencyText,
  downBps = 0,
  upBps = 0,
  activeConns = 0,
  onOpenConnections,
  onOpenLogs,
  onOpenDiagnostics,
}) => {
  const isConnected = state === 'CONNECTED'
  const isConnecting = state === 'CONNECTING' || state === 'RECONNECTING'

  return (
    <footer
      role="contentinfo"
      className="relative z-10 shrink-0 h-6 px-2.5 sm:px-3 border-t border-white/[0.08] vt-shell grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-2 text-[11px] font-mono text-[#B8C6D8] select-none"
    >
      {/* Left: Brand + Version + Active Mode + Port */}
      <div className="min-w-0 truncate">
        {brandLabel} {version} · {tunnelMode}
        {tunnelPort ? ` ${tunnelPort}` : ''}
      </div>

      {/* Center: Live Connection State + Server + Latency */}
      <div className="flex items-center justify-center gap-1.5 min-w-0">
        <span
          aria-hidden="true"
          className={`w-1.5 h-1.5 rounded-full shrink-0 ${
            isConnected
              ? 'bg-[#22C55E]'
              : isConnecting
                ? 'bg-[#00FFFF]'
                : 'border border-[#64748B] bg-transparent'
          }`}
        />
        <span className={`truncate max-w-[160px] sm:max-w-[240px] lg:max-w-[340px] tabular-nums ${isConnected ? 'text-[#EDEDED]' : 'text-[#8A8A8A]'}`}>
          {isConnected
            ? `Защищено${serverName ? ` · ${serverName}` : ''}${latencyText ? ` · ${latencyText}` : ''}`
            : isConnecting
              ? `Подключение${serverName ? ` · ${serverName}` : ''}...`
              : 'Отключено'}
        </span>
      </div>

      {/* Right: Live Traffic Pill + Quick icons to Logs and Diagnostics */}
      <div className="min-w-0 flex items-center justify-end gap-1 sm:gap-1.5">
        {isConnected && onOpenConnections && (
          <Tooltip content="Открыть монитор активных соединений и живого трафика" side="top">
            <button
              type="button"
              aria-label="Открыть монитор соединений"
              onClick={onOpenConnections}
              className="inline-flex items-center gap-1.5 px-1.5 h-5 rounded text-[10px] font-mono tabular-nums text-[#94A3B8] hover:text-[#F8FAFC] hover:bg-[#1E1E1E] transition-colors"
            >
              <Activity className="w-3 h-3 text-[#34D399]" strokeWidth={1.6} />
              <span className="text-[#34D399]">↓{formatSpeed(downBps)}</span>
              <span className="text-valtis-cyan">↑{formatSpeed(upBps)}</span>
              <span className="hidden lg:inline text-[#64748B]">({activeConns})</span>
            </button>
          </Tooltip>
        )}

        <Tooltip content="Логи ядра sing-box и probe" side="top">
          <button
            type="button"
            aria-label="Открыть логи"
            onClick={onOpenLogs}
            className="inline-flex items-center gap-1 px-1.5 h-5 rounded text-[#8A8A8A] hover:text-[#EDEDED] hover:bg-[#1E1E1E] transition-colors"
          >
            <Terminal className="w-3 h-3" strokeWidth={1.6} />
            <span className="hidden sm:inline text-[10px]">Логи</span>
          </button>
        </Tooltip>

        <Tooltip content="9-шаговая диагностика подключения" side="top">
          <button
            type="button"
            aria-label="Открыть диагностику"
            onClick={onOpenDiagnostics}
            className="inline-flex items-center gap-1 px-1.5 h-5 rounded text-[#8A8A8A] hover:text-[#00FFFF] hover:bg-[#1E1E1E] transition-colors"
          >
            <Stethoscope className="w-3 h-3" strokeWidth={1.6} />
            <span className="hidden sm:inline text-[10px]">Диагностика</span>
          </button>
        </Tooltip>
      </div>
    </footer>
  )
}
