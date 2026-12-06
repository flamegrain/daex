import { reactive, ref } from 'vue'
import {
  DEFAULT_LOCALE,
  LOCALE_REGISTRY,
  detectBrowserLocale,
  getLocaleMeta,
  isChineseLocale,
  resolveLocaleCode,
  type LangType,
  type LocaleMeta
} from '../locales/registry'

export type ThemeMode = 'dark' | 'light'
export {
  DEFAULT_LOCALE,
  LOCALE_REGISTRY,
  getLocaleMeta,
  isChineseLocale,
  resolveLocaleCode,
  type LangType,
  type LocaleMeta
}

function getInitialLang(): LangType {
  if (typeof window !== 'undefined') {
    const q = new URLSearchParams(window.location.search).get('lang')
    const fromQuery = resolveLocaleCode(q)
    if (fromQuery) return fromQuery

    const storedRaw = typeof localStorage !== 'undefined' ? localStorage.getItem('dae_webui_lang') : null
    const fromStorage = resolveLocaleCode(storedRaw)
    if (fromStorage) return fromStorage

    return detectBrowserLocale()
  }
  return DEFAULT_LOCALE
}

const savedTheme = (typeof localStorage !== 'undefined' ? (localStorage.getItem('dae_webui_theme') as ThemeMode | null) : null) || 'dark'
const savedLang = getInitialLang()

export const theme = ref<ThemeMode>(savedTheme)
export const lang = ref<LangType>(savedLang)
export const isSystemUpdating = ref<boolean>(false)
export const hasUnsavedChanges = ref<boolean>(false)

// Lazy-loaded reactive locale dictionary store (each language pack is an independent async Vite chunk)
const loadedLocales = reactive<Partial<Record<LangType, Record<string, string>>>>({})
const inflightLocales = new Map<LangType, Promise<void>>()

async function loadLocaleChunk(target: LangType): Promise<void> {
  if (loadedLocales[target]) return
  const existing = inflightLocales.get(target)
  if (existing) return existing

  const meta = getLocaleMeta(target)
  const task = (async () => {
    const mod = await meta.loader()
    loadedLocales[target] = mod.default
  })().finally(() => {
    inflightLocales.delete(target)
  })

  inflightLocales.set(target, task)
  return task
}

export async function ensureLocale(target: LangType): Promise<void> {
  const meta = getLocaleMeta(target)
  const tasks: Promise<void>[] = [loadLocaleChunk(meta.code)]
  if (meta.fallback && meta.fallback !== meta.code && !loadedLocales[meta.fallback]) {
    tasks.push(loadLocaleChunk(meta.fallback))
  }
  await Promise.all(tasks)
}

export async function initLocale(): Promise<void> {
  await ensureLocale(lang.value)
  updateDocumentTitle()
}

export function toggleTheme() {
  applyTheme(theme.value === 'dark' ? 'light' : 'dark')
}

export function toggleLang() {
  const idx = LOCALE_REGISTRY.findIndex((item) => item.code === lang.value)
  const next = LOCALE_REGISTRY[(idx + 1) % LOCALE_REGISTRY.length]
  void setLang(next.code)
}

// Apply theme to document element
export function applyTheme(tMode: ThemeMode) {
  theme.value = tMode
  if (typeof document !== 'undefined') {
    document.documentElement.setAttribute('data-theme', tMode)
  }
  if (typeof localStorage !== 'undefined') {
    localStorage.setItem('dae_webui_theme', tMode)
  }
}

// Sync <html lang>, <html dir>, and document.title with active locale metadata
export function updateDocumentTitle() {
  if (typeof document !== 'undefined') {
    const meta = getLocaleMeta(lang.value)
    document.title = meta.docTitle
    document.documentElement.lang = meta.code
    document.documentElement.dir = meta.dir
  }
}

// Apply language (preloads target + fallback chunk first to avoid any flash of untranslated keys)
export async function setLang(l: LangType) {
  const resolved = resolveLocaleCode(l) || DEFAULT_LOCALE
  await ensureLocale(resolved)
  lang.value = resolved
  if (typeof localStorage !== 'undefined') {
    localStorage.setItem('dae_webui_lang', resolved)
  }
  updateDocumentTitle()
}

export function t(key: string, params?: Record<string, string | number>): string {
  const currentLang = lang.value
  const meta = getLocaleMeta(currentLang)
  let text =
    loadedLocales[currentLang]?.[key] ??
    loadedLocales[meta.fallback]?.[key] ??
    loadedLocales['en-US']?.[key] ??
    loadedLocales['zh-CN']?.[key] ??
    key
  if (params) {
    for (const [k, v] of Object.entries(params)) {
      text = text.replace(new RegExp(`\\{${k}\\}`, 'g'), String(v))
    }
  }
  return text
}

// Initialize title, lang/dir attributes & theme
updateDocumentTitle()
applyTheme(theme.value)
