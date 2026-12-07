import { packRunQueries } from '@api/queries/pack-runs'
import type { Run } from '@api/types'
import { type PackRows, packRowsOf } from '@helpers/pack-rows'
import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

// How often the cells of a live package run are read again.
const liveRefresh = 10_000

// Where a list is read: a tenant's own, or the platform's across tenants.
export type PackRowsScope = { slug: string } | 'admin'

// The package cells of a list of runs: `pages.row` of each package run's
// pinned test, read for the whole list in one call; a live run's cells
// follow it. `refresh` is the list's own interval once nothing is live.
export function usePackRows(
  scope: PackRowsScope,
  runs: readonly Pick<Run, 'id' | 'pack'>[],
  live: boolean,
  refresh: false | number
): PackRows {
  const { i18n } = useTranslation()
  const ids = useMemo(() => runs.filter((r) => r.pack).map((r) => r.id), [runs])
  const locale = i18n.language.split('-')[0] === 'ru' ? 'ru' : 'en'
  const options =
    scope === 'admin'
      ? packRunQueries.adminSet(ids, locale, live)
      : packRunQueries.set(scope.slug, ids, locale, live)
  const set = useQuery({
    ...options,
    enabled: ids.length > 0,
    refetchInterval: live ? liveRefresh : refresh,
  })

  return useMemo(() => packRowsOf(set.data), [set.data])
}
