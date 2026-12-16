import { keys } from '@api/queries/keys'
import { type Stand, standMutations, standQueries } from '@api/queries/stands'
import { ErrorState } from '@app/ErrorState'
import { Page, PageFill } from '@app/Page'
import { PageHeader, SectionTitle } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { col } from '@components/DataTable/columns'
import { DataTable, type DataTableColumn } from '@components/DataTable/DataTable'
import { useTablePrefs } from '@components/DataTable/prefs'
import { TableSettings } from '@components/DataTable/TableSettings'
import { DataTableToolbar } from '@components/DataTable/Toolbar'
import { PageSkeleton } from '@components/Skeleton'
import { Button, ConfirmModal, Dropdown, Menu, Stack } from '@grafana/ui'
import { useTenant } from '@hooks/useTenant'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { AddMachinesModal, DeployModal, ReleaseModal, StandFormModal } from './StandDialogs'
import {
  StandFacts,
  StandMachines,
  StandOriginBadge,
  StandStateBadge,
  useStand,
} from './StandParts'
import { filterStands, isLeased } from './stand-model'

// The list's search lives in the URL; an absent or empty q shows everything.
export const standListSearchSchema = z.object({
  q: z.string().optional().catch(undefined),
})

// The tenant's stands: kept by runs, made by hand over ssh, or deployed
// without a run.
export function StandListPage({
  slug,
  q,
  onSearchChange,
}: {
  slug: string
  q: string | undefined
  onSearchChange: (q: string | undefined) => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { can } = useTenant()
  const stands = useQuery(standQueries.list(slug))
  const rows = useMemo(() => filterStands(stands.data?.data ?? [], q), [stands.data, q])
  const [dialog, setDialog] = useState<'new' | { kind: 'delete'; stand: Stand }>()
  const writable = can('run')
  const remove = useMutation({
    mutationFn: (stand: Stand) => standMutations.remove(slug, stand.id),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      setDialog(undefined)
    },
    onError: (e) => toast.error(e),
  })

  const columns = useMemo<DataTableColumn<Stand>[]>(
    () => [
      col.identity<Stand>({
        id: 'name',
        header: t('stands.list.name'),
        render: (stand) => ({
          title: stand.name,
          link: { to: '/t/$slug/stands/$id', params: { slug, id: stand.id } },
          subtitle:
            Object.entries(stand.labels ?? {})
              .map(([key, value]) => (value ? `${key}=${value}` : key))
              .join(', ') || undefined,
        }),
      }),
      col.custom<Stand>({
        id: 'state',
        header: t('stands.facts.state'),
        width: 132,
        cell: (stand) => <StandStateBadge state={stand.state} />,
      }),
      col.custom<Stand>({
        id: 'origin',
        header: t('stands.facts.origin'),
        width: 132,
        cell: (stand) => <StandOriginBadge origin={stand.origin} />,
      }),
      col.number<Stand>({
        id: 'machines',
        header: t('stands.list.machines'),
        value: (stand) => stand.machines.length,
        width: 120,
      }),
      col.time<Stand>({
        id: 'created',
        header: t('stands.facts.created'),
        value: (stand) => stand.created_at,
      }),
      col.actions<Stand>({
        title: (stand) => stand.name,
        actions: (stand) => [
          {
            key: 'delete',
            label: t('common.actions.delete'),
            icon: 'trash-alt',
            destructive: true,
            disabled: !writable || isLeased(stand),
            disabledReason: isLeased(stand) ? t('stands.delete.leased') : t('stands.readOnly'),
            onClick: () => setDialog({ kind: 'delete', stand }),
          },
        ],
      }),
    ],
    [t, slug, writable]
  )
  const prefs = useTablePrefs('stands', columns)

  return (
    <PageFill>
      <PageHeader
        icon="cube"
        title={t('stands.list.title')}
        subtitle={t('stands.list.subtitle')}
        actions={
          writable && (
            <Button icon="plus" onClick={() => setDialog('new')}>
              {t('stands.form.newTitle')}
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
      <DataTable<Stand>
        columns={prefs.visible}
        data={rows}
        getRowId={(stand) => stand.id}
        clientSort
        density={prefs.density}
        fill
        loading={stands.isPending}
        error={stands.error}
        onRetry={() => void stands.refetch()}
        empty={{ message: t('stands.list.empty') }}
        filtered={!!q && rows.length === 0}
        onClearFilters={() => onSearchChange(undefined)}
        aria-label={t('stands.list.title')}
      />
      {dialog === 'new' && <StandFormModal slug={slug} onClose={() => setDialog(undefined)} />}
      {typeof dialog === 'object' && dialog.kind === 'delete' && (
        <ConfirmModal
          isOpen
          title={t('stands.delete.title', { name: dialog.stand.name })}
          body={t('stands.delete.body')}
          confirmText={t('common.actions.delete')}
          onConfirm={() => remove.mutate(dialog.stand)}
          onDismiss={() => setDialog(undefined)}
        />
      )}
    </PageFill>
  )
}

// One stand: what it is and why it is in its state, its machines, and what
// can be done with it — machines over ssh, a test's stand deployed onto it,
// the lease given back, the stand torn down.
export function StandPage({ slug, id }: { slug: string; id: string }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const { can } = useTenant()
  const stand = useStand(slug, id)
  const [dialog, setDialog] = useState<'edit' | 'machines' | 'deploy' | 'release' | 'delete'>()
  const writable = can('run')
  const remove = useMutation({
    mutationFn: () => standMutations.remove(slug, id),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      void navigate({ to: '/t/$slug/stands', params: { slug } })
    },
    onError: (e) => toast.error(e),
  })

  if (stand.isPending || stand.isError || !stand.data) {
    return (
      <Page width="wide">
        {stand.isError ? (
          <ErrorState error={stand.error} onRetry={() => void stand.refetch()} />
        ) : (
          <PageSkeleton />
        )}
      </Page>
    )
  }

  const current: Stand = stand.data
  const held = current.state !== 'free'

  return (
    <Page width="wide">
      <PageHeader
        icon="cube"
        title={current.name}
        actions={
          writable && (
            <Stack alignItems="center" gap={1}>
              {/* A stand without machines is filled first; one with machines is deployed. */}
              <Button
                variant={current.machines.length ? 'secondary' : 'primary'}
                icon="plus"
                onClick={() => setDialog('machines')}
              >
                {t('stands.ssh.title')}
              </Button>
              {current.machines.length > 0 && (
                <Button
                  icon="play"
                  tooltip={held ? t(`stands.stateHint.${current.state}`) : undefined}
                  disabled={held}
                  onClick={() => setDialog('deploy')}
                >
                  {t('stands.deploy.title')}
                </Button>
              )}
              {held && (
                <Button variant="secondary" icon="unlock" onClick={() => setDialog('release')}>
                  {t('stands.release.action')}
                </Button>
              )}
              <Dropdown
                placement="bottom-end"
                overlay={
                  <Menu>
                    <Menu.Item
                      label={t('common.actions.edit')}
                      icon="edit"
                      onClick={() => setDialog('edit')}
                    />
                    <Menu.Divider />
                    <Menu.Item
                      label={t('common.actions.delete')}
                      description={isLeased(current) ? t('stands.delete.leased') : undefined}
                      icon="trash-alt"
                      destructive
                      disabled={isLeased(current)}
                      onClick={() => setDialog('delete')}
                    />
                  </Menu>
                }
              >
                <Button
                  variant="secondary"
                  icon="ellipsis-v"
                  aria-label={t('common.actions.more')}
                />
              </Dropdown>
            </Stack>
          )
        }
      />
      <Stack direction="column" gap={3}>
        <StandFacts slug={slug} stand={current} />
        <Stack direction="column" gap={1}>
          <SectionTitle>{t('stands.list.machines')}</SectionTitle>
          <StandMachines machines={current.machines} />
        </Stack>
      </Stack>
      {dialog === 'edit' && (
        <StandFormModal slug={slug} stand={current} onClose={() => setDialog(undefined)} />
      )}
      {dialog === 'machines' && (
        <AddMachinesModal slug={slug} stand={current} onClose={() => setDialog(undefined)} />
      )}
      {dialog === 'deploy' && (
        <DeployModal slug={slug} stand={current} onClose={() => setDialog(undefined)} />
      )}
      {dialog === 'release' && (
        <ReleaseModal slug={slug} stand={current} onClose={() => setDialog(undefined)} />
      )}
      {dialog === 'delete' && (
        <ConfirmModal
          isOpen
          title={t('stands.delete.title', { name: current.name })}
          body={t('stands.delete.body')}
          confirmText={t('common.actions.delete')}
          onConfirm={() => remove.mutate()}
          onDismiss={() => setDialog(undefined)}
        />
      )}
    </Page>
  )
}
