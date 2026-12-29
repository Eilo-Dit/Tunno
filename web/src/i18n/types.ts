import type { zhCN } from './locales/zh-CN'

export type Locale = 'zh-CN' | 'en-US'
export type LanguagePreference = 'auto' | Locale
export interface LocaleMeta { code: Locale; label: string; shortLabel: string }

type DeepString<T> = { [K in keyof T]: T[K] extends string ? string : DeepString<T[K]> }
export type TranslationSchema = DeepString<typeof zhCN>

type DotPaths<T, Prefix extends string = ''> = {
  [K in keyof T & string]: T[K] extends string
    ? `${Prefix}${K}`
    : T[K] extends Record<string, unknown>
      ? DotPaths<T[K], `${Prefix}${K}.`>
      : never
}[keyof T & string]

export type TranslationKey = DotPaths<TranslationSchema>
