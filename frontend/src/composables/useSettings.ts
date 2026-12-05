import { reactive, ref } from 'vue'

export type ThemeMode = 'dark' | 'light'
export type LangType = 'zh-CN' | 'en-US'

function getInitialLang(): LangType {
  if (typeof window !== 'undefined') {
    const q = new URLSearchParams(window.location.search).get('lang')
    if (q === 'en' || q === 'en-US') return 'en-US'
    if (q === 'zh' || q === 'zh-CN') return 'zh-CN'
    const stored = typeof localStorage !== 'undefined' ? (localStorage.getItem('dae_webui_lang') as LangType | null) : null
    if (stored === 'zh-CN' || stored === 'en-US') return stored
  }
  return 'zh-CN'
}

const savedTheme = (typeof localStorage !== 'undefined' ? (localStorage.getItem('dae_webui_theme') as ThemeMode | null) : null) || 'dark'
const savedLang = getInitialLang()

export const theme = ref<ThemeMode>(savedTheme)
export const lang = ref<LangType>(savedLang)
export const isSystemUpdating = ref<boolean>(false)
export const hasUnsavedChanges = ref<boolean>(false)

// Lazy-loaded reactive locale dictionary store (splits zh-CN & en-US into async Vite chunks)
const loadedLocales = reactive<Partial<Record<LangType, Record<string, string>>>>({})
const inflightLocales = new Map<LangType, Promise<void>>()

export async function ensureLocale(target: LangType): Promise<void> {
  if (loadedLocales[target]) return
  const existing = inflightLocales.get(target)
  if (existing) return existing

  const task = (async () => {
    const mod = target === 'en-US'
      ? await import('../locales/en-US')
      : await import('../locales/zh-CN')
    loadedLocales[target] = mod.default
  })().finally(() => {
    inflightLocales.delete(target)
  })

  inflightLocales.set(target, task)
  return task
}

export async function initLocale(): Promise<void> {
  await ensureLocale(lang.value)
}

export function toggleTheme() {
  applyTheme(theme.value === 'dark' ? 'light' : 'dark')
}

export function toggleLang() {
  void setLang(lang.value === 'zh-CN' ? 'en-US' : 'zh-CN')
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

// Update browser tab document title
export function updateDocumentTitle() {
  if (typeof document !== 'undefined') {
    document.title = lang.value === 'zh-CN' ? 'daeX 控制台' : 'daeX Console'
  }
}

// Apply language (loads chunk first to avoid any flash of untranslated keys)
export async function setLang(l: LangType) {
  await ensureLocale(l)
  lang.value = l
  if (typeof localStorage !== 'undefined') {
    localStorage.setItem('dae_webui_lang', l)
  }
  updateDocumentTitle()
}

export function t(key: string, params?: Record<string, string | number>): string {
  const currentLang = lang.value
  let text = loadedLocales[currentLang]?.[key] ?? loadedLocales['zh-CN']?.[key] ?? key
  if (params) {
    for (const [k, v] of Object.entries(params)) {
      text = text.replace(new RegExp(`\\{${k}\\}`, 'g'), String(v))
    }
  }
  return text
}

// Initialize title & theme
updateDocumentTitle()
applyTheme(theme.value)
