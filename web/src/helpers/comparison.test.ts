import { describe, expect, it } from 'vitest'
import { comparisonRequest, formatComparisonDelta } from './comparison'

describe('a comparison', () => {
  it.each([
    ['a gain', 5.714285714285714, '+5.7%'],
    ['a loss', -13.5135135135, '-13.5%'],
    ['a fifth of a percent', 0.14, '+0.1%'],
    ['nothing', 0, '0%'],
    ['a whole number', 100, '+100%'],
  ])('writes %s with a sign and one decimal', (_name, value, want) => {
    expect(formatComparisonDelta(value)).toBe(want)
  })

  it('names the first run the baseline unless one of the runs is named', () => {
    expect(comparisonRequest(['a', 'b'])).toEqual({
      run_ids: ['a', 'b'],
      baseline_run_id: 'a',
      deadband_pct: 1,
    })
    expect(comparisonRequest(['a', 'b'], 'b', 3)).toMatchObject({
      baseline_run_id: 'b',
      deadband_pct: 3,
    })
    // A baseline outside the comparison is no choice.
    expect(comparisonRequest(['a', 'b'], 'elsewhere').baseline_run_id).toBe('a')
  })
})
