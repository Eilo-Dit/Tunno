import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import type { LanguagePreference, Locale, LocaleMeta, TranslationKey, TranslationSchema } from './types'
import { zhCN } from './locales/zh-CN'
import { enUS } from './locales/en-US'

export type { LanguagePreference, Locale, LocaleMeta, TranslationKey, TranslationSchema }
export type TranslationVars = Record<string, string | number>
export interface I18nContextValue {
  locale: Locale
  preference: LanguagePreference
  setPreference: (pref: LanguagePreference) => void
  t: (key: TranslationKey, vars?: TranslationVars) => string
}

const STORAGE_KEY = 'tunno_lang'
const TRANSLATIONS: Record<Locale, TranslationSchema> = { 'zh-CN': zhCN, 'en-US': enUS }

export const SUPPORTED_LOCALES: LocaleMeta[] = [
  { code: 'zh-CN', label: '简体中文', shortLabel: '中文' },
  { code: 'en-US', label: 'English', shortLabel: 'EN' },
]

export function detectSystemLocale(): Locale {
  if (typeof navigator === 'undefined') return 'zh-CN'
  const list = Array.isArray(navigator.languages) && navigator.languages.length > 0 ? navigator.languages : [navigator.language]
  for (const lang of list) {
    if (!lang) continue
    const lower = lang.toLowerCase()
    if (lower.startsWith('zh')) return 'zh-CN'
    if (lower.startsWith('en')) return 'en-US'
  }
  return 'en-US'
}

const isValidPref = (v: unknown): v is LanguagePreference => v === 'auto' || v === 'zh-CN' || v === 'en-US'

function readStoredPreference(): LanguagePreference {
  try {
    const saved = localStorage.getItem(STORAGE_KEY)
    if (isValidPref(saved)) return saved
  } catch { /* ignore */ }
  return 'auto'
}

const saveStorage = (v: string) => { try { localStorage.setItem(STORAGE_KEY, v) } catch { /* ignore */ } }
const postJson = (url: string, method: string, body: unknown) =>
  fetch(url, { method, credentials: 'include', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }).catch(() => {})

function lookupTranslation(schema: TranslationSchema, key: TranslationKey): string {
  let cur: unknown = schema
  for (const part of key.split('.')) {
    if (cur && typeof cur === 'object' && part in cur) cur = (cur as Record<string, unknown>)[part]
    else return key
  }
  return typeof cur === 'string' ? cur : key
}

const I18nContext = createContext<I18nContextValue | null>(null)

export const I18nProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [preference, setPreferenceState] = useState<LanguagePreference>(readStoredPreference)
  const [systemLocale, setSystemLocale] = useState<Locale>(detectSystemLocale)

  useEffect(() => {
    const onChange = () => setSystemLocale(detectSystemLocale())
    window.addEventListener('languagechange', onChange)
    return () => window.removeEventListener('languagechange', onChange)
  }, [])

  useEffect(() => {
    let active = true
    fetch('/api/settings', { credentials: 'include' })
      .then((r) => (r.ok ? r.json() : null))
      .then((data: { language?: string } | null) => {
        if (!active || !isValidPref(data?.language)) return
        setPreferenceState(data.language)
        saveStorage(data.language)
      })
      .catch(() => {})
    return () => { active = false }
  }, [])

  const locale: Locale = preference === 'auto' ? systemLocale : preference

  const setPreference = useCallback((pref: LanguagePreference) => {
    setPreferenceState(pref)
    saveStorage(pref)
    postJson('/api/settings/ui', 'PATCH', { language: pref })
  }, [])

  useEffect(() => {
    document.documentElement.lang = locale
    postJson('/api/daemon/language', 'POST', { language: locale })
  }, [locale])

  const t = useCallback((key: TranslationKey, vars?: TranslationVars): string => {
    const tpl = lookupTranslation(TRANSLATIONS[locale], key)
    if (!vars) return tpl
    return tpl.replace(/\{(\w+)\}/g, (m, name: string) =>
      Object.prototype.hasOwnProperty.call(vars, name) ? String(vars[name]) : m
    )
  }, [locale])

  const value = useMemo<I18nContextValue>(() => ({ locale, preference, setPreference, t }), [locale, preference, setPreference, t])
  return React.createElement(I18nContext.Provider, { value }, children)
}

export function useI18n(): I18nContextValue {
  const ctx = useContext(I18nContext)
  if (!ctx) throw new Error('useI18n must be used within an I18nProvider')
  return ctx
}
