import { describe, expect, it } from 'vitest'
import { contributed, KEYMAP } from './keybindings'

describe('the JetBrains keymap', () => {
  it('has unique ids: each is one cheat-sheet line', () => {
    const ids = KEYMAP.map((shortcut) => shortcut.id)
    expect(new Set(ids).size).toBe(ids.length)
  })

  it('contributes every line with its when clause only when it has one', () => {
    const bindings = contributed()
    expect(bindings).toHaveLength(KEYMAP.length)
    expect(bindings.find((b) => b.command === 'editor.action.revealDefinition')).toEqual({
      key: 'ctrl+b',
      command: 'editor.action.revealDefinition',
      when: 'editorTextFocus',
    })
    expect(
      bindings.find((b) => b.command === 'workbench.action.quickOpen' && b.key === 'ctrl+shift+n')
    ).toEqual({ key: 'ctrl+shift+n', command: 'workbench.action.quickOpen' })
  })

  it('runs the tests and publishes from the keys IntelliJ runs and saves with', () => {
    expect(KEYMAP.find((s) => s.id === 'run')).toMatchObject({
      keys: 'shift+f10',
      command: 'stroppy.packTest.run',
    })
    expect(KEYMAP.find((s) => s.id === 'publish')).toMatchObject({ keys: 'ctrl+shift+s' })
  })
})
