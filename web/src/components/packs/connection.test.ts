import { describe, expect, it, vi } from 'vitest'
import { framed, type SocketLike } from './connection'

const encoder = new TextEncoder()

// frame is one message as the door's wire carries it: the byte length, then
// the body.
const frame = (body: string) => `Content-Length: ${encoder.encode(body).length}\r\n\r\n${body}`

const answer = (id: number, text: string) =>
  JSON.stringify({ jsonrpc: '2.0', id, result: { text } })

// pair is a socket stand-in with framed on it; got collects what the port
// delivered.
function pair() {
  const socket: SocketLike = {
    onmessage: null,
    onclose: null,
    onerror: null,
    addEventListener: vi.fn(),
    send: vi.fn(),
    close: vi.fn(),
  }
  const port = framed(socket)
  const got: unknown[] = []
  port.onmessage = (ev) => got.push(ev.data)
  return { socket, port, got }
}

const deliver = (socket: SocketLike, data: string) =>
  socket.onmessage?.(new MessageEvent('message', { data }))

describe('framed', () => {
  it('delivers a message split across two frames', () => {
    const { socket, got } = pair()
    const whole = frame(answer(1, 'one'))
    const cut = whole.length - 7

    deliver(socket, whole.slice(0, cut))
    expect(got).toEqual([])

    deliver(socket, whole.slice(cut))
    expect(got).toEqual([{ jsonrpc: '2.0', id: 1, result: { text: 'one' } }])
  })

  it('delivers two messages arriving in one frame', () => {
    const { socket, got } = pair()

    deliver(socket, frame(answer(1, 'one')) + frame(answer(2, 'two')))

    expect(got).toEqual([
      { jsonrpc: '2.0', id: 1, result: { text: 'one' } },
      { jsonrpc: '2.0', id: 2, result: { text: 'two' } },
    ])
  })

  it('delivers the message after one with Cyrillic, whose bytes outnumber its characters', () => {
    const { socket, got } = pair()

    deliver(socket, frame(answer(1, 'привет')) + frame(answer(2, 'two')))

    expect(got).toEqual([
      { jsonrpc: '2.0', id: 1, result: { text: 'привет' } },
      { jsonrpc: '2.0', id: 2, result: { text: 'two' } },
    ])
  })

  it('delivers a Cyrillic message split inside a character', () => {
    const { socket, got } = pair()
    const whole = frame(answer(1, 'привет'))
    const inside = whole.indexOf('п') + 1

    deliver(socket, whole.slice(0, inside))
    deliver(socket, whole.slice(inside))

    expect(got).toEqual([{ jsonrpc: '2.0', id: 1, result: { text: 'привет' } }])
  })

  it('writes the byte length of an outgoing body', () => {
    const { socket, port } = pair()
    const body = JSON.stringify({ text: 'привет' })

    expect(encoder.encode(body).length).toBe(23)

    port.postMessage(body)

    expect(socket.send).toHaveBeenCalledWith(`Content-Length: 23\r\n\r\n${body}`)
  })
})
