import { packQueries } from '@api/queries/packs'
import { testQueries } from '@api/queries/tests'
import { formRelease, type TestAddress } from '@helpers/test-address'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

export type TestSource = ReturnType<typeof useTestSource>

const noTexts: ReadonlyMap<string, string> = new Map()

// Everything the form needs about the test a preset runs: the tests to
// choose from, the releases of the chosen one, the release whose form the
// inputs follow, and that release's words in the reader's language. A caller
// that needs it only now and then switches it off.
export function useTestSource(slug: string, at: TestAddress | undefined, enabled = true) {
  const { i18n } = useTranslation()
  const owner = at?.owner ?? ''
  const name = at?.name ?? ''
  const list = useQuery({ ...testQueries.list(slug), enabled })
  const entry =
    at && list.data?.data.find(({ test }) => test.owner === at.owner && test.name === at.name)?.test
  const detail = useQuery({ ...packQueries.detail(slug, owner, name), enabled: enabled && !!at })

  const version = at ? formRelease(at, entry) : undefined
  const release = useQuery({
    ...packQueries.release(slug, owner, name, version ?? ''),
    enabled: enabled && !!at && !!version,
  })
  const words = useQuery({
    ...packQueries.texts(slug, owner, name, version ?? '', i18n.language),
    enabled: enabled && !!at && !!version,
  })

  return {
    choices: list.data?.data ?? [],
    // What the list says of the chosen test: its title before its release is read.
    entry,
    versions: detail.data?.versions ?? [],
    release: release.data,
    texts: words.data ?? noTexts,
    // The test the preset would run, once its release is read, and its address.
    test: release.data?.test,
    address: release.data?.test ? at : undefined,
    loading:
      list.isPending ||
      (at && detail.isPending) ||
      (!!version && (release.isPending || words.isPending)),
    error: list.error ?? detail.error ?? release.error ?? words.error,
    // A major line before the test's first stable release names no form.
    noStableRelease: !!at && list.isSuccess && !version,
  }
}
