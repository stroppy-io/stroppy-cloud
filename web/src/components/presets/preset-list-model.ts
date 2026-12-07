import type { Preset } from '@api/queries/presets'

// The presets whose name, description or test carries the query, in any
// letter case; an empty query keeps all.
export function filterPresets(presets: Preset[], q: string | undefined): Preset[] {
  const needle = q?.trim().toLowerCase()
  if (!needle) return presets
  return presets.filter((preset) =>
    `${preset.name} ${preset.description ?? ''} ${preset.test}`.toLowerCase().includes(needle)
  )
}
