import { describe, expect, it } from 'vitest'
import { byUse, examplesSearchSchema, galleryRows, USES } from './example-model'

describe('the address of the gallery', () => {
  it('carries a use, a test and a tenant', () => {
    expect(
      examplesSearchSchema.parse({ use: 'smoke', test: 'stroppy/tpcc-postgres@v1', tenant: 'demo' })
    ).toEqual({
      use: 'smoke',
      test: 'stroppy/tpcc-postgres@v1',
      tenant: 'demo',
    })
  })

  it('drops what it does not know', () => {
    expect(examplesSearchSchema.parse({ use: 'tutorial', db: 'oracle' })).toEqual({})
    expect(examplesSearchSchema.parse({})).toEqual({})
  })

  it('names every use the server sends', () => {
    expect(USES).toEqual(['smoke', 'benchmark', 'analytics'])
  })
})

it('filters the examples of one test', () => {
  const samples = [
    { test: 'stroppy/tpcc-postgres@v1', use: 'smoke' },
    { test: 'stroppy/tpcc-postgres@v1', use: 'benchmark' },
    { test: 'stroppy/tpcb-postgres@v1', use: 'smoke' },
  ] as const
  expect(galleryRows(samples, { test: 'stroppy/tpcc-postgres@v1', use: 'smoke' })).toEqual([
    samples[0],
  ])
  expect(galleryRows(samples, { test: 'stroppy/tpch-postgres@v1' })).toEqual([])
})

it('groups the examples by use in the order of the contract, skipping empty uses', () => {
  const samples = [
    { test: 'stroppy/tpcc-postgres@v1', use: 'benchmark' },
    { test: 'stroppy/tpcc-postgres@v1', use: 'smoke' },
    { test: 'stroppy/tpcb-postgres@v1', use: 'benchmark' },
  ] as const
  expect(byUse(samples)).toEqual([
    ['smoke', [samples[1]]],
    ['benchmark', [samples[0], samples[2]]],
  ])
  expect(byUse([])).toEqual([])
})
