import { keys } from '@api/queries/keys'
import { type Matrix, type MatrixRun, presetMutations, presetQueries } from '@api/queries/presets'
import { Page } from '@app/Page'
import { PageHeader, SectionTitle } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { col } from '@components/DataTable/columns'
import { DataTable, type DataTableColumn } from '@components/DataTable/DataTable'
import { useTablePrefs } from '@components/DataTable/prefs'
import { TableSettings } from '@components/DataTable/TableSettings'
import { DataTableToolbar } from '@components/DataTable/Toolbar'
import { Button, ConfirmModal } from '@grafana/ui'
import { useTenant } from '@hooks/useTenant'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { filterMatrices } from './matrix-list-model'
import { axisSummary, cellCount, outcomeOf } from './matrix-model'

// The list's search lives in the URL; an absent or empty q shows everything.
export const matrixListSearchSchema = z.object({
  q: z.string().optional().catch(undefined),
})

// The tenant's matrices — presets crossed with the values of inputs — and
// below them the launches made from any of them.
export function MatrixListPage({
  slug,
  q,
  onSearchChange,
}: {
  slug: string
  q: string | undefined
  onSearchChange: (q: string | undefined) => void
}) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const { can } = useTenant()
  const matrices = useQuery(presetQueries.matrices(slug, undefined))
  const runs = useQuery(presetQueries.matrixRuns(slug, undefined))
  const rows = useMemo(
    () => filterMatrices(matrices.data?.items ?? [], q, axisSummary),
    [matrices.data, q]
  )
  const [doomed, setDoomed] = useState<Matrix>()
  const writable = can('run')

  const launch = useMutation({
    mutationFn: (matrix: Matrix) => presetMutations.runMatrix(slug, matrix.id, crypto.randomUUID()),
    onSuccess: async (submission) => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      void navigate({
        to: '/t/$slug/matrix-runs/$id',
        params: { slug, id: submission.id },
      })
    },
    onError: (e) => toast.error(e),
  })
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
        id: 'presets',
        header: t('matrices.list.presets'),
        value: (matrix) => String(matrix.presets.length),
        width: 120,
      }),
      col.custom<Matrix>({
        id: 'axes',
        header: t('matrices.list.axes'),
        minWidth: 280,
        cell: (matrix) => axisSummary(matrix) || '—',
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
      col.actions<Matrix>({
        title: (matrix) => matrix.name,
        actions: (matrix) => [
          {
            key: 'run',
            label: t('matrices.launch'),
            icon: 'play',
            disabled: !writable || launch.isPending,
            onClick: () => launch.mutate(matrix),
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
    [t, slug, writable, launch.mutate, launch.isPending]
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
      col.text<MatrixRun>({
        id: 'cells',
        header: t('matrices.list.cells'),
        value: (run) => String(run.cells.length),
        width: 100,
      }),
      col.custom<MatrixRun>({
        id: 'refused',
        header: t('matrices.list.refused'),
        width: 120,
        cell: (run) =>
          String(run.cells.filter((cell) => outcomeOf(cell).kind === 'refused').length),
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
    <Page width="wide">
      <PageHeader
        icon="layer-group"
        title={t('matrices.list.title')}
        subtitle={t('matrices.list.subtitle')}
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
      <DataTableToolbar
        search={q ?? ''}
        onSearch={onSearchChange}
        count={rows.length}
        settings={<TableSettings prefs={prefs} />}
      />
      <DataTable<Matrix>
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
      <SectionTitle right={<TableSettings prefs={runPrefs} />}>
        {t('matrices.list.runs')}
      </SectionTitle>
      <DataTable<MatrixRun>
        columns={runPrefs.visible}
        data={runs.data?.items ?? []}
        getRowId={(run) => run.id}
        density={runPrefs.density}
        loading={runs.isPending}
        error={runs.error}
        onRetry={() => void runs.refetch()}
        aria-label={t('matrices.list.runs')}
      />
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
