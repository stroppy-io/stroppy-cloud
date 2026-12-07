// The language client's connection to the pack language server's WebSocket
// door: the same framing the editor used before (header framing in text
// messages, the token as a subprotocol — the socket comes from
// ../lsp.ts), as the transports the client wants. The client itself does
// the initialize handshake and carries every VS Code capability, so each
// feature the server offers works.

import type {
  ConnectionConfig,
  LanguageClientConfig,
  LanguageClientConnectionRealization,
  LanguageClientConnectionSupport,
  LanguageClientError,
} from 'monaco-languageclient/lcwrapper'
import * as vscode from 'vscode'
import { BrowserMessageReader, BrowserMessageWriter } from 'vscode-jsonrpc/browser'
import type { MessageTransports } from 'vscode-languageclient/browser'
import { framed } from '../connection'
import { localizeDiagnostic } from './checks'
import type { Translate } from './manifest'

export const LANGUAGE_ID = 'starlark'

// LOCKED_LINES is the server's request for the platform's locked lines of a
// document (pipelines/pack/lsp LockedLinesRequest).
export const LOCKED_LINES = 'stroppy/lockedLines'

// LockedLine is one answer row: the 1-based line it sits before, the call
// as shown, its documentation.
export interface LockedLine {
  Line: number
  Text: string
  Doc: string
}

// LOCKED_PREFIX marks the inlay-hint form of a locked line.
const LOCKED_PREFIX = '┃ '

export function isLockedLineHint(label: string | readonly { value: string }[]): boolean {
  return typeof label === 'string' && label.startsWith(LOCKED_PREFIX)
}

// DoorRealization is the client's transport: one socket per realization,
// closed by dispose; a drop is reported to the listener and the client's
// own restart brings a new socket.
export class DoorRealization implements LanguageClientConnectionRealization {
  private socket: WebSocket | null = null
  private transports: MessageTransports | null = null

  constructor(
    private readonly connect: () => Promise<WebSocket>,
    private readonly disconnectedListener: (error?: LanguageClientError) => void
  ) {}

  getLanguageId(): string {
    return LANGUAGE_ID
  }

  getTransportLayerName(): string {
    return 'WebSocket'
  }

  async init(
    _languageId: string,
    connectionConfig: ConnectionConfig,
    support: LanguageClientConnectionSupport
  ): Promise<MessageTransports> {
    support.setDisposeResources(connectionConfig.options.disposeResources === true)
    support.setRetryConfig(connectionConfig.retryConfig)
    const socket = await this.connect()
    this.socket = socket
    socket.addEventListener('close', () => {
      if (this.socket === socket) this.disconnectedListener()
    })
    const port = framed(socket)
    this.transports = {
      reader: new BrowserMessageReader(port),
      writer: new BrowserMessageWriter(port),
    }
    return this.transports
  }

  async start(): Promise<void> {
    if (!this.transports) throw new Error('the connection was not initialized')
  }

  disconnected(error?: LanguageClientError): void {
    this.disconnectedListener(error)
  }

  restart(_count: number): void {
    this.socket?.close()
  }

  dispose(): void {
    this.socket?.close()
    this.socket = null
    this.transports = null
  }
}

// languageClientConfig is the client of one session: everything under the
// starlark language, the package folder as the workspace. The URL is the
// client's own field (its stock WebSocket realization reads it); ours
// takes the socket from the realization. The server's diagnostics reach
// the editor in the UI's words: their message is made from the code and
// the params before Monaco sees them.
export function languageClientConfig(
  realization: LanguageClientConnectionRealization,
  root: string,
  url: string,
  t: Translate
): LanguageClientConfig {
  return {
    languageId: LANGUAGE_ID,
    connection: {
      options: { $family: 'WebSocket', realization: () => realization, webSocketUrl: url },
    },
    clientOptions: {
      documentSelector: [{ language: LANGUAGE_ID }],
      workspaceFolder: { index: 0, name: 'pack', uri: vscode.Uri.file(root) },
      middleware: {
        handleDiagnostics: (_uri, diagnostics, next) => {
          for (const diagnostic of diagnostics) localizeDiagnostic(t, diagnostic)
          next(_uri, diagnostics)
        },
        // The platform's locked lines come as whole virtual lines through
        // stroppy/lockedLines (the editor's view zones); their inlay-hint
        // fallback for other clients is dropped here.
        provideInlayHints: async (document, range, token, next) =>
          (await next(document, range, token))?.filter((hint) => !isLockedLineHint(hint.label)),
      },
    },
  }
}
