import { describe, expect, it } from 'vitest'
import { base64Url, bumpManifest, nextRC, offerProtocols, PROTO } from './lsp'

describe('lsp client helpers', () => {
  it('offers the token as a subprotocol, never in the URL', () => {
    expect(PROTO).toBe('stroppy.v1')
    expect(base64Url('stc_a+b/c=')).toBe('c3RjX2ErYi9jPQ')
    expect(offerProtocols('stc_abc')).toEqual(['stroppy.v1', 'bearer.c3RjX2FiYw'])
  })

  it.each([
    ['0.1.0', '0.1.0-rc.1'],
    ['0.1.0-rc.1', '0.1.0-rc.2'],
    ['1.2.3-rc.9', '1.2.3-rc.10'],
  ])('next rc after %s is %s', (latest, expected) => {
    expect(nextRC(latest)).toBe(expected)
  })

  it('bumps the manifest version and refuses a manifest without one', () => {
    expect(bumpManifest('pack(name = "a/b", version = "0.1.0")', '0.1.0-rc.1')).toBe(
      'pack(name = "a/b", version = "0.1.0-rc.1")'
    )
    expect(() => bumpManifest('pack(name = "a/b")', '0.1.0-rc.1')).toThrow()
  })
})
