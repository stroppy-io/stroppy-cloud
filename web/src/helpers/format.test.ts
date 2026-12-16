import { describe, expect, it } from 'vitest'
import { formatMetric, unitText } from './format'

describe('metric display', () => {
  it.each([
    [23, 'none', undefined, '23'],
    [12, 'reqps', undefined, '12 req/s'],
    [0.25, 'percentunit', undefined, '25%'],
    [0.25, 'percent', 2, '0.25%'],
    [12.346, 'tpmC', 2, '12.35 tpmC'],
    [12.346, 'tpmC', 0, '12 tpmC'],
    [7, 'constructor', undefined, '7 constructor'],
    [4, '%', undefined, '4%'],
    [4096, 'bytes/s', 1, '4.1 kB/s'],
    [5, '1/s', undefined, '5 ops/s'],
    [1, 'count', undefined, '1'],
    [0, 'tps', undefined, '0 tps'],
    [null, 'ms', undefined, '—'],
    [undefined, 'reqps', undefined, '—'],
    [Number.NaN, 'none', undefined, '—'],
  ] as const)('%s in %s (%s decimals): %s', (value, unit, decimals, expected) => {
    expect(formatMetric(value, unit, decimals)).toBe(expected)
  })
})

describe('unit as people read it', () => {
  it.each([
    ['reqps', 'req/s'],
    ['ms', 'ms'],
    ['tpmC', 'tpmC'],
    ['%', '%'],
    ['count', ''],
    [undefined, ''],
  ])('%s reads as %j', (unit, text) => {
    expect(unitText(unit)).toBe(text)
  })
})
