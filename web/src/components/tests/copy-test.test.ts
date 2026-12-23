import { decodeBase64, encodeBase64 } from '@helpers/base64'
import { describe, expect, it } from 'vitest'
import { copiedFiles, TEST_NAME } from './copy-test'

const file = (text: string) => ({ sha256: 'old', content: encodeBase64(text) })

describe('copiedFiles', () => {
  it('names the copy in its manifest and keeps every other file', async () => {
    const files = {
      'test.star': file('test("stroppy/tpcc-postgres", "1.4.2", inputs = [])\n'),
      'locales/en.json': file('{"title": "TPC-C"}'),
    }
    const copy = await copiedFiles(files, 'acme/tpcc')
    expect(decodeBase64(copy['test.star']?.content ?? '')).toBe(
      'test("acme/tpcc", "1.0.0", inputs = [])\n'
    )
    expect(copy['test.star']?.sha256).toMatch(/^[0-9a-f]{64}$/)
    expect(copy['locales/en.json']).toEqual(files['locales/en.json'])
  })

  it('refuses files without a manifest', async () => {
    await expect(copiedFiles({ 'x.star': file('x = 1') }, 'acme/x')).rejects.toThrow()
  })
})

describe('TEST_NAME', () => {
  it.each([
    ['tpcc-32vcpu', true],
    ['a_b', true],
    ['', false],
    ['TPCC', false],
    ['a/b', false],
    ['-a', false],
  ])('%j is allowed: %s', (name, want) => {
    expect(TEST_NAME.test(name)).toBe(want)
  })
})
