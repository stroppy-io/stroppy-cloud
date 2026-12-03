// The editor's own extension, registered with the workbench: it declares
// the starlark language, the JetBrains keymap, the commands, the views and
// their menus. The workbench's own pieces (explorer, editor groups, search,
// problems, outline, breadcrumbs, quick access, peek, call hierarchy,
// workspace symbols, navigation history) come from VS Code's services;
// this extension adds only what VS Code has nothing for.

import type { IExtensionManifest } from '@codingame/monaco-vscode-api/vscode/vs/platform/extensions/common/extensions'
import { contributed } from './keybindings'

export const EXTENSION_ID = 'stroppy-pack'

export const COMMANDS = {
  publish: 'stroppy.pack.publish',
  review: 'stroppy.pack.review',
  check: 'stroppy.pack.check',
  runTests: 'stroppy.packTest.run',
  runFile: 'stroppy.packTest.runFile',
  discard: 'stroppy.pack.discard',
  discardAll: 'stroppy.pack.discardAll',
  reconnect: 'stroppy.pack.reconnect',
  cheatSheet: 'stroppy.pack.cheatSheet',
  refreshDependencies: 'stroppy.pack.dependencies.refresh',
} as const

export const VIEWS = {
  dependencies: 'stroppy.packDependencies',
  drafts: 'stroppy.packDrafts',
} as const

export const LANGUAGE_ID = 'starlark'

export const LANGUAGE_CONFIGURATION_FILE = 'starlark.language-configuration'
export const GRAMMAR_FILE = 'starlark.tmLanguage.json'

export type Translate = (key: string, options?: Record<string, unknown>) => string

export function manifest(t: Translate): IExtensionManifest {
  const commands = [
    { command: COMMANDS.publish, title: t('packs.ide.commands.publish') },
    { command: COMMANDS.review, title: t('packs.ide.commands.review') },
    { command: COMMANDS.check, title: t('packs.ide.commands.check') },
    { command: COMMANDS.runTests, title: t('packs.ide.commands.runTests') },
    { command: COMMANDS.runFile, title: t('packs.ide.commands.runFile') },
    { command: COMMANDS.discard, title: t('packs.ide.commands.discard') },
    { command: COMMANDS.discardAll, title: t('packs.ide.commands.discardAll') },
    { command: COMMANDS.reconnect, title: t('packs.ide.commands.reconnect') },
    { command: COMMANDS.cheatSheet, title: t('packs.ide.commands.cheatSheet') },
    { command: COMMANDS.refreshDependencies, title: t('packs.ide.commands.refreshDependencies') },
  ]

  return {
    name: EXTENSION_ID,
    publisher: 'stroppy',
    version: '0.1.0',
    displayName: t('packs.ide.name'),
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
      // Starlark's highlighting is a TextMate grammar: the workbench
      // tokenizes with TextMate, and Monarch's standalone tokenizer has no
      // theme there.
      grammars: [
        { scopeName: 'source.starlark', language: LANGUAGE_ID, path: `./${GRAMMAR_FILE}` },
      ],
      commands,
      keybindings: contributed(),
      views: {
        explorer: [
          { id: VIEWS.dependencies, name: t('packs.ide.views.dependencies') },
          { id: VIEWS.drafts, name: t('packs.ide.views.drafts') },
        ],
      },
      menus: {
        'view/title': [
          {
            command: COMMANDS.refreshDependencies,
            when: `view == ${VIEWS.dependencies}`,
            group: 'navigation@1',
          },
        ],
        'view/item/context': [
          { command: COMMANDS.discard, when: `view == ${VIEWS.drafts}`, group: 'inline@1' },
        ],
        'editor/context': [
          { command: COMMANDS.runFile, when: 'resourceLangId == starlark', group: 'stroppy@1' },
          { command: COMMANDS.review, group: 'stroppy@2' },
          { command: COMMANDS.publish, group: 'stroppy@3' },
        ],
      },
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
