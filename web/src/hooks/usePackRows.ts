import { type PackListSurface, packRunQueries } from '@api/queries/pack-runs'
import type { Run, Schemas } from '@api/types'
import { type PackRows, packRowBatches, packRowsOf } from '@helpers/pack-rows'
import { keepPreviousData, useQueries } from '@tanstack/react-query'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

// How often the cells of a live package run are read again.
const liveRefresh = 10_000

// Where a list is read: a tenant's own, or the platform's across tenants.
export type PackRowsScope = { slug: string; surface?: PackListSurface } | 'admin'

function combineRows(queries: readonly { data?: Schemas['PackRenderedSet'] }[]): PackRows {
  return packRowsOf(...queries.map(({ data }) => data))
}

// The queries of a list's cells: one per batch of package runs, by the
// render endpoint's limit. The key names every run, so another list of runs
// is another query: until it answers, a batch keeps the cells it had, and
// the list does not lose its package columns between two of its refreshes.
// `refresh` is the list's own interval once nothing is live.
export function packRowQueries(
  scope: PackRowsScope,
  runs: readonly string[],
  locale: Schemas['PackRenderRequest']['locale'],
  live: boolean,
  refresh: false | number
) {
  return packRowBatches(runs).map((ids) => ({
    ...(scope === 'admin'
      ? packRunQueries.adminSet(ids, locale, live)
      : packRunQueries.set(scope.slug, ids, locale, live, scope.surface)),
    refetchInterval: live ? liveRefresh : refresh,
    placeholderData: keepPreviousData,
  }))
}

// Package cells of a list of runs: each pinned test names its `pages.row`.
export function usePackRows(
  scope: PackRowsScope,
  runs: readonly Pick<Run, 'id' | 'pack'>[],
  live: boolean,
  refresh: false | number
): PackRows {
  const { i18n } = useTranslation()
  const ids = useMemo(() => runs.filter((r) => r.pack).map((r) => r.id), [runs])
  const locale = i18n.language.split('-')[0] === 'ru' ? 'ru' : 'en'
  return useQueries({
    queries: packRowQueries(scope, ids, locale, live, refresh),
    combine: combineRows,
  })
}
