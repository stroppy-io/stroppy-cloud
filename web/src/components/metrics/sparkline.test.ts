import { FieldType } from '@grafana/data'
import { describe, expect, it } from 'vitest'
import { sparklineField } from './sparkline'

const field = (values: unknown[]) => ({ name: 'tps', type: FieldType.number, config: {}, values })

describe('sparklineField', () => {
  it('carries the range of the finite values', () => {
    expect(sparklineField(field([3, null, 7, Number.NaN, 5]))?.state?.range).toEqual({
      min: 3,
      max: 7,
      delta: 4,
    })
  })

  it.each([
    ['no values', []],
    ['one value', [4]],
    ['one finite value among gaps', [null, 4, Number.NaN]],
  ])('draws no line from %s', (_, values) => {
    expect(sparklineField(field(values))).toBeNull()
  })
})
