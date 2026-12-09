import { describe, expect, it } from 'vitest'
import { examplesSearchSchema, galleryRows, USES } from './example-model'

describe('the address of the gallery', () => {
  it('carries a use, an engine and a tenant', () => {
    expect(examplesSearchSchema.parse({ use: 'smoke', db: 'postgres', tenant: 'demo' })).toEqual({
      use: 'smoke',
      db: 'postgres',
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

it('filters the package examples that exist, rather than catalog aliases', () => {
  const samples = [
    { db_kind: 'postgres', use: 'smoke' },
    { db_kind: 'postgres', use: 'benchmark' },
    { db_kind: 'mysql', use: 'smoke' },
  ] as const
  expect(galleryRows(samples, { db: 'postgres', use: 'smoke' })).toEqual([samples[0]])
  expect(galleryRows(samples, { db: 'ydb' })).toEqual([])
})
