import { describe, expect, it, vi } from 'vitest'
import {
  base64Url,
  bumpManifest,
  nextRC,
  openLsp,
  toLspPosition,
  utf8Length,
  utf16Column,
} from './lsp'

// A fake door: the handshake answered over the real framing.
class FakeSocket {
  static last: FakeSocket
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  onclose: (() => void) | null = null
  onmessage: ((ev: { data: string }) => void) | null = null
  sent: string[] = []
  protocols: string[]
  constructor(_url: string, protocols: string[]) {
    this.protocols = protocols
    FakeSocket.last = this
    queueMicrotask(() => this.onopen?.())
  }
  send(data: string) {
    this.sent.push(data)
    const body = data.slice(data.indexOf('\r\n\r\n') + 4)
    const msg = JSON.parse(body)
    if (msg.method === 'initialized') return
    const result =
      msg.method === 'initialize' ? { capabilities: {}, serverInfo: { name: 'test' } } : 'ok'
    this.reply({ id: msg.id, result })
  }
  reply(response: object) {
    const body = JSON.stringify(response)
    queueMicrotask(() =>
      this.onmessage?.({ data: `Content-Length: ${Buffer.byteLength(body)}\r\n\r\n${body}` })
    )
  }
  close() {
    this.onclose?.()
  }
}

describe('lsp client', () => {
  it('completes the handshake over the header framing', async () => {
    vi.stubGlobal('WebSocket', FakeSocket)
    try {
      const conn = await openLsp('ws://x/door', 'stc_abc')
      expect(conn.status).toBe('open')
      expect(FakeSocket.last.protocols).toEqual(['stroppy.v1', 'bearer.c3RjX2FiYw'])
      expect(
        await conn.connection.sendRequest('workspace/executeCommand', {
          command: 'c',
          arguments: [],
        })
      ).toBe('ok')
      conn.close()
      expect(conn.status).toBe('closed')
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('encodes the token URL-safe without padding', () => {
    expect(base64Url('stc_a+b/c=')).toBe('c3RjX2ErYi9jPQ')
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

  it.each([
    ['x = 1', 2, 1],
    ['привет = 1', 2, 2],
    ['a = "日本"', 8, 11],
  ])('on %j column %i is UTF-8 byte %i', (line, column, expected) => {
    expect(toLspPosition(line, 1, column).character).toBe(expected)
    expect(utf16Column(line, expected)).toBe(column)
  })

  it('measures a line in bytes', () => {
    expect(utf8Length('abc')).toBe(3)
    expect(utf8Length('байты')).toBe(10)
  })
})
