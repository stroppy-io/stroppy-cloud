import { presetQueries } from '@api/queries/presets'
import { useQueries } from '@tanstack/react-query'
import { sharedKinds } from './matrix-model'

// What kind of value each input of the presets takes — `int`, `str`, `bool`
// — by key, read from the tests the presets name now. An input of two
// presets is offered only if both declare the same kind.
export function useInputKinds(slug: string, presetIds: readonly string[]) {
  const described = useQueries({ queries: presetIds.map((id) => presetQueries.describe(slug, id)) })

  const error = described.find((item) => item.isError)?.error
  const groups = described.map((result) => result.data?.manifest.inputs ?? [])
  return {
    kinds: sharedKinds(groups),
    loading: described.some((item) => item.isPending),
    error,
    groups,
  }
}
