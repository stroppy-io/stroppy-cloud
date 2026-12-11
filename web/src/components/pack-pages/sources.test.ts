import type { Schemas } from '@api/types'
import { describe, expect, it } from 'vitest'
import { pageSources, sourceKey } from './sources'

type Source = Schemas['PackSource']
type Widget = Schemas['PackWidget']

const throughput: Source = { kind: 'measure_series', measure: 'tps' }
const latency: Source = {
  kind: 'measure_value',
  measure: 'latency',
  labels: { tx: 'order', quantile: '0.99' },
}
const checks: Source = { kind: 'file', file: 'report', path: '$.checks[*]' }
const page: Widget = {
  kind: 'section',
  children: [
    {
      kind: 'grid',
      children: [
        { kind: 'stat', sources: [latency] },
        {
          kind: 'chart',
          sources: [throughput, { ...latency, labels: { quantile: '0.99', tx: 'order' } }],
        },
      ],
    },
    {
      kind: 'tabs',
      tabs: [
        { key: 'summary', widget: { kind: 'sparkline', sources: [throughput] } },
        {
          key: 'details',
          widget: {
            kind: 'kv',
            tabs: [
              { key: 'p99', widget: { kind: 'source', sources: [latency] } },
              { key: 'checks', widget: { kind: 'source', sources: [checks] } },
            ],
          },
        },
      ],
    },
  ],
}

describe('sources for one page batch', () => {
  it.each([
    [undefined, [latency, throughput]],
    [{ 'results/1': 'details' }, [latency, throughput, checks]],
    [{ 'results/1': 'removed' }, [latency, throughput]],
  ] as const)(
    'collects only visible tabs, all kv entries and no duplicate labels: %j',
    (tabs, expected) => {
      expect(pageSources(page, 'results', tabs)).toEqual(expected)
    }
  )

  it('keeps series, scalar values, filters, grouping and file paths distinct', () => {
    const sources = [
      latency,
      { ...latency, kind: 'measure_series' },
      { ...latency, labels: { tx: 'payment' } },
      { kind: 'log_counts', expr: 'error', by: ['machine'] },
      { kind: 'log_counts', expr: 'error', by: ['role'] },
      checks,
      { ...checks, path: '$.checks[0]' },
    ]
    expect(new Set(sources.map(sourceKey)).size).toBe(sources.length)
    expect(pageSources({ kind: 'vega', sources }, 'overview', undefined)).toEqual(sources)
  })

  it('preserves every label name as data', () => {
    const withLabel = { ...throughput, labels: { ['__proto__']: 'A' } }
    expect(sourceKey(withLabel)).not.toBe(sourceKey({ ...throughput, labels: {} }))
  })

  it('never treats literal widget parameters as declared sources', () => {
    expect(
      pageSources(
        { kind: 'fmt', sources: [latency], params: { literal: checks } },
        'row',
        undefined
      )
    ).toEqual([latency])
  })
  it('does not request anything for an empty surface', () => {
    expect(pageSources({ kind: 'tabs' }, 'results', undefined)).toEqual([])
  })
})
