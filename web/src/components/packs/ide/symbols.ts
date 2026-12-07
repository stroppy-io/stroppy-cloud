// The language server's document symbols as the Structure tool window and
// the breadcrumbs use them.

import type { DocumentSymbol, SymbolInformation } from 'vscode-languageclient/browser'

// Outline is a file's symbols as a tree; a flat answer (SymbolInformation)
// becomes a tree of one level.
export interface Outline {
  name: string
  detail?: string
  kind: number
  // 0-based, as the protocol counts.
  line: number
  character: number
  endLine: number
  children: Outline[]
}

export function outlineOf(
  answer: readonly (DocumentSymbol | SymbolInformation)[] | null
): Outline[] {
  if (!answer) return []
  return answer.map((symbol) =>
    'location' in symbol
      ? {
          name: symbol.name,
          kind: symbol.kind,
          line: symbol.location.range.start.line,
          character: symbol.location.range.start.character,
          endLine: symbol.location.range.end.line,
          children: [],
        }
      : {
          name: symbol.name,
          detail: symbol.detail,
          kind: symbol.kind,
          line: symbol.selectionRange.start.line,
          character: symbol.selectionRange.start.character,
          endLine: symbol.range.end.line,
          children: outlineOf(symbol.children ?? []),
        }
  )
}

// pathAt is the chain of symbols around a 0-based line, outermost first:
// the breadcrumbs after the file name.
export function pathAt(outline: readonly Outline[], line: number): Outline[] {
  for (const symbol of outline) {
    if (line >= symbol.line && line <= symbol.endLine) {
      return [symbol, ...pathAt(symbol.children, line)]
    }
  }
  return []
}

// The protocol's SymbolKind values the server sends (pipelines/pack/lsp).
export const SYMBOL_KIND = {
  module: 2,
  class: 5,
  method: 6,
  property: 7,
  field: 8,
  function: 12,
  variable: 13,
  constant: 14,
  string: 15,
  object: 19,
  key: 20,
} as const
