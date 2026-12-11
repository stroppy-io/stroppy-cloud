import { createDataFrame, FieldType } from '@grafana/data'
import { describe, expect, it } from 'vitest'
import { heatCellAt, heatmaps } from './heatmap'

type Row = [number, number, number, number, number | null]
function frame(rows: Row[]) {
  return createDataFrame({
    fields: ['xMin', 'xMax', 'yMin', 'yMax', 'count'].map((name, i) => ({
      name,
      type: i < 2 ? FieldType.time : FieldType.number,
      config: i === 2 || i === 3 ? { unit: 'ms' } : {},
      values: rows.map((row) => row[i]),
    })),
  })
}

describe('time bucket heatmap', () => {
  it('uses half-open intervals on both axes and keeps missing, zero and absent distinct', () => {
    const f = frame([
      [10, 30, 5, 20, 9],
      [0, 10, 4, 8, 0],
      [0, 10, 0, 2, null],
    ])
    const [h] = heatmaps([f], 0, 30) ?? []
    expect(heatCellAt(h, 5, 0)?.count).toBeNull()
    expect(heatCellAt(h, 5, 4)?.count).toBe(0)
    expect(heatCellAt(h, 5, 3)).toBeUndefined()
    expect(heatCellAt(h, 10, 6)?.count).toBe(9)
    expect(heatCellAt(h, 30, 6)).toBeUndefined()
    expect(heatCellAt(h, 5, 8)).toBeUndefined()
    expect(h.table.fields.at(-1)?.values).toEqual([null, 0, 9])
    expect(f.fields.at(-1)?.values).toEqual([9, 0, null])
  })
  it('scales by visible observations only and never prorates a partially visible bucket', () => {
    const [h] =
      heatmaps(
        [
          frame([
            [0, 20, 0, 4, 10],
            [30, 40, 0, 10, 80],
          ]),
        ],
        10,
        30
      ) ?? []
    expect(h.peak).toBe(10)
    expect(h.table.fields[0].values).toEqual([0])
    expect(heatCellAt(h, 10, 0)?.count).toBe(10)
    expect(heatCellAt(h, 9, 0)).toBeUndefined()
    expect(heatCellAt(h, 25, 0)).toBeUndefined()
    expect([h.low, h.high]).toEqual([0, 4])
  })
  it('keeps labelled count fields separate', () => {
    const f = frame([[0, 10, 0, 1, 10]])
    const count = f.fields[4]
    const hs = heatmaps(
      [
        {
          ...f,
          fields: [
            ...f.fields.slice(0, 4),
            ...['read', 'write'].map((io) => ({ ...count, labels: { io } })),
          ],
        },
      ],
      0,
      10
    )
    expect(hs?.map((h) => h.label)).toEqual(['count read', 'count write'])
  })
  it.each([
    [
      [0, 10, 0, 2, 1],
      [0, 10, 1, 4, 2],
    ],
    [
      [0, 10, 0, 2, 1],
      [5, 20, 0, 2, 2],
    ],
    [
      [0, 10, 0, 1, 1],
      [0, 20, 1, 2, 2],
    ],
    [[0, 10, 1, 1, 1]],
    [[0, 0, 0, 1, 0]],
    [[0, 10, 0, Infinity, 1]],
    [[0, 10, 0, 1, -1]],
  ] satisfies Row[][])('rejects invalid or ambiguous cell geometry: %j', (...rows) =>
    expect(heatmaps([frame(rows)], 0, 20)).toBeUndefined()
  )
  it('does not infer bounds or convert cumulative samples into cell counts', () => {
    const f = frame([[0, 10, 0, 1, 1]])
    expect(heatmaps([{ ...f, fields: f.fields.slice(1) }], 0, 20)).toBeUndefined()
  })
  it('keeps a true zero colour limit distinct from a panel with only gaps', () => {
    expect(heatmaps([frame([[0, 1, 0, 1, null]])], 0, 1)?.[0].peak).toBeNull()
    expect(heatmaps([frame([[0, 1, 0, 1, 0]])], 0, 1)?.[0].peak).toBe(0)
  })
  it('refuses timestamps outside the supported Date range before rendering a tooltip', () => {
    expect(heatmaps([frame([[0, Number.MAX_SAFE_INTEGER, 0, 1, 0]])], 0, 1)).toBeUndefined()
  })
  it('shows no panels when the selected window contains no buckets', () =>
    expect(heatmaps([frame([[0, 10, 0, 1, 1]])], 10, 20)).toEqual([]))
})
