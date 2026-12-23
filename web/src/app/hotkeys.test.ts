import { expect, it } from 'vitest'
import { HOTKEYS } from './hotkeys'

it('goes to every section of the tenant', () => {
  expect(HOTKEYS.filter((entry) => entry.group === 'goto').map((entry) => entry.labelKey)).toEqual([
    'dashboard',
    'runs',
    'tests',
    'presets',
    'matrices',
    'packs',
    'settings',
  ])
  expect(HOTKEYS.find((entry) => entry.keys === 'n')?.labelKey).toBe('shortcutNewPreset')
})
