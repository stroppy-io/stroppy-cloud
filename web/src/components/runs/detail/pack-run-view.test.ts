import { packRunQueries } from '@api/queries/pack-runs'
import type { Schemas } from '@api/types'
import { describe, expect, it } from 'vitest'
import {
  packRenderRequest,
  packRenderWindow,
  packResultsSearchSchema,
  showsPackSteps,
} from './pack-run-view'

const steps: Schemas['PackWidget'] = { kind: 'steps' }

const tabs: Schemas['PackWidget'] = {
  kind: 'tabs',
  tabs: [
    { key: 'summary', widget: { kind: 'stat' } },
    { key: 'execution', widget: { kind: 'grid', children: [steps] } },
  ],
}

describe('package page request', () => {
  it('sends the locale and only tab selections for the requested surface', () => {
    expect(
      packRenderRequest(
        'results',
        {
          results: 'summary',
          'results/1': 'execution',
          sidebar: 'inputs',
          results_copy: 'other',
        },
        'ru-RU'
      )
    ).toEqual({ locale: 'ru', tabs: { results: 'summary', 'results/1': 'execution' } })
  })

  it('omits empty selections and falls back to English', () => {
    expect(packRenderRequest('overview', { sidebar: 'inputs' }, 'fr')).toEqual({ locale: 'en' })
  })

  it('bounds selections to the request contract', () => {
    const selection = Object.fromEntries(
      Array.from({ length: 70 }, (_, index) => [`overview/${index}`, 'selected'])
    )
    selection.overview = 'x'.repeat(257)
    const body = packRenderRequest('overview', selection, 'en')
    expect(Object.keys(body.tabs ?? {})).toHaveLength(64)
    expect(body.tabs).not.toHaveProperty('overview')
  })
})

describe('package steps widget', () => {
  it('uses a fallback when the visible tab has no steps', () => {
    expect(showsPackSteps(tabs, 'overview', undefined)).toBe(false)
    expect(showsPackSteps(tabs, 'overview', { overview: 'missing' })).toBe(false)
    expect(showsPackSteps(undefined, 'overview', undefined)).toBe(false)
  })

  it('recognizes steps nested in the selected tab', () => {
    expect(showsPackSteps(tabs, 'overview', { overview: 'execution' })).toBe(true)
  })
})

describe('package results tab', () => {
  it('narrows the page to the telemetry window and keeps a live end open', () => {
    const start = '2026-12-01T00:00:00.000Z'
    const end = '2026-12-01T00:01:00.000Z'
    expect(packRenderWindow({ start, end, isDefault: false })).toEqual({ start, end })
    expect(packRenderWindow({ start, end: undefined, isDefault: false })).toEqual({ start })
    expect(packRenderWindow({ start: undefined, end: undefined, isDefault: false })).toEqual({})
  })

  it('leaves the default window to the server, even when the run took no time', () => {
    const at = '2026-12-01T00:00:00.000Z'
    expect(packRenderWindow({ start: at, end: at, isDefault: true })).toEqual({})
    expect(packRenderWindow(undefined)).toEqual({})
  })

  it('reads the shared window, refresh and page tabs, dropping invalid values', () => {
    expect(
      packResultsSearchSchema.parse({
        from: '1700000000000',
        to: 'now',
        refresh: '10s',
        pageTabs: { results: 'summary', sidebar: 'inputs' },
      })
    ).toEqual({
      from: '1700000000000',
      to: 'now',
      refresh: '10s',
      pageTabs: { results: 'summary', sidebar: 'inputs' },
    })
    expect(packResultsSearchSchema.parse({ refresh: 'bogus', pageTabs: 'x' })).toEqual({})
  })
})

describe('package result caches', () => {
  it('reads a fresh timeline and page when the run closes', () => {
    const body: Schemas['PackRenderRequest'] = { locale: 'en' }
    expect(packRunQueries.timeline('acme', 'run', false).queryKey).not.toEqual(
      packRunQueries.timeline('acme', 'run', true).queryKey
    )
    expect(packRunQueries.page('acme', 'run', 'results', body, false).queryKey).not.toEqual(
      packRunQueries.page('acme', 'run', 'results', body, true).queryKey
    )
  })
})
