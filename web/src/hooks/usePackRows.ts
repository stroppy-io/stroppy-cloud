import { type PackListSurface, packRunQueries } from '@api/queries/pack-runs'
import type { Run, Schemas } from '@api/types'
import { type PackRows, packRowBatches, packRowsOf } from '@helpers/pack-rows'
import { useQueries } from '@tanstack/react-query'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

// How often the cells of a live package run are read again.
const liveRefresh = 10_000

// Where a list is read: a tenant's own, or the platform's across tenants.
export type PackRowsScope = { slug: string; surface?: PackListSurface } | 'admin'

function combineRows(queries: readonly { data?: Schemas['PackRenderedSet'] }[]): PackRows {
  return packRowsOf(...queries.map(({ data }) => data))
}

// Package cells of a list of runs: each pinned test names its `pages.row`.
// Queries use the render endpoint's batch limit and keep earlier batches cached.
// `refresh` is the list's own interval once nothing is live.
export function usePackRows(
  scope: PackRowsScope,
  runs: readonly Pick<Run, 'id' | 'pack'>[],
  live: boolean,
  refresh: false | number
): PackRows {
  const { i18n } = useTranslation()
  const batches = useMemo(() => packRowBatches(runs.filter((r) => r.pack).map((r) => r.id)), [runs])
  const locale = i18n.language.split('-')[0] === 'ru' ? 'ru' : 'en'
  return useQueries({
    queries: batches.map((ids) => ({
      ...(scope === 'admin'
        ? packRunQueries.adminSet(ids, locale, live)
        : packRunQueries.set(scope.slug, ids, locale, live, scope.surface)),
      refetchInterval: live ? liveRefresh : refresh,
    })),
    combine: combineRows,
  })
}
