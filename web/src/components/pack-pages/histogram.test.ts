import { createDataFrame, FieldType } from '@grafana/data'
import { describe, expect, it } from 'vitest'
import { histograms } from './histogram'
import { intervalAt } from './interval'

function bins(lo: number[], hi: number[], counts: (number | null)[]) {
  return createDataFrame({
    fields: [
      { name: 'xMin', type: FieldType.number, config: { unit: 'ms' }, values: lo },
      { name: 'xMax', type: FieldType.number, config: { unit: 'ms' }, values: hi },
      { name: 'count', type: FieldType.number, values: counts },
    ],
  })
}

describe('measured histogram buckets', () => {
  it('sorts explicit bounds and makes bar area proportional to count, without changing the source', () => {
    const source = bins([2, 0], [6, 1], [8, 8])
    const [h] = histograms([source]) ?? []
    expect(h.bins).toEqual([
      { start: 0, end: 1, count: 8, density: 8 },
      { start: 2, end: 6, count: 8, density: 2 },
    ])
    expect(source.fields[0].values).toEqual([2, 0])
    expect(h.table.fields[2].values).toEqual([8, 8])
  })
  it('retains zero counts and null gaps separately, including in the values table', () => {
    const [h] = histograms([bins([-1, 0], [0, 3], [0, null])]) ?? []
    expect(h.bins.map((b) => b.density)).toEqual([0, null])
    expect(h.table.fields[2].values).toEqual([0, null])
  })
  it('locates the actual interval, not the nearest bucket centre', () => {
    const [h] = histograms([bins([0, 2, 4], [1, 4, 9], [1, 2, 3])]) ?? []
    expect(
      [-1, 0, 0.99, 1, 1.5, 2, 3.99, 4, 9, 10].map((x) => intervalAt(h.bins, x)?.count)
    ).toEqual([undefined, 1, 1, undefined, undefined, 2, 2, 3, undefined, undefined])
  })
  it.each([
    bins([0, 1], [2, 3], [1, 2]),
    bins([1], [1], [1]),
    bins([0], [Infinity], [1]),
    bins([0], [1], [-1]),
    bins([0], [1], [Number.NaN]),
  ])('rejects invalid or overlapping buckets', (f) => expect(histograms([f])).toBeUndefined())
  it('does not select a bucket for a nonfinite cursor', () => {
    const [h] = histograms([bins([0], [1], [1])]) ?? []
    expect(intervalAt(h.bins, Number.NaN)).toBeUndefined()
  })
  it('does not compare bounds given in different units', () => {
    const f = bins([0], [10], [1])
    f.fields[1].config = { unit: 's' }
    expect(histograms([f])).toBeUndefined()
  })
  it('does not infer the other boundary of nonuniform buckets', () => {
    const f = bins([0, 1], [1, 5], [1, 2])
    expect(histograms([{ ...f, fields: f.fields.slice(1) }])).toBeUndefined()
  })
  it('keeps each labelled count series separate', () => {
    const f = bins([0], [1], [1])
    const field = f.fields[2]
    const hs = histograms([
      {
        ...f,
        fields: [
          ...f.fields.slice(0, 2),
          ...['read', 'write'].map((op) => ({ ...field, labels: { op } })),
        ],
      },
    ])
    expect(hs?.map((h) => h.label)).toEqual(['count read', 'count write'])
  })
  it('returns no panels on an empty response', () => expect(histograms([])).toEqual([]))
})
