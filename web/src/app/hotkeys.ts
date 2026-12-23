// GitHub-style keyboard navigation, registered once in AppShell.
export interface HotkeyDef {
  keys: string
  // i18n key under nav.*
  labelKey: string
  group: 'goto' | 'global'
}

export const GOTO = [
  { key: 'D', labelKey: 'dashboard', to: '/t/$slug' },
  { key: 'R', labelKey: 'runs', to: '/t/$slug/runs' },
  { key: 'T', labelKey: 'tests', to: '/t/$slug/tests' },
  { key: 'E', labelKey: 'presets', to: '/t/$slug/presets' },
  { key: 'U', labelKey: 'matrices', to: '/t/$slug/matrices' },
  { key: 'P', labelKey: 'packs', to: '/t/$slug/packs' },
  { key: 'S', labelKey: 'settings', to: '/t/$slug/settings' },
] as const

export const HOTKEYS: HotkeyDef[] = [
  ...GOTO.map(({ key, labelKey }) => ({
    keys: `g ${key.toLowerCase()}`,
    labelKey,
    group: 'goto' as const,
  })),
  { keys: '/', labelKey: 'shortcutSearch', group: 'global' },
  { keys: 'n', labelKey: 'shortcutNewPreset', group: 'global' },
  { keys: '?', labelKey: 'shortcutHelp', group: 'global' },
  { keys: 'Escape', labelKey: 'shortcutClose', group: 'global' },
]
