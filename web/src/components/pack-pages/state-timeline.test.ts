import { createDataFrame, FieldType } from '@grafana/data'
import { describe, expect, it } from 'vitest'
import { intervalAt } from './interval'
import { stateLanes } from './state-timeline'

function changes(times: number[], states: (string | number | boolean | null)[], ends?: number[]) {
  return createDataFrame({
    fields: [
      { name: 'start', type: FieldType.time, values: times },
      ...(ends ? [{ name: 'end', type: FieldType.time, values: ends }] : []),
      { name: 'state', type: FieldType.string, values: states },
    ],
  })
}
describe('state timeline intervals', () => {
  it('sorts, clips and merges equal adjacent states without changing source order', () => {
    const src = changes([70, 10, 40, 90], ['ready', 'busy', 'busy', 'end'])
    expect(stateLanes([src], 20, 90)?.[0].periods).toEqual([
      { start: 20, end: 70, value: 'busy' },
      { start: 70, end: 90, value: 'ready' },
    ])
    expect(src.fields[0].values).toEqual([70, 10, 40, 90])
  })
  it('does not infer an earlier state, bridge nulls, or discard false and zero', () => {
    const [lane] =
      stateLanes([changes([10, 20, 30, 40, 50], [false, null, false, 0, 0])], 0, 60) ?? []
    expect(lane.periods).toEqual([
      { start: 10, end: 20, value: false },
      { start: 20, end: 30, value: null },
      { start: 30, end: 40, value: false },
      { start: 40, end: 60, value: 0 },
    ])
    expect([5, 10, 20, 30, 40, 60].map((t) => intervalAt(lane.periods, t)?.value)).toEqual([
      undefined,
      false,
      null,
      false,
      0,
      undefined,
    ])
  })
  it('preserves gaps between explicit intervals even when both have the same state', () => {
    const [lane] = stateLanes([changes([5, 25], ['up', 'up'], [10, 30])], 0, 60) ?? []
    expect(lane.periods).toHaveLength(2)
    expect(intervalAt(lane.periods, 10)).toBeUndefined()
    expect(lane.periods[1].end).toBe(30)
  })
  it('keeps labelled fields in separate lanes', () => {
    const f = createDataFrame({
      fields: [
        { name: 'time', type: FieldType.time, values: [0] },
        ...['db', 'runner'].map((machine) => ({
          name: 'Value',
          labels: { machine },
          type: FieldType.string,
          values: ['up'],
        })),
      ],
    })
    expect(stateLanes([f], 0, 5)?.map((l) => l.label)).toEqual(['db', 'runner'])
  })
  it.each([
    changes([5, 7], ['a', 'b'], [10, 9]),
    changes([1], ['a'], [0]),
    changes([1, 1], ['a', 'b']),
    changes([NaN], ['a']),
  ])('rejects ambiguous boundaries', (f) => expect(stateLanes([f], 0, 20)).toBeUndefined())
  it('returns no lanes if all explicit periods lie outside the window', () =>
    expect(stateLanes([changes([0], ['ok'], [4])], 10, 20)).toEqual([]))
})
