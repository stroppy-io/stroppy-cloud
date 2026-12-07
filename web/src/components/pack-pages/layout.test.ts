import { describe, expect, it } from 'vitest'
import { activeTab, gridColumns, pageTabsSearch, withPageTab } from './layout'

const tabs = ['summary', 'series'].map((key) => ({ key, widget: { kind: 'text', key } }))

describe('manifest layout', () => {
  it.each([
    [undefined, 'summary'],
    ['missing', 'summary'],
    ['series', 'series'],
  ] as const)('selects %j from the URL', (key, expected) => {
    expect(activeTab(tabs, key)?.key).toBe(expected)
  })
  it('renders no panel for empty tabs', () => expect(activeTab([], 'series')).toBeUndefined())
  it('restores independent nested selections and omits defaults', () => {
    const first = withPageTab(undefined, 'results', 'series', 'summary')
    const both = withPageTab(first, 'results/t1/0', 'latency', 'throughput')
    expect(pageTabsSearch.parse({ pageTabs: both }).pageTabs).toEqual(both)
    const nestedOnly = withPageTab(both, 'results', 'summary', 'summary')
    expect(nestedOnly).toEqual({ 'results/t1/0': 'latency' })
    expect(withPageTab(nestedOnly, 'results/t1/0', 'throughput', 'throughput')).toBeUndefined()
    expect(first).toEqual({ results: 'series' })
  })
  it('ignores malformed URL state', () => {
    expect(pageTabsSearch.parse({ pageTabs: { results: 2 } }).pageTabs).toBeUndefined()
  })
  it.each([
    [2, 2],
    [1000, 3],
    [0, undefined],
    [-3, undefined],
    [1.5, undefined],
    ['2', undefined],
  ])('bounds grid cols %j by the children', (cols, n) => {
    expect(
      gridColumns({
        kind: 'grid',
        params: { cols },
        children: tabs.concat(tabs.slice(0, 1)).map((t) => t.widget),
      })
    ).toBe(n)
  })
})
