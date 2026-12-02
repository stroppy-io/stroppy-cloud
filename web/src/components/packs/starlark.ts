// Starlark in Monaco: the language and its tokens, and the language
// features, every one answered by the server over the LSP connection. The
// browser holds no Starlark knowledge of its own.
import type { Monaco, MonacoEditor } from '@grafana/ui'
import type * as monaco from 'monaco-editor'
import type {
  CodeLens,
  CompletionItem,
  CompletionList,
  Diagnostic,
  Hover,
  InlayHint,
  Location,
  LSPAny,
  MarkedString,
  MarkupContent,
  Position,
  Range,
  SemanticTokens,
  SignatureHelp,
  TextEdit,
  WorkspaceEdit,
} from 'vscode-languageserver-protocol'
import {
  PublishDiagnosticsNotification,
  ShowMessageNotification,
} from 'vscode-languageserver-protocol'
import { fromLspPosition, type LspConnection, TOKEN_TYPES, toLspPosition, utf16Column } from './lsp'

export const LANGUAGE = 'starlark'
export const PACK_TEST_COMMAND = 'stroppy.packTest'
const DIAGNOSTICS_OWNER = 'stroppy-pack'
const CHANGE_DEBOUNCE_MS = 200

type Model = monaco.editor.ITextModel
type Disposable = monaco.IDisposable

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

// registerStarlark declares the language and its basic highlighting (the
// semantic tokens from the server refine it once the session is open).
export function registerStarlark(monaco: Monaco): void {
  if (monaco.languages.getLanguages().some((l) => l.id === LANGUAGE)) return
  monaco.languages.register({ id: LANGUAGE, aliases: ['Starlark'], extensions: ['.star'] })
  const tokens: monaco.languages.IMonarchLanguage = {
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
  monaco.languages.setMonarchTokensProvider(LANGUAGE, tokens)
}

// Hooks are what the page adds to the protocol: models on demand (a jump
// into a dependency opens its file) and what the server tells the page.
export interface ServerHooks {
  ensureModel(uri: monaco.Uri): Promise<Model | null>
  onDiagnostics(uri: monaco.Uri, items: Diagnostic[]): void
  onMessage(text: string): void
  onCommand(result: string): void
}

// wire registers every provider: each one converts Monaco's UTF-16 positions
// to the server's UTF-8 ones with the line's text, asks, and converts back.
export function wire(
  monaco: Monaco,
  editor: MonacoEditor,
  lsp: LspConnection,
  hooks: ServerHooks
): Disposable[] {
  const languages = monaco.languages
  // location resolves a jump's target document first: a dependency's file is
  // opened on demand; a file the page cannot show is skipped.
  const location = async (loc: Location) => {
    const target = await hooks.ensureModel(monaco.Uri.parse(loc.uri))
    return target && { uri: target.uri, range: span(target, loc.range) }
  }
  const locations = async (found: Location[] | null) => {
    const out: monaco.languages.Location[] = []
    for (const loc of found ?? []) {
      const resolved = await location(loc)
      if (resolved) out.push(resolved)
    }
    return out
  }

  const out: Disposable[] = [
    languages.registerHoverProvider(LANGUAGE, {
      provideHover: async (model, position) => {
        const hover = await lsp.connection.sendRequest<Hover | null>('textDocument/hover', {
          ...doc(model),
          position: at(model, position),
        })
        if (!hover) return null
        return {
          contents: markdown(hover.contents),
          range: hover.range && span(model, hover.range),
        }
      },
    }),
    languages.registerCompletionItemProvider(LANGUAGE, {
      triggerCharacters: ['.', '(', '"', '='],
      provideCompletionItems: async (model, position) => {
        const result = await lsp.connection.sendRequest<CompletionItem[] | CompletionList | null>(
          'textDocument/completion',
          { ...doc(model), position: at(model, position) }
        )
        const items = Array.isArray(result) ? result : (result?.items ?? [])
        return {
          suggestions: items.map((item) => ({
            label: item.label,
            kind: item.kind ?? monaco.languages.CompletionItemKind.Text,
            detail: item.detail,
            documentation: firstMarkdown(item.documentation),
            insertText: item.textEdit ? item.textEdit.newText : (item.insertText ?? item.label),
            range:
              item.textEdit && 'range' in item.textEdit
                ? span(model, item.textEdit.range)
                : new monaco.Range(position.lineNumber, 1, position.lineNumber, position.column),
            sortText: item.sortText,
            filterText: item.filterText,
          })),
        }
      },
    }),
    languages.registerSignatureHelpProvider(LANGUAGE, {
      provideSignatureHelp: async (model, position) => {
        const help = await lsp.connection.sendRequest<SignatureHelp | null>(
          'textDocument/signatureHelp',
          { ...doc(model), position: at(model, position) }
        )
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
    }),
    languages.registerDefinitionProvider(LANGUAGE, {
      provideDefinition: async (model, position) =>
        locations(
          await lsp.connection.sendRequest<Location[] | null>('textDocument/definition', {
            ...doc(model),
            position: at(model, position),
          })
        ),
    }),
    languages.registerReferenceProvider(LANGUAGE, {
      provideReferences: async (model, position) =>
        locations(
          await lsp.connection.sendRequest<Location[] | null>('textDocument/references', {
            ...doc(model),
            position: at(model, position),
            context: { includeDeclaration: true },
          })
        ),
    }),
    languages.registerRenameProvider(LANGUAGE, {
      provideRenameEdits: async (model, position, newName) => {
        const edit = await lsp.connection.sendRequest<WorkspaceEdit | null>('textDocument/rename', {
          ...doc(model),
          position: at(model, position),
          newName,
        })
        const edits: NonNullable<monaco.languages.WorkspaceEdit>['edits'] = []
        for (const [uri, changes] of Object.entries(edit?.changes ?? {})) {
          const target = await hooks.ensureModel(monaco.Uri.parse(uri))
          if (target) {
            for (const c of changes) {
              edits.push({
                resource: target.uri,
                versionId: target.getVersionId(),
                textEdit: { range: span(target, c.range), text: c.newText },
              })
            }
          }
        }
        return { edits }
      },
    }),
    languages.registerInlayHintsProvider(LANGUAGE, {
      provideInlayHints: async (model, range) => {
        const hints = await lsp.connection.sendRequest<InlayHint[] | null>(
          'textDocument/inlayHint',
          {
            ...doc(model),
            range: {
              start: at(model, { lineNumber: range.startLineNumber, column: range.startColumn }),
              end: at(model, { lineNumber: range.endLineNumber, column: range.endColumn }),
            },
          }
        )
        return {
          hints: (hints ?? []).map((h) => {
            const hint: monaco.languages.InlayHint = {
              position: place(model, h.position),
              label:
                typeof h.label === 'string'
                  ? h.label
                  : h.label.map((part) => ({ label: part.value })),
            }
            if (h.kind) hint.kind = h.kind
            return hint
          }),
          dispose() {},
        }
      },
    }),
    languages.registerCodeLensProvider(LANGUAGE, {
      provideCodeLenses: async (model) => {
        const lenses = await lsp.connection.sendRequest<CodeLens[] | null>(
          'textDocument/codeLens',
          doc(model)
        )
        return {
          lenses: (lenses ?? []).map((l) => ({
            range: span(model, l.range),
            command: l.command && {
              id: l.command.command,
              title: l.command.title,
              arguments: l.command.arguments,
            },
          })),
          dispose() {},
        }
      },
    }),
    languages.registerDocumentFormattingEditProvider(LANGUAGE, {
      provideDocumentFormattingEdits: async (model) => {
        const edits = await lsp.connection.sendRequest<TextEdit[] | null>(
          'textDocument/formatting',
          {
            ...doc(model),
            options: { tabSize: 4, insertSpaces: true },
          }
        )
        return (edits ?? []).map((e) => ({ range: span(model, e.range), text: e.newText }))
      },
    }),
    languages.registerDocumentSemanticTokensProvider(LANGUAGE, {
      getLegend: () => ({ tokenTypes: [...TOKEN_TYPES], tokenModifiers: [] }),
      provideDocumentSemanticTokens: async (model) => {
        const tokens = await lsp.connection.sendRequest<SemanticTokens | null>(
          'textDocument/semanticTokens/full',
          doc(model)
        )
        return (
          tokens && {
            data: new Uint32Array(reencode(model, tokens.data)),
            resultId: tokens.resultId,
          }
        )
      },
      releaseDocumentSemanticTokens() {},
    }),
  ]

  lsp.connection.onNotification(PublishDiagnosticsNotification.type, (params) => {
    const uri = monaco.Uri.parse(params.uri)
    const model = monaco.editor.getModel(uri)
    if (model) {
      monaco.editor.setModelMarkers(
        model,
        DIAGNOSTICS_OWNER,
        params.diagnostics.map((d) => marker(monaco, model, d))
      )
    }
    hooks.onDiagnostics(uri, params.diagnostics)
  })
  lsp.connection.onNotification(ShowMessageNotification.type, (p) => hooks.onMessage(p.message))

  // The code lens command: an editor action under the command id, the server
  // does the work.
  editor.addAction({
    id: PACK_TEST_COMMAND,
    label: PACK_TEST_COMMAND,
    run: (_editor, file: string) => void runCommand(lsp, hooks, PACK_TEST_COMMAND, [file]),
  })

  return out
}

// runCommand asks the server to run a command and hands its text to the page.
export async function runCommand(
  lsp: LspConnection,
  hooks: ServerHooks,
  command: string,
  args: LSPAny[]
): Promise<void> {
  try {
    const result = await lsp.connection.sendRequest('workspace/executeCommand', {
      command,
      arguments: args,
    })
    hooks.onCommand(typeof result === 'string' ? result : '')
  } catch (err) {
    hooks.onCommand(err instanceof Error ? err.message : String(err))
  }
}

// openDocument and syncDocument keep the server's copy of a model current:
// the full text on open and on every change (debounced), as the server
// expects (full sync, its capability).
export function openDocument(lsp: LspConnection, model: Model): void {
  void lsp.connection.sendNotification('textDocument/didOpen', {
    textDocument: {
      uri: model.uri.toString(),
      languageId: LANGUAGE,
      version: 1,
      text: model.getValue(),
    },
  })
}

export function syncDocument(lsp: LspConnection, model: Model): Disposable {
  let version = 1
  let timer: number | undefined
  return model.onDidChangeContent(() => {
    window.clearTimeout(timer)
    timer = window.setTimeout(() => {
      version++
      void lsp.connection.sendNotification('textDocument/didChange', {
        textDocument: { uri: model.uri.toString(), version },
        contentChanges: [{ text: model.getValue() }],
      })
    }, CHANGE_DEBOUNCE_MS)
  })
}

// reencode converts the server's semantic tokens (UTF-8 byte columns) to
// Monaco's (UTF-16 units), keeping the 5-tuple delta format both use.
function reencode(model: Model, data: number[]): number[] {
  const out: number[] = []
  let line = 0
  let start = 0
  let prevStart = 0
  for (let i = 0; i + 4 < data.length; i += 5) {
    const deltaLine = data[i]
    start = deltaLine === 0 ? start + data[i + 1] : data[i + 1]
    line += deltaLine
    const text = lineText(model, line)
    const col = utf16Column(text, start) - 1
    const end = utf16Column(text, start + data[i + 2]) - 1
    out.push(deltaLine, col - prevStart, Math.max(1, end - col), data[i + 3], data[i + 4])
    prevStart = col
  }
  return out
}

// Position conversions: Monaco's UTF-16 columns to the server's UTF-8 ones and
// back, always with the line's text.
function doc(model: Model): { uri: string } {
  return { uri: model.uri.toString() }
}

function at(model: Model, p: { lineNumber: number; column: number }): Position {
  return toLspPosition(model.getLineContent(p.lineNumber), p.lineNumber, p.column)
}

function place(model: Model, p: Position): { lineNumber: number; column: number } {
  return fromLspPosition(lineText(model, p.line), p)
}

function span(model: Model, r: Range): monaco.IRange {
  const start = place(model, r.start)
  const end = place(model, r.end)
  return {
    startLineNumber: start.lineNumber,
    startColumn: start.column,
    endLineNumber: end.lineNumber,
    endColumn: end.column,
  }
}

function marker(monaco: Monaco, model: Model, d: Diagnostic): monaco.editor.IMarkerData {
  return {
    ...span(model, d.range),
    message: typeof d.message === 'string' ? d.message : d.message.value,
    severity: d.severity === 1 ? monaco.MarkerSeverity.Error : monaco.MarkerSeverity.Warning,
    code: typeof d.code === 'string' ? d.code : undefined,
  }
}

function lineText(model: Model, line: number): string {
  return line + 1 <= model.getLineCount() ? model.getLineContent(line + 1) : ''
}

type Doc = MarkupContent | MarkedString
function markdown(docs: Doc | Doc[] | undefined): { value: string }[] {
  const list = Array.isArray(docs) ? docs : docs ? [docs] : []
  return list.map((d) => (typeof d === 'string' ? { value: d } : { value: d.value }))
}
function firstMarkdown(docs: Doc | Doc[] | undefined): { value: string } | undefined {
  return markdown(docs)[0]
}
