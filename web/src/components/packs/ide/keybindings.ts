// The editor's keymap follows IntelliJ IDEA's defaults. A line either runs
// a command of the Monaco editor (contributed to it as an extension
// keybinding, so it wins over Monaco's own) or an action of the editor's
// shell (the page hears it before the text area does). Each line is also a
// row of the action search: `packs.ide.keys.<id>` names it in the UI.
// Browser-owned keys (Ctrl+W, Ctrl+N, Ctrl+T) are never bound: no page can
// take them.

export type ShellAction =
  | 'searchEverywhere'
  | 'findFile'
  | 'findSymbol'
  | 'findAction'
  | 'recent'
  | 'project'
  | 'structure'
  | 'runPanel'
  | 'problems'
  | 'findInFiles'
  | 'replaceInFiles'
  | 'runAll'
  | 'runFile'
  | 'check'
  | 'publish'
  | 'closeTab'
  | 'newFile'
  | 'back'
  | 'forward'
  | 'hideTools'

export type Category = 'navigate' | 'edit' | 'search' | 'panels' | 'run'

export type Shortcut = {
  id: string
  category: Category
  // The key in Monaco's keybinding syntax; `shift shift` is the double
  // Shift of Search Everywhere.
  keys: string
} & (
  | {
      command: string
      when?: string
      // anywhere runs the command in the active editor also when the focus
      // is outside it (the tree, a panel): the browser's own Ctrl+F or
      // Ctrl+R would take the key otherwise.
      anywhere?: true
    }
  | { action: ShellAction }
)

const EDITOR = 'editorTextFocus'

export const KEYMAP: readonly Shortcut[] = [
  { id: 'everywhere', category: 'navigate', keys: 'shift shift', action: 'searchEverywhere' },
  { id: 'file', category: 'navigate', keys: 'ctrl+shift+n', action: 'findFile' },
  { id: 'symbol', category: 'navigate', keys: 'ctrl+alt+shift+n', action: 'findSymbol' },
  { id: 'action', category: 'navigate', keys: 'ctrl+shift+a', action: 'findAction' },
  { id: 'recent', category: 'navigate', keys: 'ctrl+e', action: 'recent' },
  { id: 'back', category: 'navigate', keys: 'alt+left', action: 'back' },
  { id: 'forward', category: 'navigate', keys: 'alt+right', action: 'forward' },
  { id: 'line', category: 'navigate', keys: 'ctrl+g', command: 'editor.action.gotoLine' },
  {
    id: 'declaration',
    category: 'navigate',
    keys: 'ctrl+b',
    command: 'editor.action.revealDefinition',
    when: EDITOR,
  },
  {
    id: 'typeDeclaration',
    category: 'navigate',
    keys: 'ctrl+alt+b',
    command: 'editor.action.goToTypeDefinition',
    when: EDITOR,
  },
  {
    id: 'usages',
    category: 'navigate',
    keys: 'alt+f7',
    command: 'editor.action.referenceSearch.trigger',
    when: EDITOR,
  },
  {
    id: 'peek',
    category: 'navigate',
    keys: 'ctrl+shift+i',
    command: 'editor.action.peekDefinition',
    when: EDITOR,
  },
  { id: 'nextProblem', category: 'navigate', keys: 'f2', command: 'editor.action.marker.next' },
  {
    id: 'previousProblem',
    category: 'navigate',
    keys: 'shift+f2',
    command: 'editor.action.marker.prev',
  },
  { id: 'quickDoc', category: 'edit', keys: 'ctrl+q', command: 'editor.action.showHover' },
  {
    id: 'parameterInfo',
    category: 'edit',
    keys: 'ctrl+p',
    command: 'editor.action.triggerParameterHints',
    when: EDITOR,
  },
  {
    id: 'quickFix',
    category: 'edit',
    keys: 'alt+enter',
    command: 'editor.action.quickFix',
    when: EDITOR,
  },
  {
    id: 'complete',
    category: 'edit',
    keys: 'ctrl+space',
    command: 'editor.action.triggerSuggest',
    when: EDITOR,
  },
  {
    id: 'reformat',
    category: 'edit',
    keys: 'ctrl+alt+l',
    command: 'editor.action.formatDocument',
    when: `${EDITOR} && !editorReadonly`,
  },
  {
    id: 'rename',
    category: 'edit',
    keys: 'shift+f6',
    command: 'editor.action.rename',
    when: EDITOR,
  },
  {
    id: 'duplicate',
    category: 'edit',
    keys: 'ctrl+d',
    command: 'editor.action.copyLinesDownAction',
    when: EDITOR,
  },
  {
    id: 'addSelection',
    category: 'edit',
    keys: 'alt+j',
    command: 'editor.action.addSelectionToNextFindMatch',
    when: EDITOR,
  },
  {
    id: 'deleteLine',
    category: 'edit',
    keys: 'ctrl+y',
    command: 'editor.action.deleteLines',
    when: EDITOR,
  },
  { id: 'redo', category: 'edit', keys: 'ctrl+shift+z', command: 'redo', when: EDITOR },
  {
    id: 'comment',
    category: 'edit',
    keys: 'ctrl+/',
    command: 'editor.action.commentLine',
    when: EDITOR,
  },
  {
    id: 'moveUp',
    category: 'edit',
    keys: 'alt+shift+up',
    command: 'editor.action.moveLinesUpAction',
    when: EDITOR,
  },
  {
    id: 'moveDown',
    category: 'edit',
    keys: 'alt+shift+down',
    command: 'editor.action.moveLinesDownAction',
    when: EDITOR,
  },
  { id: 'newFile', category: 'edit', keys: 'alt+insert', action: 'newFile' },
  { id: 'close', category: 'edit', keys: 'ctrl+f4', action: 'closeTab' },
  {
    id: 'find',
    category: 'search',
    keys: 'ctrl+f',
    command: 'actions.find',
    when: EDITOR,
    anywhere: true,
  },
  {
    id: 'replace',
    category: 'search',
    keys: 'ctrl+r',
    command: 'editor.action.startFindReplaceAction',
    when: EDITOR,
    anywhere: true,
  },
  { id: 'findNext', category: 'search', keys: 'f3', command: 'editor.action.nextMatchFindAction' },
  {
    id: 'findPrevious',
    category: 'search',
    keys: 'shift+f3',
    command: 'editor.action.previousMatchFindAction',
  },
  { id: 'findFiles', category: 'search', keys: 'ctrl+shift+f', action: 'findInFiles' },
  { id: 'replaceFiles', category: 'search', keys: 'ctrl+shift+r', action: 'replaceInFiles' },
  { id: 'project', category: 'panels', keys: 'alt+1', action: 'project' },
  { id: 'runPanel', category: 'panels', keys: 'alt+4', action: 'runPanel' },
  { id: 'problems', category: 'panels', keys: 'alt+6', action: 'problems' },
  { id: 'structure', category: 'panels', keys: 'alt+7', action: 'structure' },
  { id: 'hideTools', category: 'panels', keys: 'shift+escape', action: 'hideTools' },
  { id: 'run', category: 'run', keys: 'shift+f10', action: 'runAll' },
  { id: 'runFile', category: 'run', keys: 'ctrl+shift+f10', action: 'runFile' },
  { id: 'check', category: 'run', keys: 'ctrl+alt+shift+c', action: 'check' },
  { id: 'publish', category: 'run', keys: 'ctrl+shift+s', action: 'publish' },
]

export interface ContributedKeybinding {
  key: string
  command: string
  when?: string
}

// contributed is the editor half of the keymap in the extension manifest's
// shape.
export function contributed(): ContributedKeybinding[] {
  const out: ContributedKeybinding[] = []
  for (const shortcut of KEYMAP) {
    if (!('command' in shortcut)) continue
    out.push(
      shortcut.when
        ? { key: shortcut.keys, command: shortcut.command, when: shortcut.when }
        : { key: shortcut.keys, command: shortcut.command }
    )
  }
  return out
}

// KeyLike is what chordOf reads from a keyboard event.
export interface KeyLike {
  // The physical key: a Russian layout types "т" on KeyN, and the keymap
  // is about keys, not letters.
  code: string
  ctrlKey: boolean
  metaKey: boolean
  altKey: boolean
  shiftKey: boolean
}

const NAMED: Record<string, string> = {
  ArrowLeft: 'left',
  ArrowRight: 'right',
  ArrowUp: 'up',
  ArrowDown: 'down',
  Escape: 'escape',
  Insert: 'insert',
  Enter: 'enter',
  Space: 'space',
  Slash: '/',
}

// keyOf is a physical key's name in the keymap: KeyN is n, Digit1 is 1.
function keyOf(code: string): string {
  const named = NAMED[code]
  if (named) return named
  if (code.startsWith('Key')) return code.slice(3).toLowerCase()
  if (code.startsWith('Digit')) return code.slice(5)
  return code.toLowerCase()
}

// chordOf is an event as a key of the keymap: modifiers in Monaco's order,
// then the key. Cmd counts as Ctrl, as IntelliJ's macOS keymap maps it.
export function chordOf(event: KeyLike): string {
  const parts: string[] = []
  if (event.ctrlKey || event.metaKey) parts.push('ctrl')
  if (event.altKey) parts.push('alt')
  if (event.shiftKey) parts.push('shift')
  parts.push(keyOf(event.code))
  return parts.join('+')
}

// shellActionOf is the shell action bound to a chord, if any.
export function shellActionOf(chord: string): ShellAction | undefined {
  for (const shortcut of KEYMAP) {
    if ('action' in shortcut && shortcut.keys === chord) return shortcut.action
  }
  return undefined
}

// anywhereCommandOf is the editor command a chord runs from outside the
// editor, if any.
export function anywhereCommandOf(chord: string): string | undefined {
  for (const shortcut of KEYMAP) {
    if ('command' in shortcut && shortcut.anywhere && shortcut.keys === chord)
      return shortcut.command
  }
  return undefined
}

// keyLabel is a key as the UI shows it: `Ctrl+Shift+N`, `Shift Shift`.
export function keyLabel(keys: string): string {
  return keys
    .split(' ')
    .map((chord) =>
      chord
        .split('+')
        .map((part) =>
          part.length === 1 ? part.toUpperCase() : part[0]?.toUpperCase() + part.slice(1)
        )
        .join('+')
    )
    .join(' ')
}
