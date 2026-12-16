import { describe, expect, it } from 'vitest'
import { changedMetric, compareSearchSchema } from './compare-search'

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

it('filters unchanged rows but keeps missing measurements and real differences', () => {
  expect(compareSearchSchema.parse({ changes: true }).changes).toBe(true)
  expect(
    changedMetric([
      { present: true, verdict: 'baseline' },
      { present: true, verdict: 'same' },
    ])
  ).toBe(false)
  expect(changedMetric([{ present: false }])).toBe(true)
  expect(changedMetric([{ present: true, verdict: 'worse' }])).toBe(true)
})
