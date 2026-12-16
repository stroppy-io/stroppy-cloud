import { packQueries } from '@api/queries/packs'
import { testTexts } from '@helpers/pack-texts'
import { formRelease, parseTestAddress } from '@helpers/test-address'
import { useQuery } from '@tanstack/react-query'
import { usePackDictionaries } from './usePackDictionaries'
import { useStableCallback } from './useStableCallback'

// The names a test's own package gives its inputs, for the tests a list
// shows: `name(test, key)` is the input's word in the reader's language, or
// the key itself until the words are read or when the package has none.
export function useInputWords(slug: string, tests: readonly string[]) {
  const packs = useQuery(packQueries.list(slug))
  const releaseOf = new Map<string, string>()
  for (const test of tests) {
    const at = parseTestAddress(test)
    const pkg = at && packs.data?.data.find((p) => p.owner === at.owner && p.name === at.name)
    const version = at && formRelease(at, pkg)
    if (at && version) releaseOf.set(test, `${at.owner}/${at.name}@${version}`)
  }
  const dictionaries = usePackDictionaries(slug, [...releaseOf.values()])
  return useStableCallback((test: string, key: string) => {
    const release = releaseOf.get(test)
    const at = parseTestAddress(test)
    const words = release && at ? dictionaries.get(release) : undefined
    return (words && testTexts(words, at?.key ?? '').get(`inputs.${key}`)) ?? key
  })
}
