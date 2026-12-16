import { keys } from '@api/queries/keys'
import { type Matrix, type MatrixRun, presetMutations, presetQueries } from '@api/queries/presets'
import { Page } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { col } from '@components/DataTable/columns'
import { DataTable, type DataTableColumn } from '@components/DataTable/DataTable'
import { useTablePrefs } from '@components/DataTable/prefs'
import { TableSettings } from '@components/DataTable/TableSettings'
import { DataTableToolbar } from '@components/DataTable/Toolbar'
import { Button, ConfirmModal, Tab, TabsBar } from '@grafana/ui'
import { matrixSubmissionCounts } from '@helpers/matrix-submission'
import { useTenant } from '@hooks/useTenant'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { MatrixLaunchDialog } from './MatrixLaunchDialog'
import { filterMatrices } from './matrix-list-model'
import { axisSummary, cellCount } from './matrix-model'

// The list's search lives in the URL; an absent or empty q shows everything.
export const matrixListSearchSchema = z.object({
  view: z.literal('history').optional().catch(undefined),
  q: z.string().optional().catch(undefined),
})

// The tenant's matrices — presets crossed with the values of inputs — and
// below them the launches made from any of them.
export function MatrixListPage({
  slug,
  q,
  history,
  onHistory,
  onSearchChange,
}: {
  slug: string
  history: boolean
  onHistory: (value: boolean) => void
  q: string | undefined
  onSearchChange: (q: string | undefined) => void
}) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const { can } = useTenant()
  const matrices = useQuery(presetQueries.matrices(slug, undefined))
  const runs = useQuery({ ...presetQueries.matrixRuns(slug, q), enabled: history })
  const rows = useMemo(
    () => filterMatrices(matrices.data?.items ?? [], q, axisSummary),
    [matrices.data, q]
  )
  const [launching, setLaunching] = useState<Matrix>()
  const [doomed, setDoomed] = useState<Matrix>()
  const writable = can('run')

  const remove = useMutation({
    mutationFn: (matrix: Matrix) => presetMutations.removeMatrix(slug, matrix.id),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      setDoomed(undefined)
    },
    onError: (e) => toast.error(e),
  })

  const columns = useMemo<DataTableColumn<Matrix>[]>(
    () => [
      col.identity<Matrix>({
        id: 'name',
        header: t('matrices.list.name'),
        render: (matrix) => ({
          title: matrix.name,
          link: { to: '/t/$slug/matrices/$id', params: { slug, id: matrix.id } },
          subtitle: matrix.description || undefined,
        }),
      }),
      col.text<Matrix>({
        id: 'composition',
        header: t('matrices.list.composition'),
        value: (matrix) =>
          [`${t('matrices.list.presets')}: ${matrix.presets.length}`, axisSummary(matrix)]
            .filter(Boolean)
            .join(' · '),
      }),
      col.number<Matrix>({
        id: 'cells',
        header: t('matrices.list.cells'),
        value: cellCount,
        width: 100,
      }),
      col.time<Matrix>({
        id: 'updated',
        header: t('matrices.list.updated'),
        value: (matrix) => matrix.updated_at,
      }),
      col.custom<Matrix>({
        id: 'launch',
        header: '',
        width: 130,
        cell: (matrix) => (
          <Button
            data-no-row-click
            size="sm"
            icon="play"
            variant="secondary"
            disabled={!writable}
            onClick={() => setLaunching(matrix)}
          >
            {t('matrices.launch')}
          </Button>
        ),
      }),
      col.actions<Matrix>({
        title: (matrix) => matrix.name,
        actions: (matrix) => [
          {
            key: 'schedule',
            label: t('schedules.new'),
            icon: 'clock-nine',
            disabled: !writable,
            onClick: () =>
              void navigate({
                to: '/t/$slug/schedules/new',
                params: { slug },
                search: { kind: 'matrix', target: matrix.id },
              }),
          },
          {
            key: 'delete',
            label: t('common.actions.delete'),
            icon: 'trash-alt',
            destructive: true,
            group: true,
            disabled: !writable,
            onClick: () => setDoomed(matrix),
          },
        ],
      }),
    ],
    [t, slug, writable, navigate]
  )
  const prefs = useTablePrefs('matrices', columns)

  const runColumns = useMemo<DataTableColumn<MatrixRun>[]>(
    () => [
      col.identity<MatrixRun>({
        id: 'name',
        header: t('matrices.list.run'),
        render: (run) => ({
          title: run.name,
          link: { to: '/t/$slug/matrix-runs/$id', params: { slug, id: run.id } },
        }),
      }),
      col.number<MatrixRun>({
        id: 'createdRuns',
        header: t('matrices.run.launched'),
        value: (run) => matrixSubmissionCounts(run.cells).launched,
      }),
      col.number<MatrixRun>({
        id: 'refused',
        header: t('matrices.list.refused'),
        value: (run) => matrixSubmissionCounts(run.cells).refused,
      }),
      col.number<MatrixRun>({
        id: 'missing',
        header: t('matrices.run.missing'),
        value: (run) => run.cells.filter((cell) => !cell.run_id && !cell.refusal).length,
      }),
      col.time<MatrixRun>({
        id: 'created',
        header: t('matrices.list.launchedAt'),
        value: (run) => run.created_at,
      }),
    ],
    [t, slug]
  )
  const runPrefs = useTablePrefs('matrix-runs', runColumns)

  return (
    <Page width="wide" fill>
      <PageHeader
        icon="layer-group"
        title={t('matrices.list.title')}
        actions={
          writable && (
            <Button
              icon="plus"
              onClick={() =>
                void navigate({ to: '/t/$slug/matrices/$id', params: { slug, id: 'new' } })
              }
            >
              {t('matrices.new')}
            </Button>
          )
        }
      />
      <TabsBar>
        <Tab
          label={t('matrices.list.title')}
          active={!history}
          onChangeTab={() => onHistory(false)}
        />
        <Tab label={t('matrices.list.runs')} active={history} onChangeTab={() => onHistory(true)} />
      </TabsBar>
      <DataTableToolbar
        search={q ?? ''}
        onSearch={onSearchChange}
        count={history ? (runs.data?.items.length ?? 0) : rows.length}
        settings={history ? <TableSettings prefs={runPrefs} /> : <TableSettings prefs={prefs} />}
      />
      {!history ? (
        <DataTable<Matrix>
          fill
          columns={prefs.visible}
          data={rows}
          getRowId={(matrix) => matrix.id}
          clientSort
          density={prefs.density}
          loading={matrices.isPending}
          error={matrices.error}
          onRetry={() => void matrices.refetch()}
          empty={{ message: t('matrices.list.empty') }}
          filtered={!!q && rows.length === 0}
          onClearFilters={() => onSearchChange(undefined)}
          aria-label={t('matrices.list.title')}
        />
      ) : (
        <DataTable<MatrixRun>
          fill
          columns={runPrefs.visible}
          data={runs.data?.items ?? []}
          getRowId={(run) => run.id}
          density={runPrefs.density}
          loading={runs.isPending}
          error={runs.error}
          onRetry={() => void runs.refetch()}
          empty={{ message: t('matrices.list.noHistory') }}
          filtered={!!q}
          onClearFilters={() => onSearchChange(undefined)}
          aria-label={t('matrices.list.runs')}
        />
      )}
      {launching && (
        <MatrixLaunchDialog
          slug={slug}
          matrix={launching}
          onClose={() => setLaunching(undefined)}
        />
      )}
      {doomed && (
        <ConfirmModal
          isOpen
          title={t('matrices.deleteTitle', { name: doomed.name })}
          body={t('matrices.deleteBody')}
          confirmText={t('common.actions.delete')}
          onConfirm={() => remove.mutate(doomed)}
          onDismiss={() => setDoomed(undefined)}
        />
      )}
    </Page>
  )
}
