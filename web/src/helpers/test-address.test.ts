import type { PackPackage } from '@api/queries/packs'
import { describe, expect, it } from 'vitest'
import {
  formRelease,
  inputEntries,
  inputSummary,
  parseTestAddress,
  type TestAddress,
  testAddress,
} from './test-address'

const emptyAddress = (): TestAddress => ({ owner: '', name: '', line: '', key: '' })

describe('a test address', () => {
  it('is read and written back losslessly', () => {
    for (const value of [
      'stroppy/postgres-tpcc@v0/tpcc',
      'acme/check@1.2.3/smoke',
      'acme/check@0.4.0-rc.2/smoke',
      'stroppy/std@v1/parity',
    ]) {
      expect(testAddress(parseTestAddress(value) ?? emptyAddress())).toBe(value)
    }
  })

  it.each([
    ['no line', 'acme/check/smoke'],
    ['no key', 'acme/check@v0'],
    ['a key that starts with a digit', 'acme/check@v0/1smoke'],
    ['an owner with a dot', 'acme.io/check@v0/smoke'],
  ])('is not %s', (_name, value) => {
    expect(parseTestAddress(value)).toBeUndefined()
  })
})

describe('the release whose form the inputs follow', () => {
  const pkg: PackPackage = {
    owner: 'acme',
    name: 'check',
    scope: 'tenant',
    latest: '1.2.3',
    versions: [],
  }

  it('is the newest stable release on a major line', () => {
    expect(formRelease(parseTestAddress('acme/check@v1/smoke') ?? emptyAddress(), pkg)).toBe(
      '1.2.3'
    )
  })

  it('is the named release when the address pins one', () => {
    expect(
      formRelease(parseTestAddress('acme/check@1.2.0-rc.1/smoke') ?? emptyAddress(), undefined)
    ).toBe('1.2.0-rc.1')
  })

  it('is nothing before the package has a stable release', () => {
    expect(
      formRelease(parseTestAddress('acme/check@v1/smoke') ?? emptyAddress(), { ...pkg, latest: '' })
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
    // Inputs are named by the package's words where a reader gives them.
    expect(inputSummary({ warehouses: 10 }, 3, (key) => `${key.toUpperCase()}!`)).toBe(
      'WAREHOUSES!: 10'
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
