import { keys } from '@api/queries/keys'
import type { PackPackage } from '@api/queries/packs'
import { type Preset, presetMutations, presetQueries } from '@api/queries/presets'
import { toast } from '@app/Toaster'
import { col } from '@components/DataTable/columns'
import { DataTable, type DataTableColumn } from '@components/DataTable/DataTable'
import { DataTableToolbar } from '@components/DataTable/Toolbar'
import { Button } from '@grafana/ui'
import { inputSummary, newestLine, testName } from '@helpers/test-address'
import { useTenant } from '@hooks/useTenant'
import { useInputWords } from '@hooks/useTestWords'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

// The presets of a test: the test with parameters already filled in.
export function TestPresets({
  slug,
  test,
}: {
  slug: string
  test: Pick<PackPackage, 'owner' | 'name' | 'latest' | 'versions'>
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const navigate = useNavigate()
  const canRun = useTenant().can('run')
  const list = useQuery(presetQueries.ofTest(slug, testName(test)))
  const rows = useMemo(() => list.data?.items ?? [], [list.data])
  const inputWord = useInputWords(
    slug,
    rows.map((preset) => preset.test)
  )
  const line = newestLine(test)
  const launch = useMutation({
    mutationFn: (preset: Preset) => presetMutations.run(slug, preset.id, crypto.randomUUID()),
    onSuccess: async ({ id }) => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      void navigate({ to: '/t/$slug/runs/$id', params: { slug, id } })
    },
    onError: (e) => toast.error(e),
  })
  const columns = useMemo<DataTableColumn<Preset>[]>(
    () => [
      col.identity<Preset>({
        id: 'name',
        header: t('presets.list.name'),
        render: (preset) => ({
          title: preset.name,
          link: { to: '/t/$slug/presets/$id', params: { slug, id: preset.id } },
          subtitle: preset.description || undefined,
        }),
      }),
      col.text<Preset>({
        id: 'inputs',
        header: t('presets.form.inputs'),
        minWidth: 260,
        value: (preset) => inputSummary(preset.inputs, 4, (text) => inputWord(preset.test, text)),
      }),
      col.time<Preset>({
        id: 'updated',
        header: t('presets.list.updated'),
        value: (preset) => preset.updated_at,
      }),
      col.custom<Preset>({
        id: 'launch',
        header: '',
        width: 130,
        cell: (preset) => (
          <Button
            data-no-row-click
            size="sm"
            icon="play"
            variant="secondary"
            disabled={!canRun || launch.isPending}
            onClick={() => launch.mutate(preset)}
          >
            {t('presets.run')}
          </Button>
        ),
      }),
    ],
    [t, slug, inputWord, canRun, launch.isPending, launch.mutate]
  )
  return (
    <>
      <DataTableToolbar
        count={rows.length}
        settings={
          canRun &&
          line && (
            <Button
              variant="secondary"
              icon="plus"
              onClick={() =>
                void navigate({
                  to: '/t/$slug/presets/$id',
                  params: { slug, id: 'new' },
                  search: { test: `${testName(test)}@${line}` },
                })
              }
            >
              {t('presets.new')}
            </Button>
          )
        }
      />
      <DataTable<Preset>
        fill
        columns={columns}
        data={rows}
        getRowId={(preset) => preset.id}
        clientSort
        loading={list.isPending}
        error={list.error}
        onRetry={() => void list.refetch()}
        empty={{ message: t('tests.noPresets') }}
        aria-label={t('nav.presets')}
      />
    </>
  )
}
