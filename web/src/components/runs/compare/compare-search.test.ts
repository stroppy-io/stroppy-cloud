import { describe, expect, it } from 'vitest'
import { compareSearchSchema } from './compare-search'

describe('the address of a comparison', () => {
  it.each([
    ['a comma-separated list', { runs: 'a,b' }, ['a', 'b']],
    ['an array', { runs: ['a', 'b'] }, ['a', 'b']],
    ['empty items dropped', { runs: 'a,,b,' }, ['a', 'b']],
    ['nothing', {}, []],
    ['anything else', { runs: 7 }, []],
  ])('reads the runs from %s', (_name, input, want) => {
    expect(compareSearchSchema.parse(input).runs).toEqual(want)
  })

  it('keeps the baseline and the deadband', () => {
    expect(compareSearchSchema.parse({ runs: 'a,b', baseline: 'a', deadband: 3 })).toMatchObject({
      baseline: 'a',
      deadband: 3,
    })
    expect(compareSearchSchema.parse({ runs: 'a', deadband: 90 }).deadband).toBeUndefined()
  })
})
