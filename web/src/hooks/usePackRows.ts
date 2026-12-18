import { type PackListSurface, packRunQueries } from '@api/queries/pack-runs'
import type { Run, Schemas } from '@api/types'
import { noPackRows, type PackRows, packRowBatches, packRowsOf } from '@helpers/pack-rows'
import { isTerminal } from '@helpers/run-status'
import { useQueries } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

// How often the cells of a live package run are read again.
const liveRefresh = 10_000

// Where a list is read: a tenant's own, or the platform's across tenants.
export type PackRowsScope = { slug: string; surface?: PackListSurface } | 'admin'

function combineRows(queries: readonly { data?: Schemas['PackRenderedSet'] }[]): PackRows {
  return packRowsOf(...queries.map(({ data }) => data))
}

// A run of a list as its cells are read: live ones change, finished ones not.
export type PackRowRun = Pick<Run, 'id'> & Partial<Pick<Run, 'status'>>

// The queries of a list's cells: the live runs apart from the finished ones,
// each group in batches by the render endpoint's limit. A finished run's
// cells do not change, so the live interval reads only the live runs;
// `refresh` is the list's own interval for the rest. The key names every
// run, so another list of runs is another query.
export function packRowQueries(
  scope: PackRowsScope,
  runs: readonly PackRowRun[],
  locale: Schemas['PackRenderRequest']['locale'],
  refresh: false | number
) {
  const groups: [boolean, string[]][] = [
    [true, runs.filter((r) => !isTerminal(r.status)).map((r) => r.id)],
    [false, runs.filter((r) => isTerminal(r.status)).map((r) => r.id)],
  ]
  return groups.flatMap(([live, ids]) =>
    packRowBatches(ids).map((batch) => ({
      ...(scope === 'admin'
        ? packRunQueries.adminSet(batch, locale, live)
        : packRunQueries.set(scope.slug, batch, locale, live, scope.surface)),
      refetchInterval: live ? liveRefresh : refresh,
    }))
  )
}

// The cells a list shows: what the render answered for the runs on it and,
// while nothing did, what it answered before. A list that changes its runs
// (another page, a filter, a run more) reads itself again and only then its
// cells: from one answer to the next it keeps the columns it had.
export function packRowsShown(loaded: PackRows, had: PackRows): PackRows {
  return loaded.pages.size > 0 ? loaded : had
}

// Package cells of a list of runs: each pinned test names its `pages.row`.
export function usePackRows(
  scope: PackRowsScope,
  runs: readonly (PackRowRun & Pick<Run, 'pack'>)[],
  refresh: false | number
): PackRows {
  const { i18n } = useTranslation()
  const packRuns = useMemo(() => runs.filter((r) => r.pack), [runs])
  const locale = i18n.language.split('-')[0] === 'ru' ? 'ru' : 'en'
  const loaded = useQueries({
    queries: packRowQueries(scope, packRuns, locale, refresh),
    combine: combineRows,
  })

  // What the list had before its runs changed, kept with the tenant it
  // belongs to: another tenant's list starts with none of this one.
  const where = scope === 'admin' ? 'admin' : scope.slug
  const [last, setLast] = useState({ where, rows: noPackRows })
  const shown = packRowsShown(loaded, last.where === where ? last.rows : noPackRows)

  useEffect(() => {
    if (loaded.pages.size > 0) setLast({ where, rows: loaded })
  }, [loaded, where])

  return shown
}
