import { readdirSync, readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { asValues, changedFields, evalWhen, parseSchema, type SchemaField } from './engine'

const vus: SchemaField = { name: 'vus', int64: { default: '8' } }
const runs: SchemaField = { name: 'runs', list: {} }

describe('changedFields', () => {
  it.each([
    ['every value at its schema default', { vus: 8, runs: [] }, undefined, []],
    ['a value off its schema default', { vus: 16, runs: [] }, undefined, ['vus']],
    ['a list at the default the input starts with', { vus: 8, runs: [1] }, { runs: [1] }, []],
    [
      'a list off the default the input starts with',
      { vus: 8, runs: [2] },
      { runs: [1] },
      ['runs'],
    ],
    [
      'a list without a given default against the empty one',
      { vus: 8, runs: [1] },
      undefined,
      ['runs'],
    ],
  ])('%s', (_, values, defaults, changed) => {
    expect(changedFields([vus, runs], values, defaults).map((f) => f.name)).toEqual(changed)
  })
})

describe('parseSchema', () => {
  it('reads a schemapb descriptor', () => {
    expect(parseSchema({ fields: [{ name: 'zone', string: { default: 'a' } }] })).toEqual({
      fields: [{ name: 'zone', string: { default: 'a' } }],
    })
  })
  it('reads a list whose item has no name', () => {
    const raw = { fields: [{ name: 'zones', list: { items: [{ string: { pattern: 'a' } }] } }] }
    expect(parseSchema(raw)?.fields[0]?.list?.items?.[0]?.string?.pattern).toBe('a')
  })
  it.each([
    ['no fields', {}],
    ['a field of the wrong shape', { fields: [{ name: 1 }] }],
    ['not an object', 'schema'],
  ])('refuses %s', (_, raw) => {
    expect(parseSchema(raw)).toBeUndefined()
  })
})

describe('asValues', () => {
  it.each([
    ['an object', { a: 1 }, { a: 1 }],
    ['nothing', undefined, {}],
    ['a list', [1], {}],
    ['a scalar', 'x', {}],
  ])('reads %s', (_, raw, values) => {
    expect(asValues(raw)).toEqual(values)
  })
})

// Every schema the server exports reaches the form: none is refused at the
// boundary for a shape the form renderer knows.
const exported = readdirSync('src/schemas').filter((file) => file.endsWith('.json'))
describe('the exported schemas', () => {
  it.each(exported)('%s parses', (file) => {
    expect(parseSchema(JSON.parse(readFileSync(`src/schemas/${file}`, 'utf8')))).toBeDefined()
  })
})

describe('evalWhen compares as the schema coerces', () => {
  it.each([
    ['a number to its text', 'vus == 3', { vus: '3' }, true],
    ['a number to another', 'vus == 4', { vus: 3 }, false],
    ['texts', "mode == 'ha'", { mode: 'ha' }, true],
    ['a missing value to null', 'mode == null', {}, true],
    ['a set value to null', 'mode != null', { mode: 'ha' }, true],
    ['a flag to true', 'ha == true', { ha: true }, true],
    ['a text flag to true', 'ha == true', { ha: 'true' }, false],
    ['one of a list', "root.db in ['external', 'own-image']", { db: 'own-image' }, true],
    ['none of a list', "root.db in ['external', 'own-image']", { db: 'mysql' }, false],
    ['a number among texts', 'root.vus in [1, 3]', { vus: '3' }, true],
    ['nothing in an empty list', 'root.db in []', { db: 'mysql' }, false],
    ['not one of a list', "!(root.db in ['mysql']) && root.vus > 1", { db: 'pg', vus: 2 }, true],
  ])('%s', (_, expr, values, result) => {
    expect(evalWhen(expr, values)).toBe(result)
  })
})
