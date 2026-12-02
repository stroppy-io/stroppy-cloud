// The protocol connection over the WebSocket door: the door carries the
// protocol's header framing in text messages, the jsonrpc browser reader
// wants whole messages; the token travels as a subprotocol, never in the
// URL (internal/transport/wstoken).

import { BrowserMessageReader, BrowserMessageWriter } from 'vscode-jsonrpc/browser'
import { createProtocolConnection, type ProtocolConnection } from 'vscode-languageserver-protocol'

export type EditorStatus = 'connecting' | 'open' | 'closed'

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
      const bytes = new TextEncoder().encode(body).length
      socket.send(`Content-Length: ${bytes}\r\n\r\n${body}`)
    },
    start() {},
    close() {
      socket.close()
    },
  }) as MessagePort
}

export interface PackClient {
  connection: ProtocolConnection
  close(): void
}

// LspRefused: the door refused the upgrade (no membership, a package the
// tenant cannot see).
export class LspRefused extends Error {
  constructor() {
    super('lsp door refused the upgrade')
  }
}

// connect opens the door with the offered subprotocols (the token never
// travels in the URL) and starts the protocol connection over it. A refused
// upgrade or a closed socket is reported through onStatus.
export async function open(
  url: string,
  protocols: string[],
  onStatus: (status: EditorStatus) => void
): Promise<PackClient> {
  const socket = new WebSocket(url, protocols)
  const port = framed(socket)
  // Nothing goes out before the upgrade answers: a send on a connecting
  // socket throws (the browser and Node alike).
  await new Promise<void>((resolve, reject) => {
    socket.addEventListener('open', () => resolve())
    socket.addEventListener('error', () => reject(new LspRefused()))
  })

  const connection = createProtocolConnection(
    new BrowserMessageReader(port),
    new BrowserMessageWriter(port)
  )
  connection.onError(([error]) => {
    if (error) onStatus('closed')
  })
  connection.onClose(() => onStatus('closed'))
  socket.onerror = () => onStatus('closed')
  onStatus('connecting')
  connection.listen()
  await connection.sendRequest('initialize', { capabilities: CLIENT_CAPABILITIES })
  await connection.sendNotification('initialized', {})
  onStatus('open')

  return {
    connection,
    close: () => {
      onStatus('closed')
      connection.dispose()
      socket.close()
    },
  }
}

// TOKEN_TYPES is the server's legend, in its order.
export const TOKEN_TYPES = [
  'keyword',
  'string',
  'number',
  'comment',
  'function',
  'method',
  'variable',
  'parameter',
  'property',
  'builtin',
  'operator',
  'type',
] as const

// CLIENT_CAPABILITIES is what the editor supports: everything the server
// offers that this Monaco has a provider for, in the protocol's default
// position encoding (UTF-16).
const CLIENT_CAPABILITIES = {
  textDocument: {
    publishDiagnostics: {
      relatedInformation: true,
      versionSupport: false,
      codeDescriptionSupport: true,
      dataSupport: false,
    },
    hover: { contentFormat: ['markdown', 'plaintext'] },
    completion: {
      completionItem: {
        documentationFormat: ['markdown', 'plaintext'],
        snippetSupport: true,
        additionalTextEdits: true,
        insertReplaceSupport: true,
      },
    },
    signatureHelp: { signatureInformation: { documentationFormat: ['markdown', 'plaintext'] } },
    definition: { linkSupport: true },
    typeDefinition: { linkSupport: true },
    references: {},
    documentHighlight: {},
    documentSymbol: { hierarchicalDocumentSymbolSupport: true },
    codeAction: {
      codeActionLiteralSupport: { codeActionKind: { valueSet: ['quickfix', 'refactor'] } },
      isPreferredSupport: true,
    },
    rename: { prepareSupport: true },
    foldingRange: {},
    selectionRange: {},
    semanticTokens: {
      requests: { full: true, range: true },
      tokenTypes: TOKEN_TYPES,
      tokenModifiers: [],
      formats: ['relative'],
    },
    inlayHint: {},
    codeLens: {},
    documentLink: {},
  },
}
