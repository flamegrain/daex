/**
 * Extensible Multi-Language Pack Registry for daeX.
 *
 * Adding a new language pack requires only 2 steps:
 *   1. Scaffold a new locale file:
 *        node frontend/scripts/i18n-scaffold.mjs <locale-code>
 *      and translate `frontend/src/locales/<locale-code>.ts`.
 *   2. Register a LocaleMeta entry in `LOCALE_REGISTRY` below.
 *
 * All UI selectors (sidebar popover, Settings page, Command Palette),
 * browser language auto-detection, fallback chains, HTML lang/dir attributes,
 * and `check-i18n.mjs` CI validation automatically pick up registered locales.
 */

export type LangType = 'zh-CN' | 'zh-TW' | 'en-US' | 'ja-JP' | 'ko-KR' | 'ru-RU'

export interface LocaleMeta {
  code: LangType
  nativeName: string
  englishName: string
  shortLabel: string
  flag: string
  dir: 'ltr' | 'rtl'
  docTitle: string
  aliases: string[]
  fallback: LangType
  loader: () => Promise<{ default: Record<string, string> }>
}

export const DEFAULT_LOCALE: LangType = 'zh-CN'

export const LOCALE_REGISTRY: readonly LocaleMeta[] = [
  {
    code: 'zh-CN',
    nativeName: '简体中文',
    englishName: 'Simplified Chinese',
    shortLabel: '简',
    flag: '🇨🇳',
    dir: 'ltr',
    docTitle: 'daeX 控制台',
    aliases: ['zh', 'zh-cn', 'zh-hans', 'zh-sg'],
    fallback: 'en-US',
    loader: () => import('./zh-CN')
  },
  {
    code: 'zh-TW',
    nativeName: '繁體中文',
    englishName: 'Traditional Chinese',
    shortLabel: '繁',
    flag: '🇹🇼',
    dir: 'ltr',
    docTitle: 'daeX 控制台',
    aliases: ['zh-tw', 'zh-hk', 'zh-mo', 'zh-hant'],
    fallback: 'zh-CN',
    loader: () => import('./zh-TW')
  },
  {
    code: 'en-US',
    nativeName: 'English',
    englishName: 'English',
    shortLabel: 'EN',
    flag: '🇺🇸',
    dir: 'ltr',
    docTitle: 'daeX Console',
    aliases: ['en', 'en-us', 'en-gb', 'en-au', 'en-ca'],
    fallback: 'zh-CN',
    loader: () => import('./en-US')
  },
  {
    code: 'ja-JP',
    nativeName: '日本語',
    englishName: 'Japanese',
    shortLabel: 'JA',
    flag: '🇯🇵',
    dir: 'ltr',
    docTitle: 'daeX コンソール',
    aliases: ['ja', 'jp', 'ja-jp'],
    fallback: 'en-US',
    loader: () => import('./ja-JP')
  },
  {
    code: 'ko-KR',
    nativeName: '한국어',
    englishName: 'Korean',
    shortLabel: 'KO',
    flag: '🇰🇷',
    dir: 'ltr',
    docTitle: 'daeX 콘솔',
    aliases: ['ko', 'kr', 'ko-kr'],
    fallback: 'en-US',
    loader: () => import('./ko-KR')
  },
  {
    code: 'ru-RU',
    nativeName: 'Русский',
    englishName: 'Russian',
    shortLabel: 'RU',
    flag: '🇷🇺',
    dir: 'ltr',
    docTitle: 'Консоль daeX',
    aliases: ['ru', 'ru-ru', 'ru-by', 'ru-kz'],
    fallback: 'en-US',
    loader: () => import('./ru-RU')
  }
] as const

const localeByCode = new Map<LangType, LocaleMeta>(
  LOCALE_REGISTRY.map((item) => [item.code, item])
)

export function getLocaleMeta(code: LangType): LocaleMeta {
  return localeByCode.get(code) || LOCALE_REGISTRY[0]
}

/**
 * Resolves any BCP-47 tag or alias (e.g. "ja", "zh-HK", "ru-RU", "en") to a registered LangType.
 */
export function resolveLocaleCode(raw?: string | null): LangType | null {
  if (!raw) return null
  const norm = raw.trim().toLowerCase().replace(/_/g, '-')
  if (!norm) return null

  for (const item of LOCALE_REGISTRY) {
    if (item.code.toLowerCase() === norm || item.aliases.includes(norm)) {
      return item.code
    }
  }
  const primary = norm.split('-')[0]
  for (const item of LOCALE_REGISTRY) {
    if (item.code.toLowerCase().startsWith(primary + '-') || item.aliases.includes(primary)) {
      return item.code
    }
  }
  return null
}

/**
 * Detects the best matching registered locale from browser navigator.languages.
 */
export function detectBrowserLocale(): LangType {
  if (typeof navigator === 'undefined') return DEFAULT_LOCALE
  const candidates: string[] = []
  if (Array.isArray(navigator.languages)) {
    candidates.push(...navigator.languages)
  }
  if (navigator.language) {
    candidates.push(navigator.language)
  }
  for (const cand of candidates) {
    const matched = resolveLocaleCode(cand)
    if (matched) return matched
  }
  return DEFAULT_LOCALE
}

export function isChineseLocale(code: LangType): boolean {
  return code === 'zh-CN' || code === 'zh-TW'
}
