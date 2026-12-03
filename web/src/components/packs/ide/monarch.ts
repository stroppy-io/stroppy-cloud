// Starlark's basic highlighting through Monarch; the server's semantic
// tokens refine it on top.

import type { languages } from '@codingame/monaco-vscode-editor-api'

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

export const MONARCH: languages.IMonarchLanguage = {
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
