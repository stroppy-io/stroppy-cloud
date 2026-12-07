import { describe, expect, it } from 'vitest'
import { formatDuration } from './duration'

describe('formatDuration', () => {
  it.each([
    [3, 'en', '3 ms'],
    [850, 'en', '850 ms'],
    [1500, 'en', '1.5 sec'],
    [12_340, 'en', '12.3 sec'],
    [3, 'ru', '3 мс'],
    [1500, 'ru', '1,5 с'],
  ])('%d ms in %s is %s', (ms, locale, want) => {
    expect(formatDuration(ms, locale)).toBe(want)
  })
})
