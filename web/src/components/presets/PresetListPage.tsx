import { keys } from '@api/queries/keys'
import { type Preset, presetMutations, presetQueries } from '@api/queries/presets'
import { providerQueries } from '@api/queries/settings'
import { AppLink } from '@app/AppLink'
import { Page } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { col } from '@components/DataTable/columns'
import { DataTable, type DataTableColumn } from '@components/DataTable/DataTable'
import { useTablePrefs } from '@components/DataTable/prefs'
import { TableSettings } from '@components/DataTable/TableSettings'
import { DataTableToolbar } from '@components/DataTable/Toolbar'
import { Button, ConfirmModal } from '@grafana/ui'
import { inputSummary, parseTestAddress } from '@helpers/test-address'
import { toYaml } from '@helpers/yaml'
import { useTenant } from '@hooks/useTenant'
import { useInputWords } from '@hooks/useTestWords'
import { downloadText, safeFilename } from '@lib/download'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { ClonePresetModal } from './ClonePresetModal'
import { PresetDiffModal, PresetImportModal } from './PresetDocuments'
import { filterPresets } from './preset-list-model'

// The list's search lives in the URL; an absent or empty q shows everything.
export const presetListSearchSchema = z.object({
  q: z.string().optional().catch(undefined),
})

type Dialog = 'import' | { kind: 'delete' | 'clone' | 'diff'; preset: Preset }

// The tenant's presets: each saved test with its inputs, ready to run.
export function PresetListPage({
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
  const list = useQuery(presetQueries.list(slug, undefined))
  const providers = useQuery(providerQueries.list(slug))
  const rows = useMemo(() => filterPresets(list.data?.items ?? [], q), [list.data, q])
  const [dialog, setDialog] = useState<Dialog>()
  const writable = can('run')

  const refresh = async () => client.invalidateQueries({ queryKey: keys.t(slug) })
  const launch = useMutation({
    mutationFn: (preset: Preset) => presetMutations.run(slug, preset.id, crypto.randomUUID()),
    onSuccess: async ({ id }) => {
      await refresh()
      void navigate({ to: '/t/$slug/runs/$id', params: { slug, id } })
    },
    onError: (e) => toast.error(e),
  })
  const exportDoc = useMutation({
    mutationFn: async (target: { preset: Preset; format: 'json' | 'yaml' }) => {
      const doc = await client.fetchQuery(presetQueries.export(slug, target.preset.id))
      const name = safeFilename(target.preset.name)
      if (target.format === 'json') downloadText(`${name}.json`, JSON.stringify(doc, null, 2))
      else downloadText(`${name}.yaml`, `${toYaml(doc)}\n`, 'application/yaml')
    },
    onError: (e) => toast.error(e),
  })
  const remove = useMutation({
    mutationFn: (preset: Preset) => presetMutations.remove(slug, preset.id),
    onSuccess: async () => {
      await refresh()
      setDialog(undefined)
    },
    onError: (e) => toast.error(e),
  })

  const inputWord = useInputWords(
    slug,
    rows.map((preset) => preset.test)
  )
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
      col.custom<Preset>({
        id: 'test',
        header: t('presets.form.test'),
        minWidth: 240,
        cell: (preset) => {
          const at = parseTestAddress(preset.test)
          return at ? (
            <AppLink
              to="/t/$slug/tests/$owner/$name"
              params={{ slug, owner: at.owner, name: at.name }}
            >
              {preset.test}
            </AppLink>
          ) : (
            preset.test
          )
        },
      }),
      col.custom<Preset>({
        id: 'inputs',
        header: t('presets.form.inputs'),
        minWidth: 220,
        cell: (preset) =>
          inputSummary(preset.inputs, 3, (text) => inputWord(preset.test, text)) || '—',
      }),
      col.text<Preset>({
        id: 'profile',
        header: t('presets.form.profile'),
        width: 160,
        value: (preset) =>
          preset.provider_profile_id
            ? ((providers.data?.data ?? []).find((p) => p.id === preset.provider_profile_id)
                ?.name ?? preset.provider_profile_id)
            : '—',
      }),
      col.time<Preset>({
        id: 'updated',
        header: t('presets.list.updated'),
        value: (preset) => preset.updated_at,
      }),
      col.custom<Preset>({
        id: 'launch',
        width: 130,
        header: '',
        cell: (preset) => (
          <Button
            data-no-row-click
            icon="play"
            size="sm"
            variant="secondary"
            disabled={!writable || launch.isPending}
            onClick={() => launch.mutate(preset)}
          >
            {t('presets.run')}
          </Button>
        ),
      }),
      col.actions<Preset>({
        title: (preset) => preset.name,
        actions: (preset) => [
          {
            key: 'export',
            label: t('presets.export.yaml'),
            icon: 'download-alt',
            onClick: () => exportDoc.mutate({ preset, format: 'yaml' }),
          },
          {
            key: 'exportJson',
            label: t('presets.export.json'),
            icon: 'download-alt',
            onClick: () => exportDoc.mutate({ preset, format: 'json' }),
          },
          {
            key: 'diff',
            label: t('presets.diff.action'),
            icon: 'columns',
            disabled: (list.data?.items.length ?? 0) < 2,
            disabledReason: t('presets.diff.needTwo'),
            onClick: () => setDialog({ kind: 'diff', preset }),
          },
          {
            key: 'schedule',
            label: t('schedules.new'),
            icon: 'clock-nine',
            disabled: !writable,
            onClick: () =>
              void navigate({
                to: '/t/$slug/schedules/new',
                params: { slug },
                search: { kind: 'preset', target: preset.id },
              }),
          },
          {
            key: 'clone',
            label: t('presets.clone'),
            icon: 'copy',
            disabled: !writable,
            onClick: () => setDialog({ kind: 'clone', preset }),
          },
          {
            key: 'delete',
            label: t('common.actions.delete'),
            icon: 'trash-alt',
            destructive: true,
            group: true,
            disabled: !writable,
            onClick: () => setDialog({ kind: 'delete', preset }),
          },
        ],
      }),
    ],
    [
      t,
      slug,
      inputWord,
      list.data?.items.length,
      providers.data,
      writable,
      navigate,
      launch.mutate,
      launch.isPending,
      exportDoc.mutate,
    ]
  )
  const prefs = useTablePrefs('presets', columns)

  return (
    <Page width="wide" fill>
      <PageHeader
        icon="bookmark"
        title={t('presets.list.title')}
        subtitle={t('presets.list.subtitle')}
        actions={
          writable && (
            <>
              <Button variant="secondary" icon="import" onClick={() => setDialog('import')}>
                {t('common.actions.import')}
              </Button>
              <Button
                icon="plus"
                onClick={() =>
                  void navigate({ to: '/t/$slug/presets/$id', params: { slug, id: 'new' } })
                }
              >
                {t('presets.new')}
              </Button>
            </>
          )
        }
      />
      <DataTableToolbar
        search={q ?? ''}
        onSearch={onSearchChange}
        count={rows.length}
        settings={<TableSettings prefs={prefs} />}
      />
      <DataTable<Preset>
        columns={prefs.visible}
        data={rows}
        getRowId={(preset) => preset.id}
        clientSort
        density={prefs.density}
        fill
        loading={list.isPending}
        error={list.error}
        onRetry={() => void list.refetch()}
        empty={{ message: t('presets.list.empty') }}
        filtered={!!q && rows.length === 0}
        onClearFilters={() => onSearchChange(undefined)}
        aria-label={t('presets.list.title')}
      />
      {dialog === 'import' && (
        <PresetImportModal slug={slug} onClose={() => setDialog(undefined)} />
      )}
      {dialog && dialog !== 'import' && dialog.kind === 'diff' && (
        <PresetDiffModal slug={slug} preset={dialog.preset} onClose={() => setDialog(undefined)} />
      )}
      {dialog && dialog !== 'import' && dialog.kind === 'delete' && (
        <ConfirmModal
          isOpen
          title={t('presets.deleteTitle', { name: dialog.preset.name })}
          body={t('presets.deleteBody')}
          confirmText={t('common.actions.delete')}
          onConfirm={() => remove.mutate(dialog.preset)}
          onDismiss={() => setDialog(undefined)}
        />
      )}
      {dialog && dialog !== 'import' && dialog.kind === 'clone' && (
        <ClonePresetModal
          slug={slug}
          preset={dialog.preset}
          onClose={() => setDialog(undefined)}
          onCloned={() => setDialog(undefined)}
        />
      )}
    </Page>
  )
}
