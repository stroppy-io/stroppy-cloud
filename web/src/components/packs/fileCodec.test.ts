import { describe, expect, it } from 'vitest'
import {
  decodeBase64,
  decodeFiles,
  dependencyOf,
  encodeBase64,
  isTextFile,
  sha256Hex,
} from './fileCodec'

describe('file codec', () => {
  it('round-trips text with non-ASCII characters', () => {
    const text = 'load("stroppy/std@v0/stroppy.star", "stroppy")  # привет\n'
    expect(decodeBase64(encodeBase64(text))).toBe(text)
  })

  it('hashes with sha256', async () => {
    expect(await sha256Hex('abc')).toBe(
      'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad'
    )
  })

  it.each([
    ['x.star', true],
    ['locales/en.json', true],
    ['logo.png', false],
    ['README', true],
  ])('%j is text: %s', (path, text) => {
    expect(isTextFile(path)).toBe(text)
  })

  it('splits text files from binaries', () => {
    const file = { sha256: '', content: encodeBase64('x = 1\n') }
    const { texts, binaries } = decodeFiles({ 'x.star': file, 'logo.png': file })
    expect(texts).toEqual({ 'x.star': 'x = 1\n' })
    expect(Object.keys(binaries)).toEqual(['logo.png'])
  })

  it('reads a dependency out of a document path', () => {
    expect(
      dependencyOf('/packs/stroppy/std@v0/0.12.0/stroppy.star', '/packs/a/b@v0/0.1.0')
    ).toEqual({
      owner: 'stroppy',
      name: 'std',
      version: '0.12.0',
      file: 'stroppy.star',
    })
    expect(dependencyOf('/packs/a/b@v0/0.1.0/x.star', '/packs/a/b@v0/0.1.0')).toBeNull()
  })
})
