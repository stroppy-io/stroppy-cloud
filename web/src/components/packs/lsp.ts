// The language server's client half: the protocol connection over the
// WebSocket door, and the text conversions the server needs.
//
// The door (internal/transport/lsp) carries the LSP header framing in text
// messages; vscode-jsonrpc's browser reader and writer do the framing once
// the socket is shaped like a MessagePort. The server measures columns in
// UTF-8 bytes (positionEncoding utf-8, what the Starlark parser counts);
// Monaco in UTF-16 code units — every boundary converts with the line's text.
//
// The protocol's root export is its platform-neutral core; the browser
// reader and writer come from vscode-jsonrpc's browser build (exported under
// the `browser` condition only, aliased to the file in vite.config.ts).

import { BrowserMessageReader, BrowserMessageWriter } from 'vscode-jsonrpc/browser'
import type { ProtocolConnection } from 'vscode-languageserver-protocol'
import { createProtocolConnection } from 'vscode-languageserver-protocol'

export type LspStatus = 'connecting' | 'open' | 'closed'

export interface LspConnection {
  readonly connection: ProtocolConnection
  readonly status: LspStatus
  onStatus(cb: (s: LspStatus) => void): () => void
  close(): void
}

// LspRefused: the door answered before the upgrade (no membership, a package
// the tenant cannot see). The browser hides the status from a WebSocket
// caller; the page's files query carries the same rule with a problem body.
export class LspRefused extends Error {
  constructor() {
    super('lsp door refused the upgrade')
  }
}

// SocketPort is a WebSocket as the MessagePort the framing expects. The
// door carries the protocol's header framing (Content-Length, one message
// per text frame or split across frames); the jsonrpc browser reader wants
// whole messages, so the port frames what goes out and deframes what comes.
class SocketPort extends EventTarget implements MessagePort {
  onmessage: ((ev: MessageEvent) => void) | null = null
  onmessageerror: ((ev: Event) => void) | null = null
  private buffer = ''

  constructor(private readonly socket: WebSocket) {
    super()
    socket.onmessage = (ev) => {
      if (typeof ev.data !== 'string') return
      this.buffer += ev.data
      for (const message of takeMessages(() => this.buffer)) {
        this.buffer = this.buffer.slice(message.length + headerOf(message).length)
        this.onmessage?.call(this, new MessageEvent('message', { data: JSON.parse(message) }))
      }
    }
    socket.onerror = (ev) => this.dispatchEvent(new Event('error', ev))
    socket.onclose = () => this.dispatchEvent(new Event('close'))
  }

  postMessage(data: object | string) {
    const body = typeof data === 'string' ? data : JSON.stringify(data)
    this.socket.send(headerOf(body) + body)
  }

  start() {}

  close() {
    this.socket.close()
  }
}

// headerOf is the Content-Length header of a message body.
function headerOf(body: string): string {
  const bytes = new TextEncoder().encode(body).length
  return `Content-Length: ${bytes}\r\n\r\n`
}

// takeMessages yields the complete message bodies at the front of the buffer.
function* takeMessages(buffer: () => string): Generator<string> {
  while (true) {
    const data = buffer()
    const end = data.indexOf('\r\n\r\n')
    if (end < 0) return
    const length = Number(/Content-Length: (\d+)/i.exec(data.slice(0, end))?.[1])
    const start = end + 4
    if (data.length < start + length) return
    yield data.slice(start, start + length)
  }
}

// openLsp connects to the door and completes the handshake. A closed socket
// stays closed (the page offers a reload: a session is bound to one package
// version, a reconnect is a new page).
export async function openLsp(url: string, token: string): Promise<LspConnection> {
  const socket = await dial(url, [PROTO, `bearer.${base64Url(token)}`])
  const port = new SocketPort(socket)
  const connection = createProtocolConnection(
    new BrowserMessageReader(port),
    new BrowserMessageWriter(port)
  )
  let status: LspStatus = 'connecting'
  const cbs = new Set<(s: LspStatus) => void>()
  const set = (s: LspStatus) => {
    status = s
    for (const cb of cbs) cb(s)
  }

  connection.onClose(() => set('closed'))
  connection.listen()
  connection.onError(([err]) => {
    if (err) set('closed')
  })

  await connection.sendRequest('initialize', { capabilities: CLIENT_CAPABILITIES })
  await connection.sendNotification('initialized', {})
  set('open')

  return {
    connection,
    get status() {
      return status
    },
    onStatus(cb) {
      cbs.add(cb)
      return () => {
        cbs.delete(cb)
      }
    },
    close() {
      set('closed')
      connection.dispose()
      socket.close()
    },
  }
}

// The server's legend, in its order: a token's type index is into it.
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

const CLIENT_CAPABILITIES = {
  textDocument: {
    publishDiagnostics: { relatedInformation: true },
    hover: { contentFormat: ['markdown', 'plaintext'] },
    completion: { completionItem: { documentationFormat: ['markdown', 'plaintext'] } },
    signatureHelp: { signatureInformation: { documentationFormat: ['markdown', 'plaintext'] } },
    semanticTokens: { requests: { full: true }, tokenTypes: TOKEN_TYPES, tokenModifiers: [] },
    inlayHint: {},
    codeLens: {},
    formatting: {},
    rename: { prepareSupport: true },
  },
  general: { positionEncodings: ['utf-8'] },
}

// dial opens the socket offering the door's protocol and the token as a
// subprotocol: the token never enters the URL (proxy logs, browser history).
function dial(url: string, protocols: string[]): Promise<WebSocket> {
  return new Promise((resolve, reject) => {
    const socket = new WebSocket(url, protocols)
    socket.onopen = () => resolve(socket)
    socket.onerror = () => reject(new LspRefused())
  })
}

// toLspPosition converts Monaco's 1-based line and UTF-16 column to the
// server's 0-based line and UTF-8 column.
export function toLspPosition(line: string, lineNumber: number, column: number) {
  const prefix = line.slice(0, Math.max(0, column - 1))
  return { line: lineNumber - 1, character: utf8Length(prefix) }
}

// fromLspPosition converts the server's 0-based line and UTF-8 column on a
// line to Monaco's 1-based ones.
export function fromLspPosition(line: string, position: { line: number; character: number }) {
  return { lineNumber: position.line + 1, column: utf16Column(line, position.character) }
}

// PROTO is the door's subprotocol: the one name the server echoes back.
export const PROTO = 'stroppy.v1'

// base64Url is base64 without padding, URL-safe: a subprotocol entry.
export function base64Url(text: string): string {
  const bytes = new TextEncoder().encode(text)
  let binary = ''
  for (let i = 0; i < bytes.length; i += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
  }
  return btoa(binary).replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, '')
}

export function utf8Length(text: string): number {
  return new TextEncoder().encode(text).length
}

// utf16Column is the 1-based Monaco column of a UTF-8 byte offset on a line.
export function utf16Column(line: string, byteOffset: number): number {
  let units = 0
  let seen = 0
  for (const ch of line) {
    if (seen >= byteOffset) break
    seen += utf8Length(ch)
    units += ch.length
  }
  return Math.min(units + 1, line.length + 1)
}

// nextRC is the version after `latest` on the rc line: the next rc of the
// same X.Y.Z when latest is an rc, the first rc of latest otherwise.
export function nextRC(latest: string): string {
  const m = /^(\d+\.\d+\.\d+)-rc\.(\d+)$/.exec(latest)
  return m?.[1] && m[2] ? `${m[1]}-rc.${Number(m[2]) + 1}` : `${latest}-rc.1`
}

// bumpManifest rewrites the version field of pack(...) in pack.star.
export function bumpManifest(packStar: string, version: string): string {
  const m = /\bversion\s*=\s*"([^"]*)"/.exec(packStar)
  if (!m) throw new Error('pack.star has no version field')
  return `${packStar.slice(0, m.index)}version = "${version}"${packStar.slice(m.index + m[0].length)}`
}
