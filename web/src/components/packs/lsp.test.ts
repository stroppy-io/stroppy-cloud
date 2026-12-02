import { describe, expect, it, vi } from 'vitest'
import { open } from './connection'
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

// The door's socket is written to only after the upgrade answered: a send on
// a connecting socket throws in every runtime.
describe('the editor connection', () => {
  class ConnectingSocket {
    static last: ConnectingSocket | undefined
    onopen: (() => void) | null = null
    onerror: (() => void) | null = null
    onclose: (() => void) | null = null
    onmessage: ((ev: { data: string }) => void) | null = null
    sent: string[] = []
    constructor(public protocols: string[]) {
      ConnectingSocket.last = this
    }
    addEventListener(type: string, cb: () => void) {
      if (type === 'open') this.onopen = cb
    }
    send(data: string) {
      this.sent.push(data)
      const body = data.slice(data.indexOf('\r\n\r\n') + 4)
      const msg = JSON.parse(body)
      const result =
        msg.method === 'initialize' ? { capabilities: {}, serverInfo: { name: 'test' } } : 'ok'
      const frame = JSON.stringify({ id: msg.id, result })
      queueMicrotask(() =>
        this.onmessage?.({ data: `Content-Length: ${Buffer.byteLength(frame)}\r\n\r\n${frame}` })
      )
    }
    close() {
      this.onclose?.()
    }
  }

  it('waits for the upgrade before the first request', async () => {
    vi.stubGlobal('WebSocket', ConnectingSocket)
    try {
      const pending = open('ws://x/door', offerProtocols('stc_abc'), () => undefined)
      const socket = ConnectingSocket.last
      if (!socket) throw new Error('no socket')
      expect(socket.sent).toEqual([])
      await new Promise((resolve) => setTimeout(resolve, 20))
      expect(socket.sent).toEqual([])
      socket.onopen?.()
      const client = await pending
      expect(socket.sent.some((m) => m.includes('"initialize"'))).toBe(true)
      client.close()
    } finally {
      vi.unstubAllGlobals()
    }
  })
})
