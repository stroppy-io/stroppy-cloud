// The editor's keymap follows IntelliJ IDEA's defaults, contributed to the
// workbench as extension keybindings (they win over VS Code's own). Each
// line is also the cheat sheet: `packs.ide.keys.<id>` names it in the UI.

export interface Shortcut {
  id: string
  category: 'navigate' | 'edit' | 'search' | 'panels' | 'run'
  // The VS Code key string (keybindings.json syntax); a space is a chord.
  keys: string
  command: string
  when?: string
}

export const KEYMAP: readonly Shortcut[] = [
  { id: 'file', category: 'navigate', keys: 'ctrl+shift+n', command: 'workbench.action.quickOpen' },
  {
    id: 'everywhere',
    category: 'navigate',
    keys: 'shift shift',
    command: 'workbench.action.quickOpen',
  },
  {
    id: 'symbol',
    category: 'navigate',
    keys: 'ctrl+n',
    command: 'workbench.action.showAllSymbols',
  },
  { id: 'recent', category: 'navigate', keys: 'ctrl+e', command: 'workbench.action.openRecent' },
  {
    id: 'action',
    category: 'navigate',
    keys: 'ctrl+shift+a',
    command: 'workbench.action.showCommands',
  },
  { id: 'line', category: 'navigate', keys: 'ctrl+g', command: 'workbench.action.gotoLine' },
  {
    id: 'declaration',
    category: 'navigate',
    keys: 'ctrl+b',
    command: 'editor.action.revealDefinition',
    when: 'editorTextFocus',
  },
  {
    id: 'typeDeclaration',
    category: 'navigate',
    keys: 'ctrl+alt+b',
    command: 'editor.action.goToTypeDefinition',
    when: 'editorTextFocus',
  },
  {
    id: 'usages',
    category: 'navigate',
    keys: 'alt+f7',
    command: 'editor.action.referenceSearch.trigger',
    when: 'editorTextFocus',
  },
  {
    id: 'callHierarchy',
    category: 'navigate',
    keys: 'ctrl+alt+h',
    command: 'editor.showCallHierarchy',
    when: 'editorTextFocus',
  },
  {
    id: 'lastEdit',
    category: 'navigate',
    keys: 'ctrl+shift+backspace',
    command: 'workbench.action.navigateToLastEditLocation',
  },
  { id: 'back', category: 'navigate', keys: 'alt+left', command: 'workbench.action.navigateBack' },
  {
    id: 'forward',
    category: 'navigate',
    keys: 'alt+right',
    command: 'workbench.action.navigateForward',
  },
  {
    id: 'newFile',
    category: 'edit',
    keys: 'alt+insert',
    command: 'welcome.showNewFileEntries',
    when: '!editorTextFocus',
  },
  {
    id: 'reformat',
    category: 'edit',
    keys: 'ctrl+alt+l',
    command: 'editor.action.formatDocument',
    when: 'editorTextFocus && !editorReadonly',
  },
  {
    id: 'rename',
    category: 'edit',
    keys: 'shift+f6',
    command: 'editor.action.rename',
    when: 'editorTextFocus',
  },
  {
    id: 'duplicate',
    category: 'edit',
    keys: 'ctrl+d',
    command: 'editor.action.copyLinesDownAction',
    when: 'editorTextFocus && !editorHasSelection',
  },
  {
    id: 'addSelection',
    category: 'edit',
    keys: 'alt+j',
    command: 'editor.action.addSelectionToNextFindMatch',
    when: 'editorTextFocus',
  },
  {
    id: 'deleteLine',
    category: 'edit',
    keys: 'ctrl+y',
    command: 'editor.action.deleteLines',
    when: 'editorTextFocus',
  },
  { id: 'redo', category: 'edit', keys: 'ctrl+shift+z', command: 'redo' },
  {
    id: 'extend',
    category: 'edit',
    keys: 'ctrl+w',
    command: 'editor.action.smartSelect.expand',
    when: 'editorTextFocus',
  },
  {
    id: 'shrink',
    category: 'edit',
    keys: 'ctrl+shift+w',
    command: 'editor.action.smartSelect.shrink',
    when: 'editorTextFocus',
  },
  {
    id: 'moveUp',
    category: 'edit',
    keys: 'alt+shift+up',
    command: 'editor.action.moveLinesUpAction',
    when: 'editorTextFocus',
  },
  {
    id: 'moveDown',
    category: 'edit',
    keys: 'alt+shift+down',
    command: 'editor.action.moveLinesDownAction',
    when: 'editorTextFocus',
  },
  { id: 'close', category: 'edit', keys: 'ctrl+f4', command: 'workbench.action.closeActiveEditor' },
  { id: 'find', category: 'search', keys: 'ctrl+f', command: 'actions.find' },
  {
    id: 'replace',
    category: 'search',
    keys: 'ctrl+r',
    command: 'editor.action.startFindReplaceAction',
  },
  { id: 'findNext', category: 'search', keys: 'f3', command: 'editor.action.nextMatchFindAction' },
  {
    id: 'findPrevious',
    category: 'search',
    keys: 'shift+f3',
    command: 'editor.action.previousMatchFindAction',
  },
  {
    id: 'findFiles',
    category: 'search',
    keys: 'ctrl+shift+f',
    command: 'workbench.action.findInFiles',
  },
  {
    id: 'replaceFiles',
    category: 'search',
    keys: 'ctrl+shift+r',
    command: 'workbench.action.replaceInFiles',
  },
  { id: 'nextProblem', category: 'search', keys: 'f2', command: 'editor.action.marker.next' },
  {
    id: 'previousProblem',
    category: 'search',
    keys: 'shift+f2',
    command: 'editor.action.marker.prev',
  },
  { id: 'explorer', category: 'panels', keys: 'alt+1', command: 'workbench.view.explorer' },
  { id: 'runPanel', category: 'panels', keys: 'alt+4', command: 'workbench.view.testing' },
  { id: 'problems', category: 'panels', keys: 'alt+6', command: 'workbench.panel.markers.view' },
  { id: 'run', category: 'run', keys: 'shift+f10', command: 'stroppy.packTest.run' },
  {
    id: 'runFile',
    category: 'run',
    keys: 'ctrl+shift+f10',
    command: 'stroppy.packTest.runFile',
    when: 'resourceLangId == starlark',
  },
  { id: 'publish', category: 'run', keys: 'ctrl+shift+s', command: 'stroppy.pack.publish' },
]

export interface ContributedKeybinding {
  key: string
  command: string
  when?: string
}

// contributed is the keymap in the extension manifest's shape.
export function contributed(): ContributedKeybinding[] {
  return KEYMAP.map(({ keys, command, when }) =>
    when ? { key: keys, command, when } : { key: keys, command }
  )
}
