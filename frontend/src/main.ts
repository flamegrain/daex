import { createApp } from 'vue'
import '@fontsource-variable/inter/wght.css'
import '@fontsource/jetbrains-mono/latin-400.css'
import './styles/tokens.css'
import './styles/base.css'
import App from './App.vue'
import { initLocale } from './composables/useSettings'

// Global fetch interceptor: redirect cleanly to Login gate when session expires (HTTP 401)
if (typeof window !== 'undefined' && typeof window.fetch === 'function') {
  const origFetch = window.fetch.bind(window)
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const res = await origFetch(input, init)
    const urlStr = typeof input === 'string' ? input : (input instanceof URL ? input.href : input.url)
    if (
      res.status === 401 &&
      urlStr.includes('/api/') &&
      !urlStr.includes('/api/auth/')
    ) {
      window.dispatchEvent(new Event('daex-session-expired'))
    }
    return res
  }
}

void initLocale().then(() => {
  createApp(App).mount('#app')
})

if (typeof window !== 'undefined' && 'serviceWorker' in navigator && import.meta.env.PROD) {
  window.addEventListener('load', () => {
    navigator.serviceWorker.register('/sw.js').catch(() => {})
  })
}
