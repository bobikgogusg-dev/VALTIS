import React, { createContext, useCallback, useContext, useEffect, useState } from 'react'
import {
  GetProviderState,
  LoadProviderConfigURL,
  ResetProviderConfig,
} from '../../wailsjs/valtis-next/backend/core/coreservice'
import type { ActiveState, BrandConfig } from '../../wailsjs/valtis-next/backend/provider/models'

const DEFAULT_BRAND: BrandConfig = {
  name: 'VALTIS',
  logo_url: '',
  colors: {
    primary: '#06E5E5',
    secondary: '#10B981',
    bg: '#090B0E',
    surface: '#11151B',
    text: '#F1F5F9',
  },
  show_powered_by: false,
  support_url: '',
}

function hexToRgbTriplet(hex: string, fallback: string): string {
  const clean = (hex || '').trim()
  if (!/^#[0-9a-fA-F]{6}$/.test(clean)) return fallback
  const r = parseInt(clean.slice(1, 3), 16)
  const g = parseInt(clean.slice(3, 5), 16)
  const b = parseInt(clean.slice(5, 7), 16)
  return `${r} ${g} ${b}`
}

function applyBrandCSSVars(brand: BrandConfig) {
  const root = document.documentElement
  const colors = brand.colors || DEFAULT_BRAND.colors
  root.style.setProperty('--valtis-primary', colors.primary || '#06E5E5')
  root.style.setProperty('--valtis-secondary', colors.secondary || '#10B981')
  root.style.setProperty('--valtis-bg', colors.bg || '#090B0E')
  root.style.setProperty('--valtis-surface', colors.surface || '#11151B')
  root.style.setProperty('--valtis-text', colors.text || '#F1F5F9')

  root.style.setProperty('--valtis-primary-rgb', hexToRgbTriplet(colors.primary, '6 229 229'))
  root.style.setProperty('--valtis-secondary-rgb', hexToRgbTriplet(colors.secondary || '#10B981', '16 185 129'))
  root.style.setProperty('--valtis-bg-rgb', hexToRgbTriplet(colors.bg, '9 11 14'))
  root.style.setProperty('--valtis-surface-rgb', hexToRgbTriplet(colors.surface || '#11151B', '17 21 27'))
  document.title = brand.name || 'VALTIS'
}

interface BrandingContextValue {
  providerState: ActiveState | null
  brand: BrandConfig
  loading: boolean
  error: string
  refresh: () => Promise<void>
  loadFromURL: (url: string, pinnedPubKey: string) => Promise<boolean>
  resetToVanilla: () => Promise<void>
}

const BrandingContext = createContext<BrandingContextValue>({
  providerState: null,
  brand: DEFAULT_BRAND,
  loading: false,
  error: '',
  refresh: async () => {},
  loadFromURL: async () => false,
  resetToVanilla: async () => {},
})

export const useBranding = () => useContext(BrandingContext)

export const BrandingProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [providerState, setProviderState] = useState<ActiveState | null>(null)
  const [brand, setBrand] = useState<BrandConfig>(DEFAULT_BRAND)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  const syncBrand = useCallback((st: ActiveState | null) => {
    setProviderState(st)
    const nextBrand = st?.brand?.name ? st.brand : DEFAULT_BRAND
    setBrand(nextBrand)
    applyBrandCSSVars(nextBrand)
  }, [])

  const refresh = useCallback(async () => {
    try {
      const st = await GetProviderState()
      syncBrand(st)
      setError('')
    } catch {
      applyBrandCSSVars(DEFAULT_BRAND)
    }
  }, [syncBrand])

  const loadFromURL = useCallback(
    async (url: string, pinnedPubKey: string) => {
      setLoading(true)
      setError('')
      try {
        const st = await LoadProviderConfigURL(url, pinnedPubKey)
        syncBrand(st)
        setLoading(false)
        return true
      } catch (e: unknown) {
        setError(e instanceof Error ? e.message : String(e))
        setLoading(false)
        return false
      }
    },
    [syncBrand],
  )

  const resetToVanilla = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const st = await ResetProviderConfig()
      syncBrand(st)
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setLoading(false)
    }
  }, [syncBrand])

  useEffect(() => {
    void refresh()
  }, [refresh])

  return (
    <BrandingContext.Provider value={{ providerState, brand, loading, error, refresh, loadFromURL, resetToVanilla }}>
      {children}
    </BrandingContext.Provider>
  )
}
