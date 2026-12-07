import { presetQueries } from '@api/queries/presets'
import { useQueries } from '@tanstack/react-query'
import type { InputKinds } from './matrix-model'

// What kind of value each input of the presets takes — `int`, `str`, `bool`
// — by key, read from the tests the presets name now. An input of two
// presets keeps the kind it has in the first of them.
export function useInputKinds(slug: string, presetIds: readonly string[]): InputKinds {
  const described = useQueries({ queries: presetIds.map((id) => presetQueries.describe(slug, id)) })

  const kinds = new Map<string, string>()
  for (const result of described) {
    for (const input of result.data?.manifest.inputs ?? []) {
      if (!kinds.has(input.key)) kinds.set(input.key, input.kind)
    }
  }

  return kinds
}
