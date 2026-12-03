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

export const LANGUAGE_ID = 'starlark'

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
// takes the socket from the realization.
export function languageClientConfig(
  realization: LanguageClientConnectionRealization,
  root: string,
  url: string
): LanguageClientConfig {
  return {
    languageId: LANGUAGE_ID,
    connection: {
      options: { $family: 'WebSocket', realization: () => realization, webSocketUrl: url },
    },
    clientOptions: {
      documentSelector: [{ language: LANGUAGE_ID }],
      workspaceFolder: { index: 0, name: 'pack', uri: vscode.Uri.file(root) },
    },
  }
}
