import { describe, expect, it } from 'vitest'
import { type MetricsView, metricsViewOf, metricsViewSearch } from './metrics-view'

describe('which metrics the tab opens with', () => {
  it.each([
    ['the link names the key page', 'key', false, 'key'],
    ['the link names every metric', 'all', true, 'all'],
    ['nothing in the link and the test has a page', undefined, true, 'key'],
    ['nothing in the link and the test has no page', undefined, false, 'all'],
  ] as const)('%s: %s', (_name, picked, hasPage, want) => {
    expect(metricsViewOf(picked, hasPage)).toBe(want)
  })
})

describe('the view in the link', () => {
  it('reads a known view and keeps the page tabs', () => {
    const parsed = metricsViewSearch.parse({ view: 'all', pageTabs: { metrics: 'load' } })
    expect(parsed).toEqual({ view: 'all', pageTabs: { metrics: 'load' } })
  })

  it('drops a view that is not one of the two', () => {
    const parsed: MetricsView | undefined = metricsViewSearch.parse({ view: 'charts' }).view
    expect(parsed).toBeUndefined()
  })
})
