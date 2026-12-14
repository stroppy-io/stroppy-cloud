import { createDataFrame, FieldType } from '@grafana/data'
import { describe, expect, it } from 'vitest'
import { lineName, numericSeries } from './widget-frames'

describe('package measure names', () => {
  it('uses the pinned measure text but leaves an explicit field title intact', () => {
    const fields = [
      { name: 'tps', type: FieldType.number, values: [42] },
      { name: 'qps', type: FieldType.number, values: [3], config: { displayName: 'Custom' } },
    ]
    const translated = new Map([
      ['measures.tps', 'Скорость'],
      ['measures.qps', 'Запросы'],
    ])
    expect(numericSeries([createDataFrame({ fields })], translated).map((s) => s.label)).toEqual([
      'Скорость',
      'Custom',
    ])
  })
})

describe('the name of a line of a metric expression', () => {
  it.each([
    ['takes its own label', { kind: 'terminal' }, 'terminal'],
    [
      'takes its container, which names its machine',
      { container: 'db-1-postgres', machine: 'db-1' },
      'db-1-postgres',
    ],
    ['takes its machine without a container', { machine: 'runner-1' }, 'runner-1'],
    [
      'takes both when the container is not on the machine it names',
      { machine: 'db-1', container: 'exporter' },
      'db-1 · exporter',
    ],
    ['takes several labels in a reading order', { state: 'idle', machine: 'db-2' }, 'db-2 · idle'],
    ['is none without labels', undefined, undefined],
  ] as const)('%s', (_name, labels, want) => {
    expect(lineName(labels)).toBe(want)
  })

  it('names a value field of a chart by its labels, not by "value"', () => {
    const frame = createDataFrame({
      fields: [
        { name: 'time', type: FieldType.time, values: [1, 2] },
        { name: 'value', type: FieldType.number, labels: { kind: 'query' }, values: [1, 2] },
      ],
    })
    expect(numericSeries([frame]).map((s) => s.label)).toEqual(['query'])
  })
})
