import { createDataFrame, createTheme, type DataFrame, FieldType } from '@grafana/data'
import { describe, expect, it } from 'vitest'
import { percentileBands as prepare } from './percentiles'

const stroke = createTheme().colors.primary.main
const percentileBands = (frames: DataFrame[]) => prepare(frames, stroke)

function sample(
  quantile: string,
  tx = 'order',
  unit = 'ms',
  times = [1000, 2000],
  values: (number | null)[] = [1, 2]
) {
  return createDataFrame({
    fields: [
      { name: 'time', type: FieldType.time, values: times },
      {
        name: 'latency',
        type: FieldType.number,
        labels: { quantile, tx },
        config: { unit },
        values,
      },
    ],
  })
}

describe('percentile bands', () => {
  it('orders numeric ranks and fills only between adjacent measured curves', () => {
    const original = sample('0.95')
    const [frame] = percentileBands([sample('0.999'), original, sample('0.5')]) ?? []
    expect(frame.fields.map((f) => f.name)).toEqual(['time', 'p50', 'p95', 'p99.9'])
    expect(frame.fields.slice(1).map((f) => f.config.custom.fillBelowTo)).toEqual([
      undefined,
      'p50',
      'p95',
    ])
    expect(original.fields[1].config).toEqual({ unit: 'ms' })
  })
  it('never combines transactions or units even when ranks match', () => {
    const frames =
      percentileBands([sample('0.95'), sample('0.95', 'payment'), sample('0.95', 'order', 's')]) ??
      []
    expect(frames).toHaveLength(3)
    expect(new Set(frames.map((f) => f.name)).size).toBe(3)
    for (const f of frames) expect(f.fields).toHaveLength(2)
  })
  it('aligns by timestamp, not index, leaving missing measurements empty', () => {
    const [f] =
      percentileBands([
        sample('0.5', 'order', 'ms', [1000, 2000], [0, 2]),
        sample('0.99', 'order', 'ms', [1000, 3000], [4, null]),
      ]) ?? []
    expect(f.fields[0].values).toEqual([1000, 2000, 3000])
    expect(f.fields[1].values).toEqual([0, 2, null])
    expect(f.fields[2].values).toEqual([4, null, null])
    expect(f.fields[2].config.custom.spanNulls).toBe(false)
  })
  it.each([
    '',
    ' ',
    '-0.1',
    '50',
    'p95',
    '0.95suffix',
  ])('refuses an unlabelled or invalid rank: %j', (rank) => {
    expect(percentileBands([sample(rank)])).toBeUndefined()
  })
  it('refuses two answers for the same rank and group', () =>
    expect(percentileBands([sample('0.5'), sample('0.50')])).toBeUndefined())
  it.each([
    ['0', 'p0'],
    ['1', 'p100'],
  ])('draws the measured endpoint %s alone without filling to zero', (q, name) => {
    const [f] = percentileBands([sample(q)]) ?? []
    expect(f.fields[1].name).toBe(name)
    expect(f.fields[1].config.custom.fillOpacity).toBe(0)
  })
  it('does not make a time curve out of a scalar', () => {
    const f = sample('0.5')
    expect(percentileBands([{ ...f, fields: f.fields.slice(1) }])).toBeUndefined()
  })
  it('does not invent any ranks without samples', () => expect(percentileBands([])).toEqual([]))
})
