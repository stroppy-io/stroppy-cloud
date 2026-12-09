import { describe, expect, it } from 'vitest'
import { examplesSearchSchema, galleryRows, USES } from './example-model'

describe('the address of the gallery', () => {
  it('carries a use, a package and a tenant', () => {
    expect(
      examplesSearchSchema.parse({ use: 'smoke', pack: 'stroppy/postgres', tenant: 'demo' })
    ).toEqual({
      use: 'smoke',
      pack: 'stroppy/postgres',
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

it('filters the examples of one package', () => {
  const samples = [
    { pack: 'stroppy/postgres', use: 'smoke' },
    { pack: 'stroppy/postgres', use: 'benchmark' },
    { pack: 'stroppy/mysql', use: 'smoke' },
  ] as const
  expect(galleryRows(samples, { pack: 'stroppy/postgres', use: 'smoke' })).toEqual([samples[0]])
  expect(galleryRows(samples, { pack: 'stroppy/ydb' })).toEqual([])
})
