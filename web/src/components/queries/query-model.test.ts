import type { PackQuerySpec } from '@api/queries/tenant-queries'
import { describe, expect, it } from 'vitest'
import {
  addressOf,
  dimensionOptions,
  dimensionSchema,
  filterOf,
  measureKey,
  measureOptions,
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

  it('are replaced by dimension and gone without values', () => {
    const search = querySearchSchema.parse({ measure: 'tps', filter: ['provider:yc', 'class:s'] })
    expect(withFilter(search, { dimension: 'provider', values: ['aws'] }).filter).toEqual([
      'class:s',
      'provider:aws',
    ])
    expect(withFilter(search, { dimension: 'provider', values: [] }).filter).toEqual(['class:s'])
  })
})

describe('the choice of the builder', () => {
  it('names a measure with its test', () => {
    const options = measureOptions([
      { measure: 'tps', test: 'smoke', rows: 3 },
      { measure: 'latency', test: 'load', rows: 1 },
    ])
    expect(options.map((option) => option.value)).toEqual(['tps@smoke', 'latency@load'])
    expect(measureKey({ measure: 'tps', test: 'smoke' })).toBe('tps@smoke')
  })

  it('offers the facts, the labels and the inputs of a measure', () => {
    expect(dimensionOptions({ inputs: ['warehouses'], labels: ['tx'] })).toEqual([
      ...['test', 'pack', 'version', 'class', 'hardware', 'origin', 'provider', 'region'].map(
        (value) => ({ value, group: 'platform' })
      ),
      { value: 'label.tx', group: 'label' },
      { value: 'input.warehouses', group: 'input' },
    ])
    expect(dimensionOptions(undefined)).toHaveLength(8)
  })
})
