import { createDataFrame, FieldType } from '@grafana/data'
import { describe, expect, it } from 'vitest'
import { numericSeries } from './widget-frames'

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
