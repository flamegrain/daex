import { describe, it, expect } from 'vitest'
import { formatUptime, localizeCountry, localizeProfileNote } from '../i18nFormat'
import { ensureLocale, resolveLocaleCode, setLang, t, LOCALE_REGISTRY } from '../../composables/useSettings'

describe('i18nFormat & multi-language pack architecture', () => {
  it('resolves BCP-47 locale codes and common aliases cleanly', () => {
    expect(resolveLocaleCode('zh')).toBe('zh-CN')
    expect(resolveLocaleCode('zh-HK')).toBe('zh-TW')
    expect(resolveLocaleCode('zh_TW')).toBe('zh-TW')
    expect(resolveLocaleCode('en')).toBe('en-US')
    expect(resolveLocaleCode('en-GB')).toBe('en-US')
    expect(resolveLocaleCode('ja')).toBe('ja-JP')
    expect(resolveLocaleCode('ko')).toBe('ko-KR')
    expect(resolveLocaleCode('ru')).toBe('ru-RU')
    expect(resolveLocaleCode('xx-UNKNOWN')).toBeNull()
  })

  it('formats structured uptime seconds across all 6 bundled locales', () => {
    expect(formatUptime(90061, undefined, 'zh-CN')).toBe('1 天 1 小时 1 分钟')
    expect(formatUptime(90061, undefined, 'zh-TW')).toBe('1 天 1 小時 1 分鐘')
    expect(formatUptime(90061, undefined, 'en-US')).toBe('1d 1h 1m')
    expect(formatUptime(90061, undefined, 'ja-JP')).toBe('1日 1時間 1分')
    expect(formatUptime(90061, undefined, 'ko-KR')).toBe('1일 1시간 1분')
    expect(formatUptime(90061, undefined, 'ru-RU')).toBe('1д 1ч 1м')
    expect(formatUptime(42, undefined, 'en-US')).toBe('42s')
    expect(formatUptime(42, undefined, 'zh-CN')).toBe('42 秒')
  })

  it('falls back gracefully when parsing legacy Chinese uptime strings', () => {
    expect(formatUptime(undefined, '2 天 3 小时 15 分钟', 'en-US')).toBe('2d 3h 15m')
    expect(formatUptime(undefined, '2 天 3 小时 15 分钟', 'ja-JP')).toBe('2日 3時間 15分')
    expect(formatUptime(undefined, '2 天 3 小时 15 分钟', 'zh-CN')).toBe('2 天 3 小时 15 分钟')
    expect(formatUptime(undefined, '', 'en-US')).toBe('-')
  })

  it('localizes country names and profile notes for international locales', () => {
    expect(localizeCountry('美国', 'en-US')).toBe('United States')
    expect(localizeCountry('中国香港', 'ja-JP')).toBe('Hong Kong')
    expect(localizeCountry('美国', 'zh-CN')).toBe('美国')
    expect(localizeCountry('美国', 'zh-TW')).toBe('美国')
    expect(localizeCountry('', 'ru-RU')).toBe('Unknown')

    expect(localizeProfileNote('系统当前主力运行配置', 'en-US')).toBe('Active primary system configuration')
    expect(localizeProfileNote('从 config.dae 复制', 'ko-KR')).toBe('Cloned from config.dae')
    expect(localizeProfileNote('系统当前主力运行配置', 'zh-CN')).toBe('系统当前主力运行配置')
  })

  it('lazy-loads all registered locale chunks cleanly without missing keys', async () => {
    expect(LOCALE_REGISTRY.length).toBeGreaterThanOrEqual(6)
    for (const loc of LOCALE_REGISTRY) {
      await ensureLocale(loc.code)
      await setLang(loc.code)
      const title = t('dashboard.title')
      expect(title).not.toBe('dashboard.title')
      expect(title.trim().length).toBeGreaterThan(0)
    }
    // Restore default zh-CN
    await setLang('zh-CN')
    expect(t('dashboard.title')).toBe('网关运行首页')
  })
})
