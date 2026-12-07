// The editor's own extension, registered with the services: the starlark
// language, its TextMate grammar and the editor half of the JetBrains
// keymap. Everything else of the editor is the page's own shell.

import type { IExtensionManifest } from '@codingame/monaco-vscode-api/vscode/vs/platform/extensions/common/extensions'
import { contributed } from './keybindings'

export const EXTENSION_ID = 'stroppy-pack'

export const LANGUAGE_ID = 'starlark'

export const LANGUAGE_CONFIGURATION_FILE = 'starlark.language-configuration'
export const GRAMMAR_FILE = 'starlark.tmLanguage.json'

export type Translate = (key: string, options?: Record<string, unknown>) => string

export function manifest(): IExtensionManifest {
  return {
    name: EXTENSION_ID,
    publisher: 'stroppy',
    version: '0.1.0',
    engines: { vscode: '*' },
    contributes: {
      languages: [
        {
          id: LANGUAGE_ID,
          aliases: ['Starlark', 'starlark'],
          extensions: ['.star'],
          configuration: `./${LANGUAGE_CONFIGURATION_FILE}`,
        },
      ],
      // Starlark's highlighting is a TextMate grammar (the services tokenize
      // with TextMate); the server's semantic tokens refine it.
      grammars: [
        { scopeName: 'source.starlark', language: LANGUAGE_ID, path: `./${GRAMMAR_FILE}` },
      ],
      keybindings: contributed(),
    },
  }
}

// languageConfiguration is the file the language contribution points to:
// comments, brackets and the indentation rules of Starlark.
export function languageConfiguration(): string {
  return JSON.stringify({
    comments: { lineComment: '#' },
    brackets: [
      ['{', '}'],
      ['[', ']'],
      ['(', ')'],
    ],
    autoClosingPairs: [
      { open: '{', close: '}' },
      { open: '[', close: ']' },
      { open: '(', close: ')' },
      { open: '"', close: '"', notIn: ['string', 'comment'] },
      { open: "'", close: "'", notIn: ['string', 'comment'] },
    ],
    indentationRules: {
      increaseIndentPattern:
        '^\\s*(def |class |if |elif |else:|for |while |try:|except|with |lambda\\b).*[:)]?\\s*(#.*)?$',
      decreaseIndentPattern: '^\\s*(else:|elif |except\\b).*',
    },
  })
}
