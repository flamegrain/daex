/**
 * Safe HTML escaping & search-query highlighting utilities for log lines.
 * Always escapes untrusted log text BEFORE wrapping matched spans in `<mark>`
 * to prevent XSS injection when bound with `v-html`.
 */

export function escapeHtml(raw: string): string {
  return String(raw ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

export function escapeRegExp(raw: string): string {
  return raw.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

export function highlightLogText(text: string, query: string): string {
  const safeText = escapeHtml(text || '')
  const trimmed = (query || '').trim()
  if (!trimmed) return safeText
  const safeQuery = escapeRegExp(escapeHtml(trimmed))
  return safeText.replace(new RegExp(`(${safeQuery})`, 'gi'), '<mark class="log-mark">$1</mark>')
}
