import { expect, it } from 'vitest'
import { metricReadPolicy } from './metric-read'

const live = {
  terminal: false,
  isLive: true,
  isDefault: true,
  start: '2026-12-08T12:00:00Z',
  end: undefined,
  refresh: '',
  refreshMs: false,
} as const

it('lets the server choose exact default bounds and refreshes active charts', () => {
  expect(metricReadPolicy(live)).toEqual({ window: {}, interval: 30_000 })
})

it('retains a selected window and its explicit refresh interval', () => {
  const range = {
    ...live,
    isDefault: false,
    isLive: false,
    end: '2026-12-08T12:01:00Z',
    refresh: '5s',
    refreshMs: 5000,
  } as const
  expect(metricReadPolicy(range)).toEqual({
    window: { start: range.start, end: range.end },
    interval: 5000,
  })
})

it.each([
  { ...live, refresh: 'off' },
  { ...live, terminal: true },
  { ...live, isLive: false },
] as const)('does not poll outside the selected cadence: %j', (range) => {
  expect(metricReadPolicy(range).interval).toBe(false)
})
