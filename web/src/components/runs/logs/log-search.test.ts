import { refreshFromPicker } from '@helpers/time-range'
import { expect, it } from 'vitest'
import { logFilter, runLogsSearchSchema } from './log-search'

it('keeps wrapping, paused tail and the line anchor in the same log address', () => {
  const url = { filters: true, role: ['worker'], wrap: true, tail: false, line: 42, refresh: 'off' }
  expect(refreshFromPicker('')).toBe(url.refresh)
  expect(runLogsSearchSchema.parse(url)).toMatchObject(url)
})

it('leaves implicit bounds to the server and keeps bounds the viewer selected', () => {
  const search = runLogsSearchSchema.parse({ phase: ['deploying'] })
  const bounds = { start: '2026-12-01T12:00:00Z', end: '2026-12-01T12:01:00Z' }
  expect(logFilter(search, { ...bounds, isDefault: true })).toMatchObject({
    phase: ['deploying'],
    start: undefined,
    end: undefined,
  })
  expect(logFilter(search, { ...bounds, isDefault: false })).toMatchObject({
    phase: ['deploying'],
    ...bounds,
  })
})

it.each([{}, { wrap: false, tail: true }, { wrap: 'not a flag', tail: 'not a flag' }])(
  'uses the default view when there is no supported override: %j',
  (url) => {
    const parsed = runLogsSearchSchema.parse(url)
    expect(parsed.wrap).toBeUndefined()
    expect(parsed.tail).toBeUndefined()
  }
)
