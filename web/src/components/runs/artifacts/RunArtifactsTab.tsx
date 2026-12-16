import { runMutations, runQueries } from '@api/queries/runs'
import type { Artifact } from '@api/types'
import { toast } from '@app/Toaster'
import { col } from '@components/DataTable/columns'
import { DataTable, type DataTableColumn } from '@components/DataTable/DataTable'
import type { RowAction } from '@components/DataTable/RowActionsMenu'
import { Button, FilterPill, Stack, Text } from '@grafana/ui'
import { formatBytes } from '@helpers/format'
import { isTerminal } from '@helpers/run-status'
import { useCopy } from '@hooks/useCopy'
import { useRun } from '@hooks/useRun'
import { useStableCallback } from '@hooks/useStableCallback'
import { useTenant } from '@hooks/useTenant'
import { downloadBlob } from '@lib/download'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

// Artifacts of a run (a tab: the table grows, the tab body scrolls). Bounded list → client sort.
export function RunArtifactsTab({
  id,
  artifact,
  clearArtifact,
}: {
  id: string
  artifact?: string
  clearArtifact: () => void
}) {
  const { t } = useTranslation()
  const { slug } = useTenant()
  const copy = useCopy()
  const run = useRun(slug, id).data
  const terminal = isTerminal(run?.status)
  const q = useQuery({
    ...runQueries.artifacts(slug, id),
    refetchInterval: terminal ? false : 30_000,
  })
  const download = useMutation({
    mutationFn: (a: Artifact) => runMutations.artifactBlob(slug, id, a.id),
    onSuccess: (blob, a) => downloadBlob(a.name, blob),
    onError: (e) => toast.error(e),
  })

  const rowActions = useStableCallback((a: Artifact): RowAction[] => [
    {
      key: 'copyName',
      group: true,
      label: t('runs.artifacts.copyName'),
      icon: 'copy',
      onClick: () => copy(a.name),
    },
    {
      key: 'copyDigest',
      label: t('runs.artifacts.copyDigest'),
      icon: 'copy',
      disabled: !a.digest,
      disabledReason: t('runs.artifacts.noDigest'),
      onClick: () => a.digest && copy(a.digest),
    },
    {
      key: 'copyId',
      label: t('runs.artifacts.copyId'),
      icon: 'copy',
      onClick: () => copy(a.id),
    },
  ])

  const columns = useMemo<DataTableColumn<Artifact>[]>(
    () => [
      col.identity<Artifact>({
        id: 'name',
        header: t('common.fields.name'),
        render: (a) => ({
          title: a.name,
          icon: 'file-alt',
          subtitle: [a.content_type, a.digest].filter(Boolean).join(' · '),
        }),
      }),
      col.text<Artifact>({
        id: 'kind',
        header: t('common.fields.kind'),
        width: 150,
        value: (a: Artifact) => t(`runs.artifacts.kinds.${a.kind}`, { defaultValue: a.kind }),
      }),
      col.number<Artifact>({
        id: 'size',
        header: t('common.fields.size'),
        width: 120,
        value: (a) => a.size_bytes,
        format: formatBytes,
        bar: true,
      }),
      col.custom<Artifact>({
        id: 'download',
        header: '',
        width: 155,
        cell: (a) => (
          <Button
            data-no-row-click
            size="sm"
            variant="secondary"
            icon="download-alt"
            disabled={download.isPending && download.variables?.id === a.id}
            onClick={() => download.mutate(a)}
          >
            {t('common.actions.download')}
          </Button>
        ),
      }),
      col.time<Artifact>({
        id: 'created',
        header: t('common.fields.created'),
        value: (a) => a.created_at,
      }),
      col.actions<Artifact>({ title: (a) => a.name, actions: rowActions }),
    ],
    [t, download.isPending, download.variables, rowActions, download.mutate]
  )
  const all = q.data?.data ?? []
  const items = artifact ? all.filter((item) => item.id === artifact) : all
  const total = items.reduce((a, x) => a + (x.size_bytes ?? 0), 0)
  return (
    <Stack direction="column" gap={1}>
      {artifact && (
        <FilterPill
          selected
          label={items[0]?.name ?? artifact}
          icon="times"
          onClick={clearArtifact}
        />
      )}
      {items.length > 0 && (
        <Text color="secondary" variant="bodySmall">
          {t('runs.artifacts.summary', { count: items.length, size: formatBytes(total) })}
        </Text>
      )}
      <DataTable<Artifact>
        columns={columns}
        data={items}
        getRowId={(a) => a.id}
        clientSort
        filtered={!!artifact}
        onClearFilters={clearArtifact}
        loading={q.isPending}
        error={q.isError ? q.error : undefined}
        onRetry={() => void q.refetch()}
        empty={{
          message: terminal ? t('runs.artifacts.emptyTerminal') : t('runs.artifacts.emptyRunning'),
        }}
      />
    </Stack>
  )
}
