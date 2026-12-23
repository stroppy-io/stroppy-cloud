import type { PackQuerySpec } from '@api/queries/tenant-queries'
import { describe, expect, it } from 'vitest'
import {
  addressOf,
  dimensionOptions,
  dimensionSchema,
  filterOf,
  measureKey,
  measureOptions,
  QUERY_DEFAULTS,
  querySearchSchema,
  sameSpec,
  searchOfSpec,
  specOf,
  whereOf,
  withFilter,
} from './query-model'

const spec: PackQuerySpec = {
  measure: 'tps',
  test: 'smoke',
  aggregate: 'median',
  window: '30d',
  rows: ['input.warehouses', 'label.tx'],
  where: { provider: ['yc', 'aws'], 'input.warehouses': ['10'] },
}

describe('the address of a query', () => {
  it('carries a spec and reads it back', () => {
    const search = searchOfSpec('5b0d7c4e-0000-4000-8000-000000000001', spec)
    expect(search).toEqual({
      id: '5b0d7c4e-0000-4000-8000-000000000001',
      measure: 'tps',
      test: 'smoke',
      aggregate: 'median',
      window: '30d',
      rows: ['input.warehouses', 'label.tx'],
      filter: ['provider:yc,aws', 'input.warehouses:10'],
    })
    expect(specOf(querySearchSchema.parse(search))).toEqual(spec)
    expect(sameSpec(search, spec)).toBe(true)
    expect(sameSpec({ ...search, window: '7d' }, spec)).toBe(false)
  })

  it('reads a list the address writes as one text', () => {
    const search = querySearchSchema.parse({
      measure: 'tps',
      rows: 'provider,nope!',
      filter: 'provider:yc',
    })
    expect(search.rows).toEqual(['provider'])
    expect(search.filter).toEqual(['provider:yc'])
    // An empty list is no parameter.
    expect(addressOf({ measure: 'tps', rows: [], filter: [] })).toEqual({
      measure: 'tps',
      rows: undefined,
      filter: undefined,
    })
  })

  it('names no spec while no measure is chosen', () => {
    const search = querySearchSchema.parse({})
    expect(search).toEqual({ aggregate: 'best', window: '30d', rows: [], filter: [] })
    expect(QUERY_DEFAULTS).toEqual(search)
    expect(specOf(search)).toBeUndefined()
    // A bare spec carries no empty test, columns or filters.
    expect(specOf({ ...search, measure: 'tps', rows: [], filter: [] })).toEqual({
      measure: 'tps',
      aggregate: 'best',
      window: '30d',
    })
  })

  it('reads what the address carries and drops what it does not', () => {
    const search = querySearchSchema.parse({
      measure: 'T ps',
      aggregate: 'sum',
      window: '2h',
      rows: ['nope!', 'provider'],
      filter: ['provider:yc', 'broken', ':x'],
    })
    expect(search.measure).toBeUndefined()
    expect(search).toMatchObject({ aggregate: 'best', window: '30d', rows: ['provider'] })
    expect(search.filter).toEqual(['provider:yc'])
    expect(dimensionSchema.safeParse('input.warehouses').success).toBe(true)
    expect(dimensionSchema.safeParse('other.warehouses').success).toBe(false)
    expect(dimensionSchema.safeParse('class').success).toBe(true)
  })
})

describe('filters', () => {
  it('split and join', () => {
    expect(whereOf(['provider:yc,aws', 'input.warehouses:10', 'x:'])).toEqual({
      provider: ['yc', 'aws'],
      'input.warehouses': ['10'],
    })
    expect(filterOf('provider', ['yc', 'aws'])).toBe('provider:yc,aws')
  })

  it('persists a draft filter without restricting the request', () => {
    const search = querySearchSchema.parse({ measure: 'tps', filter: ['class:s'] })
    const next = querySearchSchema.parse(withFilter(search, { dimension: 'provider', values: [] }))
    expect(next.filter).toEqual(['class:s', 'provider:'])
    expect(specOf(next)?.where).toEqual({ class: ['s'] })
  })

  it('changes a dimension without keeping the previous filter', () => {
    const search = querySearchSchema.parse({ measure: 'tps', filter: ['provider:yc', 'class:s'] })
    expect(withFilter(search, { dimension: 'region', values: [] }, 'provider').filter).toEqual([
      'region:',
      'class:s',
    ])
  })

  it('keeps grouping and filters when changing only the aggregate', () => {
    const search = querySearchSchema.parse({ rows: ['provider'], filter: ['provider:yc'] })
    expect(
      querySearchSchema.parse({ ...search, ...addressOf({ aggregate: 'median' }) })
    ).toMatchObject({
      rows: ['provider'],
      filter: ['provider:yc'],
      aggregate: 'median',
    })
  })

  it('round-trips a label containing a comma and percent sign', () => {
    const withLabel: PackQuerySpec = { ...spec, where: { 'label.tx': ['read, write', '90%'] } }
    expect(specOf(querySearchSchema.parse(searchOfSpec(undefined, withLabel)))).toEqual(withLabel)
  })

  it('keeps only one row per dimension from a pasted URL', () => {
    const search = querySearchSchema.parse({ filter: ['provider:yc', 'provider:aws', 'class:s'] })
    expect(search.filter).toEqual(['provider:yc', 'class:s'])
  })

  it('preserves multiple values in a single filter parameter', () => {
    const search = querySearchSchema.parse({ measure: 'tps', filter: 'provider:yc,aws' })
    expect(specOf(search)?.where).toEqual({ provider: ['yc', 'aws'] })
  })
})

describe('the choice of the builder', () => {
  it('names a measure with its test', () => {
    const options = measureOptions(
      [
        { measure: 'tps', test: 'acme/x', rows: 3, version: '0.1.0' },
        { measure: 'latency', test: 'acme/y', rows: 1, version: '0.2.0' },
      ],
      new Map([
        [
          'acme/x@0.1.0',
          new Map([
            ['title', 'Smoke check'],
            ['measures.tps', 'Rate'],
          ]),
        ],
      ])
    )
    expect(options.map((option) => option.value)).toEqual(['tps@acme/x', 'latency@acme/y'])
    // The release's words name the measure and the test; without them, the keys.
    expect(options.map((option) => option.label)).toEqual([
      'Smoke check · Rate',
      'acme/y · latency',
    ])
    expect(options[0]?.words).toEqual({ measure: 'Rate', test: 'Smoke check' })
    expect(measureKey({ measure: 'tps', test: 'acme/x' })).toBe('tps@acme/x')
  })

  it('offers the facts, the labels and the inputs of a measure', () => {
    expect(dimensionOptions({ inputs: ['warehouses'], labels: ['tx'] })).toEqual([
      ...['test', 'version', 'class', 'hardware', 'origin', 'provider', 'region'].map((value) => ({
        value,
        group: 'platform',
      })),
      { value: 'label.tx', group: 'label' },
      { value: 'input.warehouses', group: 'input' },
    ])
    expect(dimensionOptions(undefined)).toHaveLength(7)
  })
})
