import { packQueries } from '@api/queries/packs'
import { testTexts } from '@components/packs/pack-launch'
import { formRelease, type TestAddress } from '@helpers/test-address'
import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

export type TestSource = ReturnType<typeof useTestSource>

// Everything the form needs about the test a preset runs: the packages to
// choose from, the release lines of the chosen one, the tests of the release
// whose form the inputs follow, and that release's words in the reader's
// language. A caller that needs it only now and then switches it off.
export function useTestSource(slug: string, at: TestAddress | undefined, enabled = true) {
  const { i18n } = useTranslation()
  const owner = at?.owner ?? ''
  const name = at?.name ?? ''
  const packs = useQuery({ ...packQueries.list(slug), enabled })
  const pkg = at && packs.data?.data.find((p) => p.owner === at.owner && p.name === at.name)
  const detail = useQuery({ ...packQueries.detail(slug, owner, name), enabled: enabled && !!at })

  const version = at ? formRelease(at, pkg) : undefined
  const release = useQuery({
    ...packQueries.release(slug, owner, name, version ?? ''),
    enabled: enabled && !!at && !!version,
  })
  const words = useQuery({
    ...packQueries.texts(slug, owner, name, version ?? '', i18n.language),
    enabled: enabled && !!at && !!version && !!release.data?.manifest.locales,
  })

  const tests = release.data?.tests ?? []
  const chosen = at && (tests.find((candidate) => candidate.key === at.key) ?? tests[0])
  const chosenKey = chosen?.key
  // The words of the chosen test: its inputs as the packages that declared
  // them name them.
  const texts = useMemo(
    () => (words.data && chosenKey ? testTexts(words.data, chosenKey) : new Map<string, string>()),
    [words.data, chosenKey]
  )

  return {
    packs: packs.data?.data ?? [],
    versions: detail.data?.versions ?? [],
    release: release.data,
    tests,
    texts,
    // The test the preset would run — the chosen one, else the package's
    // first — and the complete address that names it.
    test: chosen,
    address: at && chosen ? { ...at, key: chosen.key } : undefined,
    // The words are asked for only of a release that has a dictionary: a
    // request never made is not "loading".
    loading:
      packs.isPending ||
      (at && detail.isPending) ||
      (!!version && release.isPending) ||
      words.fetchStatus === 'fetching',
    error: packs.error ?? detail.error ?? release.error ?? words.error,
    // A major line before the package's first stable release names no form.
    noStableRelease: !!at && !version,
  }
}
