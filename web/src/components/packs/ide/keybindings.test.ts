import { describe, expect, it } from 'vitest'
import en from '@/locales/en/packs.json'
import ru from '@/locales/ru/packs.json'
import {
  anywhereCommandOf,
  chordOf,
  contributed,
  KEYMAP,
  keyLabel,
  shellActionOf,
} from './keybindings'

const key = (
  code: string,
  mods: Partial<Record<'ctrlKey' | 'metaKey' | 'altKey' | 'shiftKey', boolean>> = {}
) => ({
  code,
  ctrlKey: false,
  metaKey: false,
  altKey: false,
  shiftKey: false,
  ...mods,
})

describe('the JetBrains keymap', () => {
  it('has unique ids and unique keys: each is one cheat-sheet line', () => {
    const ids = KEYMAP.map((shortcut) => shortcut.id)
    const keys = KEYMAP.map((shortcut) => shortcut.keys)
    expect(new Set(ids).size).toBe(ids.length)
    expect(new Set(keys).size).toBe(keys.length)
  })

  it('contributes the editor half to Monaco, the when clause only where set', () => {
    const bindings = contributed()
    expect(bindings).toHaveLength(KEYMAP.filter((shortcut) => 'command' in shortcut).length)
    expect(bindings).toContainEqual({
      key: 'ctrl+b',
      command: 'editor.action.revealDefinition',
      when: 'editorTextFocus',
    })
    expect(bindings).toContainEqual({ key: 'ctrl+g', command: 'editor.action.gotoLine' })
    expect(bindings.some((binding) => binding.key === 'shift+f10')).toBe(false)
  })

  it.each([
    ['shift+f10', 'runAll'],
    ['ctrl+shift+f10', 'runFile'],
    ['ctrl+shift+s', 'publish'],
    ['ctrl+shift+n', 'findFile'],
    ['alt+1', 'project'],
    ['ctrl+b', undefined],
  ])('%s is the shell action %s', (chord, action) => {
    expect(shellActionOf(chord)).toBe(action)
  })
})

describe('anywhereCommandOf', () => {
  it.each([
    ['ctrl+f', 'actions.find'],
    ['ctrl+r', 'editor.action.startFindReplaceAction'],
    ['ctrl+b', undefined],
    ['shift+f10', undefined],
  ])('%s runs %s from outside the editor', (chord, command) => {
    expect(anywhereCommandOf(chord)).toBe(command)
  })
})

describe('chordOf', () => {
  it.each([
    [
      'a Russian layout still types Ctrl+Shift+N',
      key('KeyN', { ctrlKey: true, shiftKey: true }),
      'ctrl+shift+n',
    ],
    ['Cmd is Ctrl', key('KeyE', { metaKey: true }), 'ctrl+e'],
    ['a digit', key('Digit1', { altKey: true }), 'alt+1'],
    ['a function key', key('F10', { shiftKey: true }), 'shift+f10'],
    ['an arrow', key('ArrowLeft', { altKey: true }), 'alt+left'],
    ['the slash', key('Slash', { ctrlKey: true }), 'ctrl+/'],
  ])('%s', (_, event, chord) => {
    expect(chordOf(event)).toBe(chord)
  })
})

describe('keyLabel', () => {
  it.each([
    ['ctrl+shift+n', 'Ctrl+Shift+N'],
    ['shift shift', 'Shift Shift'],
    ['alt+f7', 'Alt+F7'],
  ])('%s reads %s', (keys, label) => {
    expect(keyLabel(keys)).toBe(label)
  })
})

describe('the keymap in the locales', () => {
  it.each(KEYMAP.map((shortcut) => shortcut.id))('%s is named in English and Russian', (id) => {
    expect(en.ide.keys).toHaveProperty(id)
    expect(ru.ide.keys).toHaveProperty(id)
  })
})
