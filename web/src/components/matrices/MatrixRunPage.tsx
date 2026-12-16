import { keys } from '@api/queries/keys'
import { type MatrixRun, presetMutations, presetQueries } from '@api/queries/presets'
import { runQueries } from '@api/queries/runs'
import { AppLink } from '@app/AppLink'
import { ErrorState } from '@app/ErrorState'
import { Page } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { ShareModal } from '@components/ShareModal'
import { PageSkeleton } from '@components/Skeleton'
import {
  Button,
  ConfirmModal,
  IconButton,
  RadioButtonGroup,
  Stack,
  Text,
  Tooltip,
} from '@grafana/ui'
import { matrixSubmissionCounts } from '@helpers/matrix-submission'
import { isTerminal } from '@helpers/run-status'
import { formatDateTime } from '@helpers/time'
import { usePackRows } from '@hooks/usePackRows'
import { useTenant } from '@hooks/useTenant'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { type ReactElement, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { type CellRun, MatrixCellGrid, MatrixCells } from './MatrixCells'
import {
  cellCounts,
  cellState,
  matrixRenderRuns,
  type Outcome,
  outcomes,
  stillGoing,
} from './matrix-model'

// One launch of a matrix: every cell it submitted, with the run it made or
// the reason it could not start, and how that run went. The runs themselves
// are the ordinary run list, narrowed to this launch.
export function MatrixRunPage({
  slug,
  id,
  state,
  onState,
}: {
  slug: string
  id: string
  state?: Outcome
  onState: (state?: Outcome) => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { can } = useTenant()
  const [confirmation, setConfirmation] = useState(false)
  const [sharing, setSharing] = useState(false)
  const [stopping, setStopping] = useState(false)
  const [retryKey, setRetryKey] = useState(() => crypto.randomUUID())
  const run = useQuery(presetQueries.matrixRun(slug, id))
  const goingIn = (pages: readonly { data: readonly CellRun[] }[]) => {
    const read = new Map(pages.flatMap((page) => page.data.map((row) => [row.id, row.status])))
    return stillGoing(run.data?.cells ?? [], (runID) => read.get(runID))
  }
  const runs = useInfiniteQuery({
    ...runQueries.list(slug, { matrix_run_id: id, limit: 200, sort: 'created_at' }),
    refetchInterval: (query) => (goingIn(query.state.data?.pages ?? []) ? 5000 : false),
  })
  const summary = useQuery({
    ...presetQueries.matrixRunSummary(slug, id),
    refetchInterval: goingIn(runs.data?.pages ?? []) ? 5000 : false,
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
          <PageSkeleton />
        )}
      </Page>
    )
  }

  const submission: MatrixRun = run.data
  const { launched } = matrixSubmissionCounts(submission.cells)
  const status = (runID: string) => statusOf.get(runID)?.status
  const counts = cellCounts(submission.cells, status)
  const { live, toRetry } = counts
  const filtered = state
    ? submission.cells.filter((cell) => cellState(cell, status) === state)
    : submission.cells
  const breakdown = outcomes
    .filter((key) => counts[key] > 0)
    .map((key) => `${t(`matrices.run.${key}`)}: ${counts[key]}`)
    .join(' · ')
  const blocked =
    toRetry === 0 || counts.unread > 0 || runs.isFetching || run.isFetching || runs.isError
  const refresh = () => {
    void run.refetch()
    void runs.refetch()
    void summary.refetch()
  }
  return (
    <Page width="wide">
      <PageHeader
        icon="layer-group"
        title={submission.name}
        subtitle={
          <Stack gap={1}>
            <AppLink to="/t/$slug/matrices/$id" params={{ slug, id: submission.matrix_id }}>
              {t('matrices.run.matrix')}
            </AppLink>
            <span>· {formatDateTime(submission.created_at)}</span>
            {launched > 0 && (
              <>
                <span>·</span>
                <AppLink to="/t/$slug/runs" params={{ slug }} search={{ matrixRun: submission.id }}>
                  {t('matrices.run.openRuns', { count: launched })}
                </AppLink>
              </>
            )}
          </Stack>
        }
        actions={
          <Stack alignItems="center" gap={1}>
            <Tooltip content={t('common.actions.refresh')}>
              <IconButton
                name={run.isFetching || runs.isFetching ? 'spinner' : 'sync'}
                aria-label={t('common.actions.refresh')}
                onClick={refresh}
              />
            </Tooltip>
            {can('run') && (
              <Button variant="secondary" icon="share-alt" onClick={() => setSharing(true)}>
                {t('common.actions.share')}
              </Button>
            )}
            {can('run') && (
              <>
                <Action off={live === 0} reason={t('matrices.run.nothingToStop')}>
                  <Button
                    variant="secondary"
                    icon="times"
                    disabled={live === 0 || stop.isPending}
                    onClick={() => setStopping(true)}
                  >
                    {t('matrices.run.stop')}
                  </Button>
                </Action>
                <Action
                  off={blocked}
                  reason={t(counts.unread ? 'matrices.run.unread' : 'matrices.run.nothingToRetry')}
                >
                  <Button
                    variant={blocked ? 'secondary' : 'primary'}
                    icon="repeat"
                    disabled={blocked || retry.isPending}
                    onClick={() => setConfirmation(true)}
                  >
                    {t('matrices.run.retry', { count: toRetry })}
                  </Button>
                </Action>
              </>
            )}
          </Stack>
        }
      />
      <Stack direction="column" gap={3}>
        <div>
          <RadioButtonGroup<Outcome | ''>
            aria-label={t('matrices.run.filter')}
            value={state ?? ''}
            onChange={(next) => onState(next || undefined)}
            options={[
              { value: '', label: `${t('matrices.list.cells')} · ${submission.cells.length}` },
              ...outcomes
                .filter((key) => counts[key] || key === state)
                .map((key) => ({
                  value: key,
                  label: `${t(`matrices.run.${key}`)} · ${counts[key]}`,
                })),
            ]}
          />
        </div>
        <MatrixCellGrid slug={slug} cells={submission.cells} statusOf={status} />
        {runs.isError && (
          <ErrorState error={runs.error} onRetry={() => void runs.refetch()} compact />
        )}
        {runs.hasNextPage && (
          <Button
            variant="secondary"
            disabled={runs.isFetchingNextPage}
            onClick={() => void runs.fetchNextPage()}
          >
            {t('matrices.run.more')}
          </Button>
        )}
        {confirmation && (
          <ConfirmModal
            isOpen
            disabled={blocked || retry.isPending}
            confirmButtonVariant="primary"
            title={t('matrices.run.retry', { count: toRetry })}
            body={
              <Stack direction="column">
                <Text>{breakdown}</Text>
                <Text>{t('matrices.run.confirm')}</Text>
              </Stack>
            }
            confirmText={t('matrices.run.retry', { count: toRetry })}
            onDismiss={() => setConfirmation(false)}
            onConfirm={() => {
              setConfirmation(false)
              retry.mutate()
            }}
          />
        )}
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
          cells={filtered}
          runs={statusOf}
          packRows={packRows}
          comparisons={comparisons}
        />
      </Stack>
      {stopping && (
        <ConfirmModal
          isOpen
          title={t('matrices.run.stopTitle')}
          body={t('matrices.run.stopBody', { count: live })}
          confirmText={t('matrices.run.stop')}
          onDismiss={() => setStopping(false)}
          onConfirm={() => {
            setStopping(false)
            stop.mutate()
          }}
        />
      )}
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
