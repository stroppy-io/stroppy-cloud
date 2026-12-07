import { createDataFrame, createTheme, FieldType } from '@grafana/data'
import { describe, expect, it } from 'vitest'
import { barPanels } from './bars'

const theme = createTheme()
const frame = createDataFrame({
  fields: [
    { name: 'operation', type: FieldType.string, values: ['get', 'put', 'put', 'list'] },
    { name: 'rate', type: FieldType.number, config: { unit: 'reqps' }, values: [0, 4, null, 2] },
    { name: 'change', type: FieldType.number, config: { unit: 'ms' }, values: [-0.5, 0, 3, 4] },
  ],
})

describe('bar panels', () => {
  it('keeps category order, repeated rows, zero and missing observations', () => {
    const [rate, change] = barPanels([frame], theme) ?? []
    expect(rate.categories).toEqual(['get', 'put', 'put', 'list'])
    expect(rate.series.points).toEqual([
      [0, 0],
      [1, 4],
      [2, null],
      [3, 2],
    ])
    expect(change.series.points[0]).toEqual([0, -0.5])
    expect(change.table.fields.map((f) => f.name)).toEqual(['operation', 'change'])
    expect(rate.format(12)).toBe('12 req/s')
    expect(change.format(2)).toBe('2 ms')
    expect(frame.fields).toHaveLength(3)
  })
  it('uses actual timestamps when time is the category', () => {
    const time = createDataFrame({
      fields: [
        {
          name: 'time',
          type: FieldType.time,
          values: [1700000000000],
          display: () => ({ text: '22:13', numeric: 1700000000000 }),
        },
        frame.fields[1],
      ],
    })
    time.fields[1] = { ...time.fields[1], values: [8] }
    time.length = 1
    expect(barPanels([time], theme)?.[0].categories).toEqual(['22:13'])
  })
  it('compares scalar answers by their field labels only within a unit', () => {
    const scalar = (name: string, unit: string, value: number) =>
      createDataFrame({
        fields: [
          {
            name: 'Value',
            type: FieldType.number,
            labels: { machine: name },
            config: { unit },
            values: [value],
          },
        ],
      })
    const panels = barPanels(
      [scalar('db', 'reqps', 57), scalar('runner', 'reqps', 0), scalar('disk', 'bytes', 50)],
      theme
    )
    expect(panels?.map((p) => p.categories)).toEqual([['db', 'runner'], ['disk']])
    expect(panels?.[0].series.points).toEqual([
      [0, 57],
      [1, 0],
    ])
  })
  it('does not invent categories for an ambiguous numeric-only matrix', () =>
    expect(barPanels([{ ...frame, fields: frame.fields.slice(1) }], theme)).toBeUndefined())
  it('has no plot for an empty result', () => expect(barPanels([], theme)).toEqual([]))
})
