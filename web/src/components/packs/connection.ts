// The language server's WebSocket door carries the protocol's header
// framing in text messages; the token travels as a subprotocol, never in
// the URL (internal/transport/wstoken). framed turns the socket into the
// MessagePort the jsonrpc browser reader and writer want.

// SocketLike is what framed needs from the door's WebSocket: the real
// socket and a test's stand-in both fit.
export type SocketLike = {
  onmessage: ((ev: MessageEvent) => void) | null
  onclose: ((ev: CloseEvent) => void) | null
  onerror: ((ev: Event) => void) | null
  addEventListener: WebSocket['addEventListener']
  send: (data: string | ArrayBufferLike | Blob | ArrayBufferView) => void
  close: () => void
}

const CR = 13
const LF = 10

// headerEnd is where the framing's blank line ends, -1 while incomplete.
function headerEnd(bytes: Uint8Array): number {
  for (let i = 0; i + 3 < bytes.length; i++) {
    if (bytes[i] === CR && bytes[i + 1] === LF && bytes[i + 2] === CR && bytes[i + 3] === LF)
      return i
  }
  return -1
}

function concat(head: Uint8Array, tail: Uint8Array): Uint8Array {
  const out = new Uint8Array(head.length + tail.length)
  out.set(head)
  out.set(tail, head.length)
  return out
}

// framed is the door's socket as the MessagePort the framing expects: the
// door carries the protocol's header framing (Content-Length, one message
// per text frame or split across frames); the reader wants whole messages.
// Content-Length counts bytes, so the buffer is bytes: a string buffer
// would wait forever on a body with Cyrillic (more bytes than characters)
// and hold back every message behind it.
export function framed(socket: SocketLike): MessagePort {
  const target = new EventTarget() as EventTarget & {
    onmessage: ((ev: MessageEvent) => void) | null
    onmessageerror: ((ev: Event) => void) | null
  }
  const encoder = new TextEncoder()
  const decoder = new TextDecoder()
  let buffer = new Uint8Array()
  target.onmessage = null
  target.onmessageerror = null
  socket.onmessage = (ev) => {
    if (typeof ev.data !== 'string') return
    buffer = concat(buffer, encoder.encode(ev.data))
    for (;;) {
      const end = headerEnd(buffer)
      if (end < 0) return
      const length = Number(
        /Content-Length: (\d+)/i.exec(decoder.decode(buffer.subarray(0, end)))?.[1]
      )
      const start = end + 4
      if (buffer.length < start + length) return
      const body = decoder.decode(buffer.subarray(start, start + length))
      buffer = buffer.slice(start + length)
      target.onmessage?.(new MessageEvent('message', { data: JSON.parse(body) }))
    }
  }
  socket.addEventListener('error', (ev) => target.dispatchEvent(new Event('error', ev)))
  socket.onclose = () => target.dispatchEvent(new Event('close'))
  return Object.assign(target, {
    postMessage(data: object | string) {
      const body = typeof data === 'string' ? data : JSON.stringify(data)
      const bytes = encoder.encode(body).length
      socket.send(`Content-Length: ${bytes}\r\n\r\n${body}`)
    },
    start() {},
    close() {
      socket.close()
    },
  }) as MessagePort
}

// LspRefused: the door refused the upgrade (no membership, a package the
// tenant cannot see, a token no longer valid); code is the WebSocket close
// code when there was one.
export class LspRefused extends Error {
  constructor(readonly code?: number) {
    super(`lsp door refused the upgrade${code === undefined ? '' : ` (close ${code})`}`)
  }
}
