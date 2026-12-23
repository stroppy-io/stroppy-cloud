import { runQueries } from '@api/queries/runs'
import type { Run } from '@api/types'
import { AppLink } from '@app/AppLink'
import { col } from '@components/DataTable/columns'
import { DataTable, type DataTableColumn } from '@components/DataTable/DataTable'
import { ResultsCell, RunCell, SetupCell } from '@components/runs/list/RunListCells'
import { runListSearchSchema, toRunListQuery } from '@components/runs/run-list-search'
import { useNow } from '@hooks/useNow'
import { useInfiniteQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

const REFRESH_MS = 5_000

// The newest runs of a test, as the run list shows them; the whole history
// with its filters is the run list's.
export function TestRuns({ slug, test }: { slug: string; test: string }) {
  const { t } = useTranslation()
  const query = useMemo(
    () => toRunListQuery(runListSearchSchema.parse({ test, sort: 'created_at', size: 25 })),
    [test]
  )
  const list = useInfiniteQuery({ ...runQueries.list(slug, query), refetchInterval: REFRESH_MS })
  const rows = useMemo(() => list.data?.pages.flatMap((page) => page.data) ?? [], [list.data])
  const now = useNow(
    1000,
    rows.some((run) => run.status === 'running' || run.status === 'cancelling')
  )
  const columns = useMemo<DataTableColumn<Run>[]>(
    () => [
      col.custom<Run>({
        id: 'run',
        header: t('runs.columns.name'),
        width: '28%',
        minWidth: 340,
        cell: (run) => <RunCell run={run} slug={slug} now={now} />,
      }),
      col.custom<Run>({
        id: 'setup',
        header: t('runs.columns.setup'),
        width: '44%',
        minWidth: 400,
        cell: (run) => <SetupCell run={run} slug={slug} />,
      }),
      col.custom<Run>({
        id: 'results',
        header: t('runs.columns.metrics'),
        width: '28%',
        minWidth: 300,
        cell: (run) => <ResultsCell run={run} slug={slug} />,
      }),
    ],
    [t, slug, now]
  )
  return (
    <DataTable<Run>
      fill
      rowAlign="top"
      columns={columns}
      data={rows}
      getRowId={(run) => run.id}
      loading={list.isPending}
      error={list.error}
      onRetry={() => void list.refetch()}
      rowHref={(run) => `/t/${slug}/runs/${run.id}`}
      empty={{ message: t('tests.noRuns') }}
      footer={
        rows.length > 0 && (
          <AppLink to="/t/$slug/runs" params={{ slug }} search={{ test }}>
            {t('tests.allRuns')}
          </AppLink>
        )
      }
      aria-label={t('nav.runs')}
    />
  )
}
