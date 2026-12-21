import { describe, expect, it } from 'vitest'
import {
  bindingOf,
  canonical,
  emptyDraft,
  patchEntry,
  readPresetDocument,
  renameEntry,
  sameWrite,
  validationInput,
  writeOf,
} from './preset-model'

describe('a preset draft', () => {
  it('writes only what is set', () => {
    expect(writeOf(emptyDraft)).toEqual({ name: '', test: '', inputs: {} })
    expect(
      writeOf({
        ...emptyDraft,
        name: '  nightly  ',
        description: '  ',
        test: 'acme/check@v1/smoke',
        profile: 'profile-1',
        inputs: { warehouses: 10 },
      })
    ).toEqual({
      name: 'nightly',
      test: 'acme/check@v1/smoke',
      inputs: { warehouses: 10 },
      provider_profile_id: 'profile-1',
    })
  })

  it('is the same as the stored one whatever the order of the keys', () => {
    const written = { name: 'nightly', test: 'acme/check@v1/smoke', inputs: { a: 1, b: 'two' } }
    const stored = { test: 'acme/check@v1/smoke', name: 'nightly', inputs: { b: 'two', a: 1 } }
    expect(sameWrite(written, stored)).toBe(true)
    expect(sameWrite(written, { ...stored, inputs: { a: 1, b: 'three' } })).toBe(false)
    expect(sameWrite(written, undefined)).toBe(false)
    expect(canonical({ b: [2, { d: 1, c: 2 }], a: 1 })).toBe('{"a":1,"b":[2,{"c":2,"d":1}]}')
  })
})

describe('keyed lists of the binding editor', () => {
  const entries: [string, number][] = [
    ['a', 1],
    ['b', 2],
  ]

  it('are patched and renamed without changing the rest', () => {
    expect(patchEntry(entries, 'b', 3)).toEqual({ a: 1, b: 3 })
    expect(patchEntry(entries, 'b', undefined)).toEqual({ a: 1 })
    expect(patchEntry(entries, 'c', 4)).toEqual({ a: 1, b: 2, c: 4 })
    expect(renameEntry(entries, 'a', 'z')).toEqual({ z: 1, b: 2 })
  })
})

describe('a binding', () => {
  it('carries only the parts that are set', () => {
    expect(bindingOf({})).toEqual({})
    expect(
      bindingOf({
        machines: {},
        stands: { db: { stand: 'lab', machines: ['pg-1'] } },
        external: { s3: { endpoint: 'https://s3' } },
      })
    ).toEqual({
      stands: { db: { stand: 'lab', machines: ['pg-1'] } },
      external: { s3: { endpoint: 'https://s3' } },
    })
  })
})

it('checks launch fields, never the saved name or description', () => {
  const input = {
    test: 'a/b@v0/t',
    inputs: { size: 1 },
    provider_profile_id: 'p',
    bind: {},
    run_timeout: '36h',
  }
  expect(validationInput({ ...input, name: 'a', description: 'b' })).toEqual(input)
  expect(validationInput(undefined)).toBeUndefined()
})

describe('a preset document', () => {
  const example = `api_version: stroppy.io/v1
kind: Preset
metadata:
  name: nightly tpc-c
spec:
  test: stroppy/postgres-tpcc@v0/tpcc
  inputs: { warehouses: 100 }
  provider_profile: yc`

  it('reads a document in YAML or JSON', () => {
    const read = readPresetDocument(example)
    expect(read.ok && read.document.metadata?.name).toBe('nightly tpc-c')
    expect(read.ok && read.document.spec.inputs).toEqual({ warehouses: 100 })
    expect(
      readPresetDocument(JSON.stringify({ kind: 'Preset', spec: { test: 'a/b@v0/c' } })).ok
    ).toBe(true)
  })

  it.each([
    ['empty', '  ', 'empty'],
    ['broken JSON', '{"kind": ', 'syntax'],
    ['another kind', 'kind: Matrix\nspec: {}', 'shape'],
  ])('refuses %s as a value, never a throw', (_, text, reason) => {
    const read = readPresetDocument(text)
    expect(read.ok).toBe(false)
    expect(!read.ok && read.reason).toBe(reason)
  })
})
