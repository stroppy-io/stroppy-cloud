import { describe, expect, it } from 'vitest'
import { base64Url, nextRC, offerProtocols, PROTO } from './lsp'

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
})
