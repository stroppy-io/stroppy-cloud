import { describe, expect, it } from 'vitest'
import {
  formRelease,
  inputEntries,
  inputSummary,
  parseTestAddress,
  type TestAddress,
  testAddress,
} from './test-address'

const emptyAddress = (): TestAddress => ({ owner: '', name: '', line: '' })

describe('a test address', () => {
  it('is read and written back losslessly', () => {
    for (const value of ['stroppy/tpcc-postgres@v1', 'acme/check@1.2.3', 'acme/check@0.4.0-rc.2']) {
      expect(testAddress(parseTestAddress(value) ?? emptyAddress())).toBe(value)
    }
  })

  it.each([
    ['an address without a line', 'acme/check'],
    ['an address with a path after the line', 'acme/check@v0/smoke'],
    ['an owner with a dot', 'acme.io/check@v0'],
  ])('is not %s', (_name, value) => {
    expect(parseTestAddress(value)).toBeUndefined()
  })
})

describe('the release whose form the inputs follow', () => {
  it('is the newest stable release on a major line', () => {
    expect(
      formRelease(parseTestAddress('acme/check@v1') ?? emptyAddress(), { latest: '1.2.3' })
    ).toBe('1.2.3')
  })

  it('is the named release when the address pins one', () => {
    expect(
      formRelease(parseTestAddress('acme/check@1.2.0-rc.1') ?? emptyAddress(), undefined)
    ).toBe('1.2.0-rc.1')
  })

  it('is nothing before the test has a stable release', () => {
    expect(
      formRelease(parseTestAddress('acme/check@v1') ?? emptyAddress(), { latest: '' })
    ).toBeUndefined()
  })
})

describe('what a list shows of inputs', () => {
  it('names the first few and counts the rest', () => {
    expect(inputSummary({ a: 1, b: 'x', c: true, d: 4, e: 5 })).toBe('a: 1, b: x, c: true, +2')
    // A structured value (the list of runs, an object) is counted, never
    // printed as a JSON line in a cell.
    expect(inputSummary({ nested: { n: 1 } })).toBe('+1')
    expect(inputSummary({ a: 1, runs: [{ name: 'main' }, { name: 'second' }] })).toBe('a: 1, +1')
    expect(inputSummary(undefined)).toBe('')
    // Inputs and their choices read in the test's words where it has them.
    const words = new Map([
      ['inputs.database', 'Database'],
      ['inputs.database.pg-17', 'PostgreSQL 17'],
    ])
    expect(inputSummary({ database: 'pg-17', warehouses: 10 }, 3, (text) => words.get(text))).toBe(
      'Database: PostgreSQL 17, warehouses: 10'
    )
    // Every scalar input, as a chip shows it.
    expect(inputEntries({ on: true, a: 1, nested: { n: 1 }, runs: [{ name: 'main' }] })).toEqual([
      ['a', '1'],
      ['on', 'true'],
    ])
    // A list of scalars shows as its items joined; an empty list shows nothing.
    expect(
      inputEntries({ extensions: ['vector', 'pg_cron'], locality: [], mixed: ['a', { b: 1 }] })
    ).toEqual([['extensions', 'vector, pg_cron']])
    expect(inputSummary({ extensions: ['vector', 'pg_cron'] })).toBe('extensions: vector, pg_cron')
    // Whatever order the object came in.
    expect(
      inputEntries({ warehouses: 10, replicas: 0, duration: '5m' }).map(([key]) => key)
    ).toEqual(['duration', 'replicas', 'warehouses'])
    expect(inputEntries(undefined)).toEqual([])
  })
})
