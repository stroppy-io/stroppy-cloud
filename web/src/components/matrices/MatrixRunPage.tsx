import { keys } from '@api/queries/keys'
import { type MatrixRun, presetMutations, presetQueries } from '@api/queries/presets'
import { runQueries } from '@api/queries/runs'
import { AppLink } from '@app/AppLink'
import { ErrorState } from '@app/ErrorState'
import { Page } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { KeyValueList } from '@components/KeyValueList'
import { ShareModal } from '@components/ShareModal'
import { Button, Stack, Text, Tooltip } from '@grafana/ui'
import { matrixSubmissionCounts } from '@helpers/matrix-submission'
import { isTerminal } from '@helpers/run-status'
import { formatDateTime } from '@helpers/time'
import { usePackRows } from '@hooks/usePackRows'
import { useTenant } from '@hooks/useTenant'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { type ReactElement, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { type CellRun, MatrixCells } from './MatrixCells'
import { cellCounts, matrixRenderRuns } from './matrix-model'

// One launch of a matrix: every cell it submitted, with the run it made or
// the reason it could not start, and how that run went. The runs themselves
// are the ordinary run list, narrowed to this launch.
export function MatrixRunPage({ slug, id }: { slug: string; id: string }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const { can } = useTenant()
  const [sharing, setSharing] = useState(false)
  const [retryKey, setRetryKey] = useState(() => crypto.randomUUID())
  const run = useQuery(presetQueries.matrixRun(slug, id))
  const hasLiveCells = (pages: readonly { data: readonly CellRun[] }[]) =>
    pages.some((page) => page.data.some((row) => !isTerminal(row.status)))
  const runs = useInfiniteQuery({
    ...runQueries.list(slug, { matrix_run_id: id, limit: 200, sort: 'created_at' }),
    refetchInterval: (query) => (hasLiveCells(query.state.data?.pages ?? []) ? 5000 : false),
  })
  const summary = useQuery({
    ...presetQueries.matrixRunSummary(slug, id),
    refetchInterval: hasLiveCells(runs.data?.pages ?? []) ? 5000 : false,
  })
  const comparisons = useMemo(
    () => new Map(summary.data?.cells.map((cell) => [cell.index, cell])),
    [summary.data]
  )
  const statusOf = useMemo(() => {
    const statuses = new Map<string, CellRun>()
    for (const page of runs.data?.pages ?? []) {
      for (const row of page.data) statuses.set(row.id, row)
    }
    return statuses
  }, [runs.data])
  const cells = run.data?.cells
  const packageRuns = useMemo(() => matrixRenderRuns(cells ?? [], statusOf), [cells, statusOf])
  const packRows = usePackRows(
    { slug },
    packageRuns,
    packageRuns.some((row) => !isTerminal(row.status)),
    false
  )

  const reread = async () => {
    await Promise.all([client.invalidateQueries({ queryKey: keys.t(slug) }), run.refetch()])
  }
  const stop = useMutation({
    mutationFn: () => presetMutations.stopMatrixRun(slug, id),
    onSuccess: reread,
    onError: (e) => toast.error(e),
  })
  const retry = useMutation({
    mutationFn: () => presetMutations.retryMatrixRun(slug, id, retryKey),
    onSuccess: async () => {
      setRetryKey(crypto.randomUUID())
      await reread()
    },
    onError: (e) => {
      // A retry that did not go through is over; the next try is a new one.
      setRetryKey(crypto.randomUUID())
      toast.error(e)
    },
  })

  if (run.isPending || run.isError || !run.data) {
    return (
      <Page width="wide">
        {run.isError ? (
          <ErrorState error={run.error} onRetry={() => void run.refetch()} />
        ) : (
          <Text color="secondary">{t('common.misc.loading')}</Text>
        )}
      </Page>
    )
  }

  const submission: MatrixRun = run.data
  const { launched, refused } = matrixSubmissionCounts(submission.cells)
  const { live, toRetry } = cellCounts(submission.cells, (runID) => statusOf.get(runID)?.status)
  const openRuns = (
    <Button
      variant="secondary"
      icon="play"
      onClick={() =>
        void navigate({
          to: '/t/$slug/runs',
          params: { slug },
          search: { matrixRun: submission.id },
        })
      }
    >
      {t('matrices.run.openRuns', { count: launched })}
    </Button>
  )

  return (
    <Page width="wide">
      <PageHeader
        icon="layer-group"
        title={submission.name}
        subtitle={t('matrices.run.subtitle')}
        actions={
          <Stack alignItems="center" gap={1}>
            {can('run') && (
              <>
                <Action off={toRetry === 0} reason={t('matrices.run.nothingToRetry')}>
                  <Button
                    variant="secondary"
                    icon="repeat"
                    disabled={toRetry === 0 || retry.isPending}
                    onClick={() => retry.mutate()}
                  >
                    {t('matrices.run.retry', { count: toRetry })}
                  </Button>
                </Action>
                <Action off={live === 0} reason={t('matrices.run.nothingToStop')}>
                  <Button
                    variant="secondary"
                    icon="times"
                    disabled={live === 0 || stop.isPending}
                    onClick={() => stop.mutate()}
                  >
                    {t('matrices.run.stop')}
                  </Button>
                </Action>
              </>
            )}
            {can('run') && (
              <Button variant="secondary" icon="share-alt" onClick={() => setSharing(true)}>
                {t('common.actions.share')}
              </Button>
            )}
            {openRuns}
          </Stack>
        }
      />
      <Stack direction="column" gap={3}>
        <KeyValueList
          items={[
            {
              label: t('matrices.run.matrix'),
              value: (
                <AppLink to="/t/$slug/matrices/$id" params={{ slug, id: submission.matrix_id }}>
                  {submission.name}
                </AppLink>
              ),
            },
            { label: t('matrices.list.launchedAt'), value: formatDateTime(submission.created_at) },
            { label: t('matrices.list.cells'), value: String(submission.cells.length) },
            { label: t('matrices.run.launched'), value: String(launched) },
            { label: t('matrices.list.refused'), value: String(refused) },
          ]}
        />
        {summary.error ? (
          <ErrorState error={summary.error} onRetry={() => void summary.refetch()} compact />
        ) : summary.data?.previous_id ? (
          <AppLink to="/t/$slug/matrix-runs/$id" params={{ slug, id: summary.data.previous_id }}>
            {t('matrices.run.previous')}
          </AppLink>
        ) : summary.data ? (
          <Text color="secondary">{t('matrices.run.noPrevious')}</Text>
        ) : null}
        <MatrixCells
          slug={slug}
          cells={submission.cells}
          runs={statusOf}
          packRows={packRows}
          comparisons={comparisons}
        />
      </Stack>
      {sharing && (
        <ShareModal
          isOpen
          configs={false}
          defaultTitle={submission.name}
          onClose={() => setSharing(false)}
          onCreate={(body) => presetMutations.shareMatrixRun(slug, id, body)}
        />
      )}
    </Page>
  )
}

// An action that cannot be used says why under the pointer; one that can
// carries no tip.
function Action({
  off,
  reason,
  children,
}: {
  off: boolean
  reason: string
  children: ReactElement
}) {
  return off ? <Tooltip content={reason}>{children}</Tooltip> : children
}
