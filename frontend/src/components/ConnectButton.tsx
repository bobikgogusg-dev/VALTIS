import React from 'react'
import { Tooltip } from './ui/Tooltip'

interface ConnectButtonProps {
  state: string
  busy: boolean
  hasError?: boolean
  onToggle: () => void
}

const DIAL_TICKS = Array.from({ length: 24 }, (_, i) => i * 15)

export const ConnectButton: React.FC<ConnectButtonProps> = ({ state, busy, hasError, onToggle }) => {
  const isConnected = state === 'CONNECTED'
  const isConnecting = state === 'CONNECTING' || state === 'RECONNECTING' || busy

  const dataState = isConnected ? 'connected' : isConnecting ? 'connecting' : hasError ? 'error' : 'idle'
  const accentStroke = isConnected ? '#10B981' : isConnecting ? '#06E5E5' : hasError ? '#EF4444' : '#06E5E5'

  return (
    <div className="vt-actuator-stage relative flex items-center justify-center">
      <Tooltip
        content={isConnected ? 'Отключить защищенный туннель' : isConnecting ? 'Отменить подключение' : 'Подключить выбранный VPN-сервер'}
        shortcut="Ctrl+Shift+C"
        side="bottom"
      >
        <button
          type="button"
          onClick={onToggle}
          data-state={dataState}
          aria-label={isConnected ? 'Отключить VPN' : isConnecting ? 'Отменить подключение VPN' : 'Подключить VPN'}
          aria-busy={isConnecting}
          className="vt-actuator-housing w-[128px] h-[128px] lg:w-[152px] lg:h-[152px] flex items-center justify-center"
        >
        {/* Outer SVG Precision Dial + Kinetic State Rings */}
        <svg
          className="absolute inset-0 w-full h-full pointer-events-none"
          viewBox="0 0 158 158"
          fill="none"
          aria-hidden="true"
        >
          {/* 24 precision machined bezel tick marks */}
          <g opacity={isConnected ? 0.55 : 0.3}>
            {DIAL_TICKS.map((deg) => (
              <line
                key={deg}
                x1="79"
                y1="7"
                x2="79"
                y2={deg % 90 === 0 ? '13' : '10.5'}
                stroke={isConnected ? '#10B981' : '#94A3B8'}
                strokeWidth={deg % 90 === 0 ? '1.4' : '0.9'}
                strokeLinecap="round"
                transform={`rotate(${deg} 79 79)`}
              />
            ))}
          </g>

          {/* Base circular track */}
          <circle cx="79" cy="79" r="66" stroke="rgba(255,255,255,0.06)" strokeWidth="2.5" />

          {/* Idle subtle highlight arc */}
          {!isConnected && !isConnecting && (
            <circle
              cx="79"
              cy="79"
              r="66"
              stroke={hasError ? '#EF4444' : 'rgba(6,229,229,0.42)'}
              strokeWidth="2"
              strokeLinecap="round"
              strokeDasharray="62 355"
              transform="rotate(-122 79 79)"
            />
          )}

          {/* Connecting: dual kinetic orbital sweeps */}
          {isConnecting && (
            <>
              <circle
                cx="79"
                cy="79"
                r="66"
                stroke="#06E5E5"
                strokeWidth="2.6"
                strokeLinecap="round"
                strokeDasharray="115 305"
                className="vt-orbit-spin"
              />
              <circle
                cx="79"
                cy="79"
                r="60"
                stroke="rgba(6,229,229,0.42)"
                strokeWidth="1.5"
                strokeLinecap="round"
                strokeDasharray="48 330"
                className="vt-orbit-counter"
              />
            </>
          )}

          {/* Connected: complete crisp emerald lock ring (zero infinite loop animations per V4.8) */}
          {isConnected && (
            <circle cx="79" cy="79" r="66" stroke="#10B981" strokeWidth="2.5" opacity="0.92" />
          )}
        </svg>

        {/* Inner Sculpted Tactile Cap */}
        <div
          className={`vt-actuator-cap w-[96px] h-[96px] lg:w-[114px] lg:h-[114px] flex flex-col items-center justify-center gap-1 lg:gap-1.5 ${
            isConnected
              ? 'border-[#10B981]/45'
              : isConnecting
                ? 'border-valtis-cyan/45'
                : hasError
                  ? 'border-[#EF4444]/45'
                  : ''
          }`}
        >
          {/* Handcrafted animated SVG Emblem (Power <-> Shield Check) */}
          <svg
            viewBox="0 0 36 36"
            className="w-9 h-9 transition-transform duration-150 ease-ui"
            fill="none"
            aria-hidden="true"
          >
            {isConnected ? (
              <>
                <path
                  d="M18 4.5 L28.5 8.8 V17.2 C28.5 23.8 24.1 28.9 18 31.5 C11.9 28.9 7.5 23.8 7.5 17.2 V8.8 L18 4.5 Z"
                  stroke="#10B981"
                  strokeWidth="2"
                  strokeLinejoin="round"
                  fill="rgba(16,185,129,0.12)"
                />
                <path
                  d="M13.2 18.2 L16.6 21.6 L23.2 14.8"
                  stroke="#34D399"
                  strokeWidth="2.3"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                  className="vt-check-draw"
                />
              </>
            ) : (
              <>
                <path
                  d="M12.2 10.2 A 10 10 0 1 0 23.8 10.2"
                  stroke={accentStroke}
                  strokeWidth="2.3"
                  strokeLinecap="round"
                />
                <line
                  x1="18"
                  y1="6.5"
                  x2="18"
                  y2="16.5"
                  stroke={accentStroke}
                  strokeWidth="2.3"
                  strokeLinecap="round"
                />
              </>
            )}
          </svg>

          <span
            className={`text-[10px] font-semibold tracking-[0.14em] uppercase ${
              isConnected ? 'text-[#34D399]' : isConnecting ? 'text-valtis-cyan' : 'text-[#CBD5E1]'
            }`}
          >
            {isConnected ? 'Защищено' : isConnecting ? 'Соединение' : 'Подключить'}
          </span>
        </div>
      </button>
      </Tooltip>
    </div>
  )
}
