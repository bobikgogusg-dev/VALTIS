import React from 'react'
import { Loader2 } from 'lucide-react'

type ButtonVariant = 'primary' | 'secondary' | 'accent' | 'ghost' | 'danger'
type ButtonSize = 'xs' | 'sm' | 'md'

interface TactileButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant
  size?: ButtonSize
  loading?: boolean
  icon?: React.ReactNode
}

const VARIANT_CLASS: Record<ButtonVariant, string> = {
  primary: 'vt-btn-primary',
  secondary: 'vt-btn-secondary',
  accent: 'vt-btn-accent-soft',
  ghost: 'vt-btn-ghost',
  danger: 'vt-btn-danger',
}

const SIZE_CLASS: Record<ButtonSize, string> = {
  xs: 'px-2 py-1 text-[11px] rounded-md',
  sm: 'px-2.5 py-1.5 text-xs rounded-lg',
  md: 'px-3.5 py-2 text-xs rounded-lg',
}

export const TactileButton = React.forwardRef<HTMLButtonElement, TactileButtonProps>(
  (
    {
      variant = 'secondary',
      size = 'sm',
      loading = false,
      icon,
      children,
      className = '',
      disabled,
      type = 'button',
      ...rest
    },
    ref,
  ) => {
    return (
      <button
        ref={ref}
        type={type}
        disabled={disabled || loading}
        className={`vt-btn ${VARIANT_CLASS[variant]} ${SIZE_CLASS[size]} ${className}`}
        {...rest}
      >
        {loading ? <Loader2 className="w-3.5 h-3.5 animate-spin shrink-0" strokeWidth={1.75} /> : icon}
        {children}
      </button>
    )
  },
)
TactileButton.displayName = 'TactileButton'

interface ToggleSwitchProps {
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
  ariaLabel?: string
}

export const ToggleSwitch: React.FC<ToggleSwitchProps> = ({
  checked,
  onChange,
  disabled = false,
  ariaLabel,
}) => {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={ariaLabel}
      disabled={disabled}
      onClick={() => !disabled && onChange(!checked)}
      className={`relative inline-flex h-[22px] w-[40px] shrink-0 items-center rounded-full border transition-all duration-150 ease-ui focus-visible:outline-none ${
        disabled ? 'opacity-40 cursor-not-allowed' : 'cursor-pointer'
      } ${
        checked
          ? 'bg-valtis-cyan/25 border-valtis-cyan/70 shadow-[inset_0_1px_4px_rgba(0,0,0,0.4)]'
          : 'bg-[#0B0E13] border-white/15 shadow-[inset_0_2px_4px_rgba(0,0,0,0.65)]'
      }`}
    >
      <span
        className={`pointer-events-none block h-[16px] w-[16px] rounded-full transition-transform duration-150 ease-spring shadow-[0_1px_3px_rgba(0,0,0,0.65),inset_0_1px_0_rgba(255,255,255,0.45)] ${
          checked
            ? 'translate-x-[20px] bg-valtis-cyan'
            : 'translate-x-[2px] bg-[#94A3B8]'
        }`}
      />
    </button>
  )
}

interface RadioDotProps {
  checked: boolean
  disabled?: boolean
}

export const RadioDot: React.FC<RadioDotProps> = ({ checked, disabled }) => (
  <span
    aria-hidden="true"
    className={`mt-0.5 inline-flex h-[16px] w-[16px] shrink-0 items-center justify-center rounded-full border transition-all duration-150 ease-ui ${
      disabled ? 'opacity-40' : ''
    } ${
      checked
        ? 'border-valtis-cyan bg-valtis-cyan/15 shadow-[inset_0_1px_2px_rgba(0,0,0,0.45)]'
        : 'border-white/20 bg-[#0B0E13] shadow-[inset_0_1px_3px_rgba(0,0,0,0.6)]'
    }`}
  >
    <span
      className={`h-[7px] w-[7px] rounded-full bg-valtis-cyan transition-transform duration-150 ease-spring ${
        checked ? 'scale-100 opacity-100' : 'scale-50 opacity-0'
      }`}
    />
  </span>
)

interface SegmentOption<T extends string> {
  id: T
  label: string
  count?: number
}

interface SegmentControlProps<T extends string> {
  value: T
  options: SegmentOption<T>[]
  onChange: (value: T) => void
  size?: 'xs' | 'sm'
}

export function SegmentControl<T extends string>({
  value,
  options,
  onChange,
  size = 'xs',
}: SegmentControlProps<T>) {
  return (
    <div className="inline-flex items-center p-0.5 rounded-lg bg-[#0B0E13] border border-white/[0.08] shadow-[inset_0_1px_3px_rgba(0,0,0,0.6)]">
      {options.map((opt) => {
        const active = opt.id === value
        return (
          <button
            key={opt.id}
            type="button"
            onClick={() => onChange(opt.id)}
            className={`font-mono transition-all duration-150 ease-ui rounded-md ${
              size === 'xs' ? 'px-2 py-1 text-[10px]' : 'px-2.5 py-1 text-[11px]'
            } ${
              active
                ? 'bg-[#1E2530] text-[#F8FAFC] border border-white/15 shadow-[inset_0_1px_0_rgba(255,255,255,0.1),0_1px_2px_rgba(0,0,0,0.5)]'
                : 'text-[#64748B] hover:text-[#CBD5E1] border border-transparent'
            }`}
          >
            <span>{opt.label}</span>
            {opt.count !== undefined && opt.count > 0 ? (
              <span className="ml-1 text-[#64748B]">{opt.count}</span>
            ) : null}
          </button>
        )
      })}
    </div>
  )
}
