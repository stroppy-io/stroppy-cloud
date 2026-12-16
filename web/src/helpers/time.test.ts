import { i18n } from '@lib/i18n'
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import { formatClock, relativeTime } from './time'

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

describe('relativeTime', () => {
  const initial = i18n.language
  beforeAll(() => i18n.changeLanguage('en'))
  afterAll(() => i18n.changeLanguage(initial))
  // 16:05 local on December 16.
  const now = new Date(2026, 11, 16, 16, 5).getTime()
  const at = (day: number, hour: number) => new Date(2026, 11, day, hour).toISOString()

  it.each([
    ['ten hours ahead', at(17, 2), 'in 10 hours'],
    ['the day after tomorrow, 34 hours ahead', at(18, 2), 'in 2 days'],
    ['three calendar days ahead, 58 hours', at(19, 2), 'in 3 days'],
    ['yesterday evening, 26 hours back', at(15, 14), 'yesterday'],
    ['early yesterday, 39 hours back', at(15, 1), 'yesterday'],
    ['two days back', at(14, 1), '2 days ago'],
  ])('%s reads as %j', (_, iso, text) => {
    expect(relativeTime(iso, now)).toBe(text)
  })
})
