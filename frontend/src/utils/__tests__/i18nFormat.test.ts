import { describe, it, expect } from 'vitest'
import { formatUptime, localizeCountry, localizeProfileNote } from '../i18nFormat'
import { ensureLocale, setLang, t } from '../../composables/useSettings'

describe('i18nFormat & lazy locales', () => {
  it('formats structured uptime seconds cleanly in both zh-CN and en-US', () => {
    const secs = 3 * 86400 + 11 * 3600 + 12 * 60 + 9
    expect(formatUptime(secs, undefined, 'zh-CN')).toBe('3 天 11 小时 12 分钟')
    expect(formatUptime(secs, undefined, 'en-US')).toBe('3d 11h 12m')
    expect(formatUptime(42, undefined, 'zh-CN')).toBe('42 秒')
    expect(formatUptime(42, undefined, 'en-US')).toBe('42s')
  })

  it('falls back to parsing Chinese uptime strings when seconds are missing', () => {
    expect(formatUptime(0, '2 天 5 小时 13 分钟', 'en-US')).toBe('2d 5h 13m')
    expect(formatUptime(undefined, '45 秒', 'en-US')).toBe('45s')
    expect(formatUptime(undefined, '', 'en-US')).toBe('-')
  })

  it('localizes Chinese country labels in en-US while preserving zh-CN', () => {
    expect(localizeCountry('中国香港', 'en-US')).toBe('Hong Kong')
    expect(localizeCountry('日本', 'en-US')).toBe('Japan')
    expect(localizeCountry('未知', 'en-US')).toBe('Unknown')
    expect(localizeCountry('中国香港', 'zh-CN')).toBe('中国香港')
    expect(localizeCountry('HK', 'en-US')).toBe('HK')
  })

  it('localizes default backend profile notes in en-US', () => {
    expect(localizeProfileNote('系统当前主力运行配置', 'en-US')).toBe('Active primary system configuration')
    expect(localizeProfileNote('从 config.dae 复制', 'en-US')).toBe('Cloned from config.dae')
    expect(localizeProfileNote('Custom user note', 'en-US')).toBe('Custom user note')
  })

  it('lazy-loads zh-CN and en-US locales and interpolates parameters', async () => {
    await ensureLocale('zh-CN')
    await setLang('zh-CN')
    expect(t('brand.title')).toBe('daeX 控制台')

    await setLang('en-US')
    expect(t('brand.title')).toBe('daeX')
    expect(t('nodes.group_switched', { group: 'proxy', policy: 'min_moving_avg' })).toBe(
      'Group [proxy] switched to min_moving_avg'
    )
  })
})
