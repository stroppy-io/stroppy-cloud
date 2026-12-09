import { i18n } from '@lib/i18n'
import { afterAll, describe, expect, it } from 'vitest'
import { formatClock } from './time'

describe('formatClock', () => {
  const initial = i18n.language
  afterAll(() => i18n.changeLanguage(initial))
  const at = new Date(2026, 11, 9, 15, 33, 41).toISOString()

  it.each([
    ['en', /^03:33\s?PM$/],
    ['ru', /^15:33$/],
  ])('keeps the half of the day in %s', async (language, want) => {
    await i18n.changeLanguage(language)
    expect(formatClock(at)).toMatch(want)
  })

  it('shows a dash for no time', () => {
    expect(formatClock(undefined)).toBe('—')
  })
})
