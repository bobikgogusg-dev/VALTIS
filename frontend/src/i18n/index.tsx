import React, { createContext, useCallback, useContext, useEffect, useState } from 'react'
import enDict from './en.json'
import ruDict from './ru.json'

export type Lang = 'ru' | 'en'

const DICTS: Record<Lang, Record<string, string>> = {
  ru: ruDict,
  en: enDict,
}

interface I18nContextValue {
  lang: Lang
  setLang: (next: Lang) => void
  t: (key: string, fallback?: string) => string
}

const I18nContext = createContext<I18nContextValue>({
  lang: 'ru',
  setLang: () => {},
  t: (k, fb) => fb || k,
})

export const useI18n = () => useContext(I18nContext)

export const I18nProvider: React.FC<{ children: React.ReactNode; onBackendLangChange?: (lang: Lang) => void }> = ({
  children,
  onBackendLangChange,
}) => {
  const [lang, setLangState] = useState<Lang>(() => {
    try {
      const saved = localStorage.getItem('valtis_lang')
      if (saved === 'en' || saved === 'ru') return saved
    } catch {
      // ignore storage errors
    }
    return 'ru'
  })

  useEffect(() => {
    onBackendLangChange?.(lang)
  }, [lang, onBackendLangChange])

  const setLang = useCallback(
    (next: Lang) => {
      setLangState(next)
      try {
        localStorage.setItem('valtis_lang', next)
      } catch {
        // ignore
      }
      onBackendLangChange?.(next)
    },
    [onBackendLangChange],
  )

  const t = useCallback(
    (key: string, fallback?: string) => DICTS[lang]?.[key] || DICTS.ru[key] || fallback || key,
    [lang],
  )

  return <I18nContext.Provider value={{ lang, setLang, t }}>{children}</I18nContext.Provider>
}
