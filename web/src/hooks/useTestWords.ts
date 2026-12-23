import { testQueries } from '@api/queries/tests'
import type { Run } from '@api/types'
import { formRelease, parseTestAddress } from '@helpers/test-address'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { usePackDictionaries } from './usePackDictionaries'
import { useStableCallback } from './useStableCallback'

type LiveRun = Pick<Run, 'pack' | 'summary'>

// The words tests give their parts, for the tests a page shows:
// `word(test, 'steps.fill')` in the reader's language. Nothing until the
// words are read or when the test has none.
export function useTestWords(slug: string, tests: readonly string[]) {
  const known = useQuery({ ...testQueries.list(slug), enabled: tests.length > 0 })
  const releaseOf = new Map<string, string>()
  for (const test of tests) {
    const at = parseTestAddress(test)
    const entry =
      at && known.data?.data.find(({ test: t }) => t.owner === at.owner && t.name === at.name)
    const version = at && formRelease(at, entry?.test)
    if (at && version) releaseOf.set(test, `${at.owner}/${at.name}@${version}`)
  }
  const dictionaries = usePackDictionaries(slug, [...releaseOf.values()])
  return useStableCallback((test: string, text: string) => {
    const release = releaseOf.get(test)
    return release ? dictionaries.get(release)?.get(text) : undefined
  })
}

// The words of the inputs of a list of tests, a switch read as yes or no.
export function useInputWords(slug: string, tests: readonly string[]) {
  const { t } = useTranslation()
  const word = useTestWords(slug, tests)
  return useStableCallback((test: string, text: string) => {
    const own = word(test, text)
    if (own) return own
    if (text.endsWith('.true')) return t('common.misc.yes')
    return text.endsWith('.false') ? t('common.misc.no') : undefined
  })
}

// The name the test of a live run gives the step it is in.
export function useStepWords(slug: string, runs: readonly LiveRun[]) {
  const word = useTestWords(
    slug,
    runs.flatMap((run) => (run.pack && run.summary?.pack_step ? [run.pack.test] : []))
  )
  return useStableCallback((run: LiveRun) =>
    run.pack && run.summary?.pack_step
      ? word(run.pack.test, `steps.${run.summary.pack_step.key}`)
      : undefined
  )
}
