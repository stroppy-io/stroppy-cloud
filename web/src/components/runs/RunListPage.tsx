import { keys } from '@api/queries/keys'
import { presetQueries } from '@api/queries/presets'
import { type RerunBody, runMutations, runQueries } from '@api/queries/runs'
import type { Run } from '@api/types'
import { Page } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { CompareSelectionButton } from '@components/CompareSelectionButton'
import { col } from '@components/DataTable/columns'
import { DataTable, type DataTableColumn } from '@components/DataTable/DataTable'
import { useTablePrefs } from '@components/DataTable/prefs'
import type { RowAction } from '@components/DataTable/RowActionsMenu'
import { TableSettings } from '@components/DataTable/TableSettings'
import { type ActivePill, DataTableToolbar } from '@components/DataTable/Toolbar'
import { useAutoRefresh } from '@components/DataTable/useAutoRefresh'
import { KeepExtendModal } from '@components/runs/detail/KeepExtendModal'
import { KeepReleaseModal } from '@components/runs/detail/KeepReleaseModal'
import { RerunDrawer } from '@components/runs/detail/RerunDrawer'
import { ResultsCell, RunCell, SetupCell } from '@components/runs/list/RunListCells'
import { type RunListSearch, toRunListQuery } from '@components/runs/run-list-search'
import { ShareModal } from '@components/ShareModal'
import { UserLabel } from '@components/UserAvatar'
import { Badge, Button, ConfirmModal, Stack } from '@grafana/ui'
import { providerView } from '@helpers/run-provider'
import { isTerminal, keepActionBlocker } from '@helpers/run-status'
import { parseTestAddress } from '@helpers/test-address'
import { useCopy } from '@hooks/useCopy'
import { useNow } from '@hooks/useNow'
import { useRunTitle } from '@hooks/useRunTitle'
import { useStableCallback } from '@hooks/useStableCallback'
import { useTenant } from '@hooks/useTenant'
import { useTopic } from '@hooks/useTopic'
import {
  keepPreviousData,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

const FILTER_KEYS = [
  'q',
  'test',
  'status',
  'provider',
  'trigger',
  'author',
  'labels',
  'preset',
  'matrixRun',
  'favorites',
  'kept',
  'startedFrom',
  'startedTo',
  'finishedFrom',
  'finishedTo',
  'durMin',
  'durMax',
] as const

type Dialog =
  | { kind: 'none' }
  | { kind: 'clone' | 'keep' | 'share' | 'delete' | 'release'; run: Run }

export function RunListPage({
  search,
  onSearchChange,
}: {
  search: RunListSearch
  onSearchChange: (next: Partial<RunListSearch>) => void
}) {
  const { t } = useTranslation()
  const { slug, can } = useTenant()
  const runTitle = useRunTitle()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const query = useMemo(() => toRunListQuery(search), [search])
  const auto = useAutoRefresh(search.refresh)
  const list = useInfiniteQuery({
    ...runQueries.list(slug, query),
    placeholderData: keepPreviousData,
    refetchInterval: auto.refetchInterval,
  })
  const facets = useQuery(runQueries.facets(slug, query))

  // The names of the preset or the matrix run the list is narrowed to.
  const preset = useQuery({
    ...presetQueries.detail(slug, search.preset ?? ''),
    enabled: !!search.preset,
  })
  const matrixRun = useQuery({
    ...presetQueries.matrixRun(slug, search.matrixRun ?? ''),
    enabled: !!search.matrixRun,
  })
  const [selected, setSelected] = useState<Record<string, boolean>>({})
  const [dialog, setDialog] = useState<Dialog>({ kind: 'none' })
  const invalidate = () => qc.invalidateQueries({ queryKey: keys.t(slug) })
  const canRun = can('run')
  const canShare = can('share')

  // Live updates: merge run deltas into every cached page. A delta has no
  // card: the row keeps the one it came with until the list is read again.
  useTopic<{ data: Run[] }, typeof list.data>({
    topic: `tenant.runs/${slug}`,
    queryKey: runQueries.list(slug, query).queryKey,
    batchMs: 250,
    merge: (prev, payload) => {
      if (!prev) return prev as never
      const byId = new Map(payload.data.map((r) => [r.id, r]))
      return {
        ...prev,
        pages: prev.pages.map((p) => ({
          ...p,
          data: p.data.map((r) => ({ card: r.card, ...(byId.get(r.id) ?? r) })),
        })),
      }
    },
  })

  const cancel = useMutation({
    mutationFn: (run: Run) => runMutations.cancel(slug, run.id),
    onSuccess: () => {
      toast.success(t('runs.toasts.cancelRequested'))
      void invalidate()
    },
    onError: (e) => toast.error(e),
  })
  const rerun = useMutation({
    mutationFn: ({ run, body }: { run: Run; body: RerunBody }) =>
      runMutations.rerun(slug, run.id, body),
    onSuccess: (created) => {
      toast.success(t('runs.toasts.rerunStarted', { name: runTitle(created) }))
      void invalidate()
      setDialog({ kind: 'none' })
      void navigate({ to: '/t/$slug/runs/$id', params: { slug, id: created.id } })
    },
    onError: (e) => toast.error(e),
  })
  const keepExtend = useMutation({
    mutationFn: ({ run, duration }: { run: Run; duration: string }) =>
      runMutations.keepExtend(slug, run.id, duration),
    onSuccess: () => {
      toast.success(t('runs.toasts.keepExtended'))
      void invalidate()
      setDialog({ kind: 'none' })
    },
    onError: (e) => toast.error(e),
  })
  const keepRelease = useMutation({
    mutationFn: (run: Run) => runMutations.keepRelease(slug, run.id),
    onSuccess: () => {
      toast.success(t('runs.toasts.keepReleased'))
      void invalidate()
      setDialog({ kind: 'none' })
    },
    onError: (e) => toast.error(e),
  })
  const favorite = useMutation({
    mutationFn: (run: Run) => runMutations.favorite(slug, 'run', run.id, !run.is_favorite),
    onSuccess: () => void invalidate(),
    onError: (e) => toast.error(e),
  })
  const remove = useMutation({
    mutationFn: (run: Run) => runMutations.remove(slug, run.id),
    onSuccess: (_r, run) => {
      toast.success(t('runs.toasts.deleted', { name: runTitle(run) }))
      void invalidate()
      setDialog({ kind: 'none' })
    },
    onError: (e) => toast.error(e),
  })

  const rows = useMemo(() => list.data?.pages.flatMap((p) => p.data) ?? [], [list.data])
  const facet = useStableCallback(
    (field: string) => facets.data?.data.find((f) => f.field === field)?.values ?? []
  )
  const runningCount = facet('status').find((v) => v.value === 'running')?.count ?? 0
  const authorName = (id: string) =>
    facet('author').find((v) => v.value === id)?.label ??
    rows.find((r) => r.author.id === id)?.author.display_name ??
    id

  const copy = useCopy()

  // Exact test identity and a server-side time bound keep the lookup correct on long histories.
  const comparePrevious = async (r: Run) => {
    if (!r.pack) return
    try {
      const page = await qc.fetchInfiniteQuery(
        runQueries.list(slug, {
          test: r.pack.test,
          created_before: r.created_at,
          sort: 'created_at',
          order: 'desc',
          limit: 1,
        })
      )
      const prev = page.pages[0]?.data[0]
      if (!prev) {
        toast.info(t('runs.actions.comparePrevNone'))
        return
      }
      void navigate({
        to: '/t/$slug/compare',
        params: { slug },
        search: { runs: [prev.id, r.id] } as never,
      })
    } catch (e) {
      toast.error(e)
    }
  }

  const rowActions = useStableCallback((r: Run): RowAction[] => {
    const terminal = isTerminal(r.status)
    const active = r.status === 'running' || r.status === 'pending' || r.status === 'cancelling'
    const canCancel = can('cancel-any-run', r.author.id)
    const keepBlocker = keepActionBlocker(r, canRun)
    const noPerm = t('runs.actions.noPermission')
    const pack = r.pack && parseTestAddress(r.pack.test)
    const openTest = () => {
      if (pack) {
        void navigate({
          to: '/t/$slug/tests/$owner/$name',
          params: { slug, owner: pack.owner, name: pack.name },
          search: { version: pack.line },
        })
      }
    }
    const open = (tab?: 'logs' | 'metrics') =>
      void navigate({
        to: tab ? `/t/$slug/runs/$id/${tab}` : '/t/$slug/runs/$id',
        params: { slug, id: r.id },
      } as never)
    const rerunLabel =
      r.status === 'completed' ? t('runs.actions.rerunAgain') : t('runs.actions.rerun')
    return [
      { key: 'open', label: t('common.actions.open'), icon: 'eye', onClick: () => open() },
      {
        key: 'logs',
        label: t('runs.tabs.logs'),
        icon: 'document-info',
        onClick: () => open('logs'),
      },
      {
        key: 'metrics',
        label: t('runs.tabs.metrics'),
        icon: 'chart-line',
        onClick: () => open('metrics'),
      },
      {
        key: 'test',
        label: t('runs.actions.openTest'),
        description: r.pack?.test,
        icon: 'vial',
        disabled: !pack,
        disabledReason: t('runs.actions.noTest'),
        onClick: openTest,
      },
      {
        key: 'comparePrev',
        label: t('runs.actions.comparePrev'),
        icon: 'columns',
        disabled: !pack,
        disabledReason: t('runs.actions.noTest'),
        onClick: () => void comparePrevious(r),
      },
      {
        key: 'share',
        group: true,
        label: t('common.actions.share'),
        icon: 'share-alt',
        disabled: !canShare,
        disabledReason: noPerm,
        onClick: () => setDialog({ kind: 'share', run: r }),
      },
      {
        key: 'copyLink',
        label: t('runs.actions.copyLink'),
        icon: 'link',
        onClick: () => copy(`${window.location.origin}/t/${slug}/runs/${r.id}`),
      },
      {
        key: 'copyId',
        label: t('runs.actions.copyId'),
        icon: 'copy',
        onClick: () => copy(r.id),
      },
      {
        key: 'favorite',
        label: r.is_favorite ? t('common.actions.unfavorite') : t('common.actions.favorite'),
        icon: r.is_favorite ? 'favorite' : 'star',
        onClick: () => favorite.mutate(r),
      },
      {
        key: 'clone',
        group: true,
        label: t('runs.actions.clone'),
        icon: 'pen',
        disabled: !canRun || !r.pack,
        disabledReason: !canRun ? noPerm : t('runs.actions.noTest'),
        onClick: () => setDialog({ kind: 'clone', run: r }),
      },
      {
        key: 'rerun',
        label: rerunLabel,
        icon: 'repeat',
        disabled: !canRun || !r.pack || !terminal || rerun.isPending,
        disabledReason: !canRun
          ? noPerm
          : t(r.pack ? 'runs.actions.rerunNotTerminal' : 'runs.actions.noTest'),
        onClick: () => rerun.mutate({ run: r, body: {} }),
      },
      {
        key: 'cancel',
        group: true,
        label: t('runs.actions.cancelRun'),
        icon: 'times',
        disabled: !canCancel || !active || cancel.isPending,
        disabledReason: !canCancel ? noPerm : t('runs.actions.cancelNotActive'),
        onClick: () => cancel.mutate(r),
      },
      {
        key: 'keepExtend',
        label: t('runs.keep.extend'),
        icon: 'lock',
        disabled: !!keepBlocker || keepExtend.isPending,
        disabledReason: keepBlocker && t(keepBlocker),
        onClick: () => setDialog({ kind: 'keep', run: r }),
      },
      {
        key: 'keepRelease',
        label: t('runs.keep.release'),
        icon: 'unlock',
        destructive: true,
        disabled: !!keepBlocker || keepRelease.isPending,
        disabledReason: keepBlocker && t(keepBlocker),
        onClick: () => setDialog({ kind: 'release', run: r }),
      },
      {
        key: 'delete',
        group: true,
        label: t('common.actions.delete'),
        icon: 'trash-alt',
        destructive: true,
        disabled: !canCancel || !terminal,
        disabledReason: !canCancel ? noPerm : t('runs.actions.deleteNotTerminal'),
        onClick: () => setDialog({ kind: 'delete', run: r }),
      },
    ]
  })

  // Running rows count their workload progress from the server's anchors: one tick for the page.
  const now = useNow(
    1000,
    rows.some((r) => r.status === 'running' || r.status === 'cancelling')
  )
  const columns = useMemo<DataTableColumn<Run>[]>(
    () => [
      col.custom<Run>({
        id: 'run',
        header: t('runs.columns.name'),
        // The three cells grow together, 28 : 44 : 28, up to a readable
        // width; past it the table stops growing, so no column drifts to the
        // far edge of a wide screen.
        width: '28%',
        minWidth: 340,
        maxWidth: 560,
        hideable: false,
        sortOptions: [
          { key: 'test', label: t('runs.columns.test') },
          { key: 'status', label: t('runs.columns.status') },
          { key: 'started_at', label: t('runs.sort.started') },
          { key: 'finished_at', label: t('runs.sort.finished') },
          { key: 'duration', label: t('runs.sort.duration') },
        ],
        filter: {
          kind: 'checklist',
          options: facet('status').map((v) => ({
            value: v.value,
            label: t(`common.status.${v.value}`),
            count: v.count,
          })),
          value: search.status,
          onChange: (v) => onSearchChange({ status: v as RunListSearch['status'] }),
        },
        cell: (r) => <RunCell run={r} slug={slug} now={now} />,
      }),
      col.custom<Run>({
        id: 'setup',
        header: t('runs.columns.setup'),
        width: '44%',
        minWidth: 400,
        maxWidth: 820,
        hideable: false,
        filter: {
          kind: 'checklist',
          single: true,
          options: facet('test').map((v) => ({
            value: v.value,
            label: v.label ?? v.value,
            count: v.count,
          })),
          value: search.test ? [search.test] : undefined,
          onChange: (v) => onSearchChange({ test: v?.[0] }),
        },
        cell: (r) => <SetupCell run={r} slug={slug} />,
      }),
      col.custom<Run>({
        id: 'results',
        header: t('runs.columns.metrics'),
        width: '28%',
        minWidth: 300,
        maxWidth: 520,
        hideable: false,
        cell: (r) => <ResultsCell run={r} slug={slug} />,
      }),
      col.stack<Run>({
        id: 'provider',
        header: t('runs.columns.provider'),
        width: 200,
        defaultHidden: true,
        sortKey: 'provider',
        filter: {
          kind: 'checklist',
          options: facet('provider_profile').map((v) => ({
            value: v.value,
            label: v.label ?? v.value,
            count: v.count,
          })),
          value: search.provider,
          onChange: (v) => onSearchChange({ provider: v }),
        },
        value: (r) => r.summary?.provider_profile?.name,
        render: (r) => providerView(t, r),
      }),
      col.stack<Run>({
        id: 'author',
        header: t('runs.columns.author'),
        width: 160,
        defaultHidden: true,
        sortKey: 'author',
        value: (r) => r.author.display_name,
        render: (r) => ({ primary: <UserLabel user={r.author} /> }),
        filter: {
          kind: 'checklist',
          options: facet('author').map((v) => ({
            value: v.value,
            label: v.label ?? v.value,
            count: v.count,
          })),
          value: search.author,
          single: true,
          onChange: (v) => onSearchChange({ author: v }),
        },
      }),
      col.actions<Run>({ title: runTitle, actions: rowActions }),
    ],
    [t, slug, search, onSearchChange, now, rowActions, facet, runTitle]
  )
  const prefs = useTablePrefs('runs', columns)

  const pill = (key: string, label: string, patch: Partial<RunListSearch>): ActivePill => ({
    key,
    label,
    onRemove: () => onSearchChange(patch),
  })
  const pills: ActivePill[] = [
    ...(search.test
      ? [pill('test', `${t('runs.columns.test')}: ${search.test}`, { test: undefined })]
      : []),
    ...(search.status ?? []).map((v) =>
      pill(`status:${v}`, `${t('runs.filters.status')}: ${t(`common.status.${v}`)}`, {
        status: search.status?.filter((x) => x !== v),
      })
    ),
    ...(search.provider ?? []).map((v) =>
      pill(
        `prov:${v}`,
        `${t('runs.filters.provider')}: ${facet('provider_profile').find((f) => f.value === v)?.label ?? v}`,
        { provider: search.provider?.filter((x) => x !== v) }
      )
    ),
    ...(search.trigger ?? []).map((v) =>
      pill(`trig:${v}`, `${t('runs.filters.trigger')}: ${t(`common.trigger.${v}`)}`, {
        trigger: search.trigger?.filter((x) => x !== v),
      })
    ),
    ...(search.author ?? []).map((v) =>
      pill(`author:${v}`, `${t('runs.filters.author')}: ${authorName(v)}`, {
        author: search.author?.filter((x) => x !== v),
      })
    ),
    ...(search.labels
      ? [pill('labels', `${t('runs.filters.labels')}: ${search.labels}`, { labels: undefined })]
      : []),
    ...(search.preset
      ? [
          pill('preset', `${t('runs.filters.preset')}: ${preset.data?.name ?? search.preset}`, {
            preset: undefined,
          }),
        ]
      : []),
    ...(search.matrixRun
      ? [
          pill(
            'matrix',
            `${t('runs.filters.matrixRun')}: ${matrixRun.data?.name ?? search.matrixRun}`,
            { matrixRun: undefined }
          ),
        ]
      : []),
    ...(search.startedFrom || search.startedTo
      ? [
          pill(
            'started',
            `${t('runs.columns.started')}: ${search.startedFrom ? new Date(search.startedFrom).toLocaleDateString() : '…'} – ${search.startedTo ? new Date(search.startedTo).toLocaleDateString() : '…'}`,
            { startedFrom: undefined, startedTo: undefined }
          ),
        ]
      : []),
    ...(search.finishedFrom || search.finishedTo
      ? [
          pill(
            'finished',
            `${t('runs.columns.finished')}: ${search.finishedFrom ? new Date(search.finishedFrom).toLocaleDateString() : '…'} – ${search.finishedTo ? new Date(search.finishedTo).toLocaleDateString() : '…'}`,
            { finishedFrom: undefined, finishedTo: undefined }
          ),
        ]
      : []),
    ...(search.durMin !== undefined || search.durMax !== undefined
      ? [
          pill(
            'dur',
            `${t('runs.columns.duration')}: ${search.durMin ?? '…'} – ${search.durMax ?? '…'} ${t('common.table.seconds')}`,
            { durMin: undefined, durMax: undefined }
          ),
        ]
      : []),
  ]
  const clearAll = () =>
    onSearchChange(
      Object.fromEntries(FILTER_KEYS.map((k) => [k, undefined])) as Partial<RunListSearch>
    )
  const filtered = pills.length > 0 || !!search.q || !!search.favorites || !!search.kept

  return (
    <Page width="wide" fill>
      <PageHeader
        title={t('runs.title')}
        icon="play"
        badge={
          runningCount > 0 ? (
            <Badge text={t('runs.live', { count: runningCount })} color="blue" icon="sync" />
          ) : undefined
        }
        actions={
          <Button
            icon="plus"
            onClick={() => void navigate({ to: '/t/$slug/launch', params: { slug } })}
          >
            {t('nav.launch')}
          </Button>
        }
      />
      <DataTableToolbar
        search={search.q}
        onSearch={(v) => onSearchChange({ q: v || undefined })}
        searchPlaceholder={t('runs.search')}
        toggles={[
          {
            key: 'active',
            label: t('nav.active'),
            value: search.status?.join(',') === 'pending,running,cancelling',
            onChange: (v) =>
              onSearchChange({ status: v ? ['pending', 'running', 'cancelling'] : undefined }),
          },
          {
            key: 'failed',
            label: t('common.status.failed'),
            value: search.status?.join(',') === 'failed',
            onChange: (v) => onSearchChange({ status: v ? ['failed'] : undefined }),
          },
          {
            key: 'fav',
            label: t('runs.filters.favorites'),
            value: !!search.favorites,
            onChange: (v) => onSearchChange({ favorites: v || undefined }),
          },
          {
            key: 'kept',
            label: t('runs.filters.kept'),
            value: !!search.kept,
            onChange: (v) => onSearchChange({ kept: v || undefined }),
          },
        ]}
        pills={pills}
        onClearAll={pills.length ? clearAll : undefined}
        count={rows.length}
        size={search.size}
        onSizeChange={(size) => onSearchChange({ size })}
        refresh={{
          interval: search.refresh,
          onIntervalChange: (refresh) => onSearchChange({ refresh }),
          onRefresh: () => void list.refetch(),
          isFetching: list.isFetching,
          paused: auto.paused,
        }}
        settings={<TableSettings prefs={prefs} />}
      />
      <DataTable<Run>
        fill
        columns={prefs.visible}
        density={prefs.density}
        rowAlign="top"
        data={rows}
        getRowId={(r) => r.id}
        loading={list.isPending}
        error={list.isError ? list.error : undefined}
        onRetry={() => void list.refetch()}
        sort={{ field: search.sort, order: search.order }}
        onSortChange={(s) =>
          onSearchChange({
            sort: (s?.field as RunListSearch['sort']) ?? 'created_at',
            order: s?.order ?? 'desc',
          })
        }
        onOverlayChange={auto.setPaused}
        selected={selected}
        onSelectedChange={setSelected}
        bulkActions={(ids) => <CompareSelectionButton slug={slug} ids={ids} />}
        rowHref={(r) => `/t/${slug}/runs/${r.id}`}
        filtered={filtered}
        onClearFilters={clearAll}
        empty={{
          message: t('runs.empty.title'),
          // «Run a test» stands in the header of the page.
          hint: t('onboarding.empty.runs'),
        }}
        footer={
          list.hasNextPage ? (
            <Stack justifyContent="space-between" alignItems="center">
              <span>{t('common.misc.showing', { count: rows.length })}</span>
              <Button
                size="sm"
                variant="secondary"
                onClick={() => void list.fetchNextPage()}
                disabled={list.isFetchingNextPage}
              >
                {t('common.actions.loadMore')}
              </Button>
            </Stack>
          ) : undefined
        }
      />

      {dialog.kind === 'clone' && (
        <RerunDrawer
          run={dialog.run}
          onClose={() => setDialog({ kind: 'none' })}
          onSubmit={(body) => rerun.mutateAsync({ run: dialog.run, body })}
        />
      )}
      {dialog.kind === 'keep' && (
        <KeepExtendModal
          run={dialog.run}
          isOpen
          onClose={() => setDialog({ kind: 'none' })}
          onSubmit={(duration) => keepExtend.mutateAsync({ run: dialog.run, duration })}
        />
      )}
      {dialog.kind === 'release' && (
        <KeepReleaseModal
          name={runTitle(dialog.run)}
          pending={keepRelease.isPending}
          onClose={() => setDialog({ kind: 'none' })}
          onConfirm={() => keepRelease.mutate(dialog.run)}
        />
      )}
      {dialog.kind === 'share' && (
        <ShareModal
          isOpen
          onClose={() => setDialog({ kind: 'none' })}
          defaultTitle={runTitle(dialog.run)}
          configs={!dialog.run.pack}
          onCreate={async (input) => {
            const share = await runMutations.share(slug, dialog.run.id, {
              scope: input.scope,
              ttl: input.ttl,
              title: input.title || undefined,
            })
            void invalidate()
            return share
          }}
        />
      )}
      <ConfirmModal
        isOpen={dialog.kind === 'delete'}
        title={t('common.confirm.deleteTitle', {
          name: dialog.kind === 'delete' ? runTitle(dialog.run) : '',
        })}
        body={t('runs.actions.deleteBody')}
        confirmText={t('common.confirm.yesDelete')}
        confirmButtonVariant="destructive"
        dismissText={t('common.actions.cancel')}
        disabled={remove.isPending}
        onConfirm={() => {
          if (dialog.kind === 'delete') remove.mutate(dialog.run)
        }}
        onDismiss={() => setDialog({ kind: 'none' })}
      />
    </Page>
  )
}
