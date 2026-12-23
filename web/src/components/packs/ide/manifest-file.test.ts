import { describe, expect, it } from 'vitest'
import { isManifest, manifestFile, setManifestField } from './manifest-file'

const pack = 'pack(\n    name = "a/b",\n    version = "0.1.0",\n)\n'
const test =
  'load("@test", "input", "test")\n\nown = test(\n    "a/b",\n    "0.1.0",\n    inputs = [],\n)\n'

describe('manifestFile', () => {
  it.each([
    [{ 'pack.star': '', 'x.star': '' }, 'pack.star'],
    [{ 'test.star': '', 'x.star': '' }, 'test.star'],
    [{ 'x.star': '' }, undefined],
  ])('of %j is %s', (files, want) => {
    expect(manifestFile(files)).toBe(want)
  })

  it('tells a manifest from a file of the same end', () => {
    expect(isManifest('test.star')).toBe(true)
    expect(isManifest('tpcc_test.star')).toBe(false)
  })
})

describe('setManifestField', () => {
  it.each([
    ['the version of a package', pack, 'version', '0.2.0', pack.replace('0.1.0', '0.2.0')],
    ['the name of a package', pack, 'name', 'c/d', pack.replace('a/b', 'c/d')],
    ['the version of a test', test, 'version', '0.2.0', test.replace('0.1.0', '0.2.0')],
    ['the name of a test', test, 'name', 'c/d', test.replace('a/b', 'c/d')],
    [
      'a test on one line',
      'test("a/b", "1.0.0", inputs = [])',
      'version',
      '1.0.1',
      'test("a/b", "1.0.1", inputs = [])',
    ],
  ] as const)('sets %s', (_name, text, field, value, want) => {
    expect(setManifestField(text, field, value)).toBe(want)
  })

  it('refuses a manifest without the field', () => {
    expect(() => setManifestField('pack(name = "a/b")', 'version', '0.1.0')).toThrow()
  })
})
