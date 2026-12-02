// Starlark in the web editor: the design system's Monaco (the one the whole
// app ships) with every language feature it supports wired to the pack
// language server over the WebSocket door, on the protocol library alone
// (vscode-languageserver-protocol for the connection, Monaco's own
// providers for the features). The design system's Monaco (0.34) has no
// provider for the call hierarchy or for workspace symbols: the server
// offers both, the stdio clients (VS Code, JetBrains) show them.
import * as monaco from 'monaco-editor'
import { BrowserMessageReader, BrowserMessageWriter } from 'vscode-jsonrpc/browser'
import {
  type CodeAction,
  CodeActionRequest,
  CodeLensRequest,
  type Command,
  CompletionRequest,
  createProtocolConnection,
  DefinitionRequest,
  type Diagnostic,
  DidChangeTextDocumentNotification,
  DidOpenTextDocumentNotification,
  DocumentFormattingRequest,
  DocumentHighlightRequest,
  DocumentRangeFormattingRequest,
  FoldingRangeRequest,
  HoverRequest,
  InlayHintRequest,
  type Location,
  type MarkedString,
  type MarkupContent,
  PrepareRenameRequest,
  type ProtocolConnection,
  PublishDiagnosticsNotification,
  type Range,
  ReferencesRequest,
  RenameRequest,
  type SelectionRange,
  SelectionRangeRequest,
  type SemanticTokens,
  SemanticTokensRangeRequest,
  SemanticTokensRequest,
  SignatureHelpRequest,
  type TextEdit,
  TypeDefinitionRequest,
  type WorkspaceEdit,
} from 'vscode-languageserver-protocol'
import { setupMonaco } from '../code/monaco-setup'

export const LANGUAGE = 'starlark'
export const PACK_TEST_COMMAND = 'stroppy.packTest'
export const THEME = 'stroppy-pack'
export const LOCKED_LINES_REQUEST = 'stroppy/lockedLines'

export type EditorStatus = 'connecting' | 'open' | 'closed'

// EditorModule is this module as the page loads it lazily.
export type EditorModule = typeof import('./editor')

export { monaco }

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

// startServices loads Monaco from our bundle (the design system's loader
// configuration) once per page load.
export function startServices(): void {
  setupMonaco()
}

// defineTheme paints the editor in the design system's colors.
export function defineTheme(colors: {
  background: string
  foreground: string
  muted: string
  border: string
  accent: string
  isDark: boolean
}): void {
  const hex = (color: string) => color.replace('#', '')
  monaco.editor.defineTheme(THEME, {
    base: colors.isDark ? 'vs-dark' : 'vs',
    inherit: true,
    rules: [
      { token: 'comment', foreground: hex(colors.muted), fontStyle: 'italic' },
      { token: 'keyword', foreground: hex(colors.accent) },
      { token: 'string', foreground: colors.isDark ? '9ecb80' : 'a31515' },
      { token: 'number', foreground: colors.isDark ? 'b5cea8' : '098658' },
    ],
    colors: {
      'editor.background': colors.background,
      'editor.foreground': colors.foreground,
      'editorLineNumber.foreground': colors.muted,
      'editor.lineHighlightBackground': colors.isDark ? '#ffffff0d' : '#00000008',
      'editorIndentGuide.background1': colors.border,
      'editor.selectionBackground': colors.isDark ? '#264f78aa' : '#add6ffaa',
      'editorWidget.background': colors.background,
      'editorWidget.border': colors.border,
      'editorSuggestWidget.background': colors.background,
      'editorSuggestWidget.border': colors.border,
      'editorHoverWidget.background': colors.background,
      'editorHoverWidget.border': colors.border,
      'editorInlayHint.background': colors.isDark ? '#ffffff14' : '#00000010',
      'editorInlayHint.foreground': colors.muted,
    },
  })
}

// framed is the door's socket as the MessagePort the framing expects: the
// door carries the protocol's header framing (Content-Length, one message
// per text frame or split across frames); the reader wants whole messages.
export function framed(socket: WebSocket): MessagePort {
  const target = new EventTarget() as EventTarget & {
    onmessage: ((ev: MessageEvent) => void) | null
    onmessageerror: ((ev: Event) => void) | null
  }
  let buffer = ''
  target.onmessage = null
  target.onmessageerror = null
  socket.onmessage = (ev) => {
    if (typeof ev.data !== 'string') return
    buffer += ev.data
    for (;;) {
      const end = buffer.indexOf('\r\n\r\n')
      if (end < 0) return
      const length = Number(/Content-Length: (\d+)/i.exec(buffer.slice(0, end))?.[1])
      const start = end + 4
      if (buffer.length < start + length) return
      const body = buffer.slice(start, start + length)
      buffer = buffer.slice(start + length)
      target.onmessage?.(new MessageEvent('message', { data: JSON.parse(body) }))
    }
  }
  socket.onerror = (ev) => target.dispatchEvent(new Event('error', ev))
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

// connect opens the door with the offered subprotocols (the token never
// travels in the URL) and starts the protocol connection over it. A refused
// upgrade or a closed socket is reported through onStatus.
export async function connect(
  url: string,
  protocols: string[],
  onStatus: (status: EditorStatus) => void
): Promise<PackClient> {
  startServices()
  const socket = new WebSocket(url, protocols)
  const port = framed(socket)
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

// LockedLine is one of the platform's locked lines as the server lists them.
export interface LockedLine {
  Line: number
  Text: string
  Doc: string
}

// runCommand asks the server to run «pack test» and returns the verdict.
export async function runCommand(connection: ProtocolConnection, file: string): Promise<string> {
  const result = await connection.sendRequest('workspace/executeCommand', {
    command: PACK_TEST_COMMAND,
    arguments: [file],
  })
  return typeof result === 'string' ? result : ''
}

// lockedLines are the platform's locked lines of a document, for the editor's
// virtual lines.
export async function lockedLines(
  connection: ProtocolConnection,
  uri: string
): Promise<LockedLine[]> {
  const result = await connection.sendRequest(LOCKED_LINES_REQUEST, { uri })
  return Array.isArray(result) ? (result as LockedLine[]) : []
}

// applyWorkspaceEdit applies the server's edits to the open models.
export async function applyWorkspaceEdit(edit: WorkspaceEdit): Promise<void> {
  for (const [uri, edits] of Object.entries(edit.changes ?? {}) as [string, TextEdit[]][]) {
    const model = monaco.editor.getModel(monaco.Uri.parse(uri))
    if (!model) continue
    model.pushEditOperations(
      [],
      edits.map((e) => ({ range: toRange(e.range), text: e.newText })),
      () => null
    )
  }
}

// toRange is a protocol range as Monaco's.
export function toRange(range: Range): monaco.IRange {
  return {
    startLineNumber: range.start.line + 1,
    startColumn: range.start.character + 1,
    endLineNumber: range.end.line + 1,
    endColumn: range.end.character + 1,
  }
}

// Position is Monaco's position, structurally.
export interface Position {
  lineNumber: number
  column: number
}

// toPosition is Monaco's position as the protocol's.
export function toPosition(position: Position): { line: number; character: number } {
  return { line: position.lineNumber - 1, character: position.column - 1 }
}

// ensureModel is the model of a document: the open one, or a dependency's
// file the page opens on demand.
let ensureModel: (uri: monaco.Uri) => Promise<monaco.editor.ITextModel | null> = async () => null

// setModelOpener gives the provider wiring the page's way of opening a
// dependency's file on demand.
export function setModelOpener(
  opener: (uri: monaco.Uri) => Promise<monaco.editor.ITextModel | null>
): void {
  ensureModel = opener
}

// wire registers every provider on Monaco for the language over the
// connection: the server's features as Monaco's. Returns the disposables.
export function wire(client: PackClient): monaco.IDisposable[] {
  const connection = client.connection
  const disposables: monaco.IDisposable[] = []
  const languages = monaco.languages
  const selector: monaco.languages.LanguageSelector = { language: LANGUAGE, scheme: 'file' }
  const doc = (model: monaco.editor.ITextModel) => model.uri.toString()
  const at = (_model: monaco.editor.ITextModel, position: monaco.Position) => toPosition(position)

  languages.register({ id: LANGUAGE, aliases: ['Starlark'], extensions: ['.star'] })
  languages.setMonarchTokensProvider(LANGUAGE, MONARCH)

  disposables.push(
    connection.onNotification(PublishDiagnosticsNotification.type, (params) => {
      const model = monaco.editor.getModel(monaco.Uri.parse(params.uri))
      if (!model) return
      const markers = params.diagnostics.map((d) => ({
        ...toRange(d.range),
        message: typeof d.message === 'string' ? d.message : d.message.value,
        severity: d.severity === 2 ? monaco.MarkerSeverity.Warning : monaco.MarkerSeverity.Error,
        code: typeof d.code === 'string' ? d.code : undefined,
        source: 'stroppy',
      }))
      monaco.editor.setModelMarkers(model, 'stroppy-pack', markers)
    })
  )

  disposables.push(
    languages.registerHoverProvider(selector, {
      provideHover: async (model, position) => {
        const hover = await connection.sendRequest(HoverRequest.type, {
          textDocument: { uri: doc(model) },
          position: at(model, position),
        })
        if (!hover) return null
        return {
          contents: markdown(hover.contents),
          range: hover.range ? toRange(hover.range) : undefined,
        }
      },
    })
  )

  disposables.push(
    languages.registerCompletionItemProvider(selector, {
      triggerCharacters: ['.', '(', '"', '='],
      provideCompletionItems: async (model, position) => {
        const result = await connection.sendRequest(CompletionRequest.type, {
          textDocument: { uri: doc(model) },
          position: at(model, position),
        })
        const items = Array.isArray(result) ? result : (result?.items ?? [])
        const word = model.getWordUntilPosition(position)
        return {
          suggestions: items.map((item) => {
            const editRange =
              item.textEdit && 'range' in item.textEdit ? toRange(item.textEdit.range) : undefined
            const suggestion: monaco.languages.CompletionItem = {
              label: item.label,
              kind: (item.kind ?? 1) as monaco.languages.CompletionItemKind,
              detail: item.detail,
              documentation: firstMarkdown(item.documentation),
              insertText: item.insertText ?? item.label,
              sortText: item.sortText,
              filterText: item.filterText,
              range: {
                startLineNumber: editRange?.startLineNumber ?? position.lineNumber,
                startColumn: editRange?.startColumn ?? word.startColumn,
                endLineNumber: editRange?.endLineNumber ?? position.lineNumber,
                endColumn: editRange?.endColumn ?? word.endColumn,
              },
            }
            if (item.insertTextFormat === 2) {
              suggestion.insertTextRules =
                monaco.languages.CompletionItemInsertTextRule.InsertAsSnippet
            }
            if ((item.additionalTextEdits ?? []).length > 0) {
              suggestion.additionalTextEdits = (item.additionalTextEdits ?? []).map((e) => ({
                range: toRange(e.range),
                text: e.newText,
              }))
            }
            return suggestion
          }),
        }
      },
    })
  )

  disposables.push(
    languages.registerSignatureHelpProvider(selector, {
      signatureHelpTriggerCharacters: ['(', ',', '='],
      provideSignatureHelp: async (model, position) => {
        const help = await connection.sendRequest(SignatureHelpRequest.type, {
          textDocument: { uri: doc(model) },
          position: at(model, position),
        })
        if (!help) return null
        const value: monaco.languages.SignatureHelp = {
          activeSignature: help.activeSignature ?? 0,
          activeParameter: help.activeParameter ?? 0,
          signatures: help.signatures.map((sig) => ({
            label: sig.label,
            documentation: firstMarkdown(sig.documentation),
            parameters: (sig.parameters ?? []).map((par) => ({
              label: par.label,
              documentation: firstMarkdown(par.documentation),
            })),
            activeParameter: sig.activeParameter ?? undefined,
          })),
        }
        return { value, dispose: () => undefined }
      },
    })
  )

  const locations = async (found: Location[] | null): Promise<monaco.languages.Location[]> => {
    const out: monaco.languages.Location[] = []
    for (const loc of found ?? []) {
      const target = await ensureModel(monaco.Uri.parse(loc.uri))
      if (target) out.push({ uri: target.uri, range: toRange(loc.range) })
    }
    return out
  }

  disposables.push(
    languages.registerDefinitionProvider(selector, {
      provideDefinition: async (model, position) =>
        locations(
          (await connection.sendRequest(DefinitionRequest.type, {
            textDocument: { uri: doc(model) },
            position: at(model, position),
          })) as Location[] | null
        ),
    })
  )
  disposables.push(
    languages.registerTypeDefinitionProvider(selector, {
      provideTypeDefinition: async (model, position) =>
        locations(
          (await connection.sendRequest(TypeDefinitionRequest.type, {
            textDocument: { uri: doc(model) },
            position: at(model, position),
          })) as Location[] | null
        ),
    })
  )
  disposables.push(
    languages.registerReferenceProvider(selector, {
      provideReferences: async (model, position) =>
        locations(
          (await connection.sendRequest(ReferencesRequest.type, {
            textDocument: { uri: doc(model) },
            position: at(model, position),
            context: { includeDeclaration: true },
          })) as Location[] | null
        ),
    })
  )
  disposables.push(
    languages.registerRenameProvider(selector, {
      resolveRenameLocation: async (model, position) => {
        const result = await connection.sendRequest(PrepareRenameRequest.type, {
          textDocument: { uri: doc(model) },
          position: at(model, position),
        })
        if (!result) return null
        const range: Range = 'range' in result ? result.range : (result as Range)

        return { range: toRange(range), text: model.getWordAtPosition(position)?.word ?? '' }
      },
      provideRenameEdits: async (model, position, newName) => {
        const edit = await connection.sendRequest(RenameRequest.type, {
          textDocument: { uri: doc(model) },
          position: at(model, position),
          newName,
        })
        const edits: monaco.languages.IWorkspaceTextEdit[] = []
        for (const [uri, changes] of Object.entries(edit?.changes ?? {}) as [
          string,
          TextEdit[],
        ][]) {
          const target = await ensureModel(monaco.Uri.parse(uri))
          if (!target) continue
          for (const change of changes) {
            edits.push({
              resource: target.uri,
              textEdit: { range: toRange(change.range), text: change.newText },
              versionId: target.getVersionId(),
            })
          }
        }
        return { edits }
      },
    })
  )

  disposables.push(
    languages.registerDocumentHighlightProvider(selector, {
      provideDocumentHighlights: async (model, position) => {
        const found = await connection.sendRequest(DocumentHighlightRequest.type, {
          textDocument: { uri: doc(model) },
          position: at(model, position),
        })
        return (found ?? []).map((h) => ({
          range: toRange(h.range),
          kind:
            h.kind === 3
              ? monaco.languages.DocumentHighlightKind.Write
              : monaco.languages.DocumentHighlightKind.Read,
        }))
      },
    }),
    languages.registerFoldingRangeProvider(selector, {
      provideFoldingRanges: async (model) =>
        (
          (await connection.sendRequest(FoldingRangeRequest.type, {
            textDocument: { uri: doc(model) },
          })) ?? []
        ).map((f) => ({
          start: f.startLine + 1,
          end: (f.endLine ?? f.startLine) + 1,
          kind:
            f.kind === 'imports'
              ? monaco.languages.FoldingRangeKind.Imports
              : monaco.languages.FoldingRangeKind.Region,
        })),
    }),
    languages.registerSelectionRangeProvider(selector, {
      provideSelectionRanges: async (model, positions) => {
        const ranges = await connection.sendRequest(SelectionRangeRequest.type, {
          textDocument: { uri: doc(model) },
          positions: positions.map(toPosition),
        })
        return positions.map((_, i) => outermostFirst(ranges?.[i] ?? { range: wholeModel(model) }))
      },
    })
  )

  disposables.push(
    languages.registerInlayHintsProvider(selector, {
      provideInlayHints: async (model, range) => {
        const hints = await connection.sendRequest(InlayHintRequest.type, {
          textDocument: { uri: doc(model) },
          range: {
            start: toPosition(range.getStartPosition()),
            end: toPosition(range.getEndPosition()),
          },
        })
        return {
          hints: (hints ?? []).map((h) => {
            const tooltip: string | monaco.IMarkdownString | undefined =
              h.tooltip && typeof h.tooltip !== 'string' ? { value: h.tooltip.value } : h.tooltip
            return {
              position: { lineNumber: h.position.line + 1, column: h.position.character + 1 },
              label:
                typeof h.label === 'string'
                  ? h.label
                  : h.label.map((part) => ({ label: part.value })),
              paddingLeft: h.paddingLeft ?? undefined,
              paddingRight: h.paddingRight ?? undefined,
              kind: (h.kind ?? 1) as monaco.languages.InlayHintKind,
              tooltip,
            }
          }),
          dispose: () => undefined,
        }
      },
    }),
    languages.registerCodeLensProvider(selector, {
      provideCodeLenses: async (model) => {
        const lenses = await connection.sendRequest(CodeLensRequest.type, {
          textDocument: { uri: doc(model) },
        })
        return {
          lenses: (lenses ?? []).map((l) => ({
            range: toRange(l.range),
            command: l.command && {
              id: l.command.command,
              title: l.command.title,
              arguments: l.command.arguments as unknown[] | undefined,
            },
          })),
          dispose: () => undefined,
        }
      },
    })
  )

  const legend: monaco.languages.SemanticTokensLegend = {
    tokenTypes: [...TOKEN_TYPES],
    tokenModifiers: [],
  }

  disposables.push(
    languages.registerDocumentSemanticTokensProvider(selector, {
      getLegend: () => legend,
      provideDocumentSemanticTokens: async (model) => {
        const tokens: SemanticTokens | null = await connection.sendRequest(
          SemanticTokensRequest.type,
          {
            textDocument: { uri: doc(model) },
          }
        )
        return tokens && { data: new Uint32Array(tokens.data), resultId: tokens.resultId }
      },
      releaseDocumentSemanticTokens: () => undefined,
    }),
    languages.registerDocumentRangeSemanticTokensProvider(selector, {
      getLegend: () => legend,
      provideDocumentRangeSemanticTokens: async (model, range) => {
        const tokens: SemanticTokens | null = await connection.sendRequest(
          SemanticTokensRangeRequest.type,
          {
            textDocument: { uri: doc(model) },
            range: {
              start: toPosition(range.getStartPosition()),
              end: toPosition(range.getEndPosition()),
            },
          }
        )
        return tokens && { data: new Uint32Array(tokens.data) }
      },
    })
  )

  const formatEdits = (edits: TextEdit[]) =>
    edits.map((e) => ({ range: toRange(e.range), text: e.newText }))

  disposables.push(
    languages.registerDocumentFormattingEditProvider(selector, {
      provideDocumentFormattingEdits: async (model) =>
        formatEdits(
          (await connection.sendRequest(DocumentFormattingRequest.type, {
            textDocument: { uri: doc(model) },
            options: { tabSize: 4, insertSpaces: true },
          })) ?? []
        ),
    }),
    languages.registerDocumentRangeFormattingEditProvider(selector, {
      provideDocumentRangeFormattingEdits: async (model, range) =>
        formatEdits(
          (await connection.sendRequest(DocumentRangeFormattingRequest.type, {
            textDocument: { uri: doc(model) },
            range: {
              start: toPosition(range.getStartPosition()),
              end: toPosition(range.getEndPosition()),
            },
            options: { tabSize: 4, insertSpaces: true },
          })) ?? []
        ),
    })
  )

  disposables.push(
    languages.registerCodeActionProvider(selector, {
      provideCodeActions: async (model, range, context) => {
        const span = {
          start: toPosition(range.getStartPosition()),
          end: toPosition(range.getEndPosition()),
        }
        const diagnostics: Diagnostic[] = context.markers.map((m) => ({
          range: span,
          message: m.message,
          code: typeof m.code === 'string' ? m.code : (m.code?.value ?? ''),
          severity: m.severity === monaco.MarkerSeverity.Warning ? 2 : 1,
        }))
        const actions = (await connection.sendRequest(CodeActionRequest.type, {
          textDocument: { uri: doc(model) },
          range: span,
          context: { diagnostics, only: ['quickfix', 'refactor'] },
        })) as (CodeAction | Command)[]
        const out: monaco.languages.CodeAction[] = []
        for (const a of actions ?? []) {
          if (!('edit' in a) || !a.edit) continue
          const edits: monaco.languages.IWorkspaceTextEdit[] = []
          for (const [uri, changes] of Object.entries(a.edit.changes ?? {}) as [
            string,
            TextEdit[],
          ][]) {
            const target = monaco.editor.getModel(monaco.Uri.parse(uri))
            if (!target) continue
            for (const change of changes) {
              edits.push({
                resource: target.uri,
                textEdit: { range: toRange(change.range), text: change.newText },
                versionId: target.getVersionId(),
              })
            }
          }
          out.push({
            title: a.title,
            kind: a.kind ?? 'quickfix',
            diagnostics: context.markers,
            edit: { edits },
            isPreferred: a.isPreferred ?? false,
          })
        }
        return { actions: out, dispose: () => undefined }
      },
    })
  )

  for (const model of monaco.editor.getModels()) announce(client, model)

  return disposables
}

// announce tells the server a model is open and pushes its changes whole;
// the page calls it for every model it creates after the wiring.
export function announce(
  client: PackClient,
  model: monaco.editor.ITextModel,
  disposables?: monaco.IDisposable[]
): void {
  if (model.getLanguageId() !== LANGUAGE) return
  const connection = client.connection

  void connection.sendNotification(DidOpenTextDocumentNotification.type, {
    textDocument: {
      uri: model.uri.toString(),
      languageId: LANGUAGE,
      version: 1,
      text: model.getValue(),
    },
  })

  const subscription = model.onDidChangeContent(() => {
    void connection.sendNotification(DidChangeTextDocumentNotification.type, {
      textDocument: { uri: model.uri.toString(), version: model.getVersionId() },
      contentChanges: [{ text: model.getValue() }],
    })
  })
  disposables?.push(subscription)
}

// wholeModel is the range of a whole model, the outermost selection.
function wholeModel(model: monaco.editor.ITextModel): Range {
  const last = model.getLineCount()

  return {
    start: { line: 0, character: 0 },
    end: { line: last - 1, character: model.getLineMaxColumn(last) - 1 },
  }
}

// outermostFirst is the protocol's nested selection range as Monaco's flat
// array, the outermost range first.
function outermostFirst(r: SelectionRange): monaco.languages.SelectionRange[] {
  const out: monaco.languages.SelectionRange[] = []
  const walk = (node: SelectionRange): void => {
    if (node.parent) walk(node.parent)
    out.push({ range: toRange(node.range) })
  }
  walk(r)

  return out
}

// bindCommand registers the pack-test command on an editor: a code lens
// names it, the lens's file is the command's argument, the verdict goes to
// the page.
export function bindCommand(
  editor: monaco.editor.IStandaloneCodeEditor,
  connection: ProtocolConnection,
  onResult: (verdict: string) => void
): void {
  editor.addAction({
    id: PACK_TEST_COMMAND,
    label: 'Pack test',
    run: async (_editor, ...args: unknown[]) => {
      const file = typeof args[0] === 'string' ? args[0] : ''
      onResult(await runCommand(connection, file))
    },
  })
}

// createEditor is the standalone editor of the page over a model.
export function createEditor(
  container: HTMLElement,
  model: monaco.editor.ITextModel,
  options: monaco.editor.IStandaloneEditorConstructionOptions
): monaco.editor.IStandaloneCodeEditor {
  return monaco.editor.create(container, { ...options, model, theme: THEME, automaticLayout: true })
}

type Doc = MarkupContent | MarkedString
function firstMarkdown(d: Doc | Doc[] | undefined): monaco.IMarkdownString | undefined {
  const list = Array.isArray(d) ? d : d ? [d] : []
  const first = list[0]

  return first ? { value: typeof first === 'string' ? first : first.value } : undefined
}
function markdown(docs: Doc | Doc[] | undefined): monaco.IMarkdownString[] {
  const list = Array.isArray(docs) ? docs : docs ? [docs] : []
  return list.map((d) => ({ value: typeof d === 'string' ? d : d.value }))
}

// MONARCH is the basic highlighting; the server's semantic tokens refine it.
const KEYWORDS = [
  'and',
  'break',
  'continue',
  'def',
  'elif',
  'else',
  'for',
  'if',
  'in',
  'lambda',
  'load',
  'not',
  'or',
  'pass',
  'return',
  'while',
]

export const MONARCH: monaco.languages.IMonarchLanguage = {
  keywords: KEYWORDS,
  tokenizer: {
    root: [
      [/#.*$/, 'comment'],
      [/"""[\s\S]*?("""|$)/, 'string'],
      [/'''[\s\S]*?('''|$)/, 'string'],
      [/"(?:[^"\\]|\\.)*"?/, 'string'],
      [/'(?:[^'\\]|\\.)*'?/, 'string'],
      [/\b\d+(\.\d+)?\b/, 'number'],
      [/[a-zA-Z_]\w*/, { cases: { '@keywords': 'keyword', '@default': 'identifier' } }],
      [/[=+\-*/%<>!&|]=?|[(){}[\],:.]/, 'operator'],
      [/\s+/, 'white'],
    ],
  },
}
