import type { ProgressSource, Schemas } from '@api/types'
import { describe, expect, it } from 'vitest'
import { activeSources, sourceRatio } from './run-activity'

const src = (over: Partial<ProgressSource>): ProgressSource => ({
  step: 'load_data',
  unit: 'rows',
  current: 0,
  active: true,
  ...over,
})

describe('activeSources', () => {
  it('keeps only active sources, in a stable order', () => {
    const np: Schemas['NativeProgress'] = {
      ratio: 0.5,
      at: '2026-12-01T10:00:00Z',
      sources: [
        src({ step: 'workload', activity: 'q12', current: 5 }),
        src({ step: 'load_data', activity: 'lineitem', current: 100, active: false }),
        src({ step: 'load_data', activity: 'orders', current: 50 }),
      ],
    }
    const got = activeSources(np)
    expect(got.map((s) => s.activity)).toEqual(['orders', 'q12'])
  })

  it('is empty without progress', () => {
    expect(activeSources(undefined)).toEqual([])
    expect(activeSources({ ratio: 0, at: '2026-12-01T10:00:00Z' })).toEqual([])
  })
})

describe('sourceRatio', () => {
  it.each([
    { name: 'half', current: 50, total: 100, want: 0.5 },
    { name: 'clamped above one', current: 150, total: 100, want: 1 },
    { name: 'clamped below zero', current: -5, total: 100, want: 0 },
  ])('$name', ({ current, total, want }) => {
    expect(sourceRatio(src({ current, total }))).toBe(want)
  })

  it('is undefined when the total is unknown or zero', () => {
    expect(sourceRatio(src({ current: 10 }))).toBeUndefined()
    expect(sourceRatio(src({ current: 10, total: 0 }))).toBeUndefined()
  })
})
