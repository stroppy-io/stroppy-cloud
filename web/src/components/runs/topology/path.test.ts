import { describe, expect, it } from 'vitest'
import { pathThrough } from './path'

describe('pathThrough', () => {
  it.each([
    ['a straight line', [0, 0, 10, 0], 'M0,0 L10,0'],
    ['a rounded corner', [0, 0, 20, 0, 20, 20], 'M0,0 L14,0 Q20,0 20,6 L20,20'],
    ['a corner of short sides', [0, 0, 4, 0, 4, 4], 'M0,0 L2,0 Q4,0 4,2 L4,4'],
  ])('%s', (_, flat, want) => {
    const points = flat.flatMap((x, i) => (i % 2 ? [] : [{ x, y: flat[i + 1] ?? 0 }]))
    expect(pathThrough(points)).toBe(want)
  })
})
