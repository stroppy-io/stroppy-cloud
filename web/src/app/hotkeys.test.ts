import { expect, it } from 'vitest'
import { HOTKEYS } from './hotkeys'

it('offers package navigation instead of the legacy library and suite shortcuts', () => {
  expect(HOTKEYS.filter((entry) => entry.group === 'goto').map((entry) => entry.labelKey)).toEqual([
    'dashboard',
    'runs',
    'presets',
    'matrices',
    'packs',
    'settings',
  ])
  expect(HOTKEYS.find((entry) => entry.keys === 'n')?.labelKey).toBe('shortcutNewPreset')
})
