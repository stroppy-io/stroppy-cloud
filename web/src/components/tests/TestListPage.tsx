import { type TestEntry, testQueries } from '@api/queries/tests'
import { Page } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import type { CellLink } from '@components/DataTable/cells'
import { col } from '@components/DataTable/columns'
import { DataTable, type DataTableColumn } from '@components/DataTable/DataTable'
import { useTablePrefs } from '@components/DataTable/prefs'
import { TableSettings } from '@components/DataTable/TableSettings'
import { DataTableToolbar } from '@components/DataTable/Toolbar'
import { browseLink, browseVersion, editLink } from '@components/packs/list-model'
import { RelativeTime } from '@components/RelativeTime'
import { StatusBadge } from '@components/StatusBadge'
import { Badge, Stack } from '@grafana/ui'
import { filterReleases } from '@helpers/pack-search'
import { wordIn } from '@helpers/pack-texts'
import { testName } from '@helpers/test-address'
import { useTenant } from '@hooks/useTenant'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

// The list's search lives in the URL; an absent or empty q shows everything.
export const testListSearchSchema = z.object({
  q: z.string().optional().catch(undefined),
})

// The tests the tenant can run, the shipped ones and its own.
export function TestListPage({
  slug,
  q,
  onSearchChange,
}: {
  slug: string
  q: string | undefined
  onSearchChange: (q: string | undefined) => void
}) {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const { can } = useTenant()
  const canRun = can('run')
  const list = useQuery(testQueries.list(slug))
  const rows = useMemo(() => {
    const entries = list.data?.data ?? []
    const shown = new Set(
      filterReleases(
        entries.map((entry) => entry.test),
        q
      )
    )
    return entries.filter((entry) => shown.has(entry.test))
  }, [list.data, q])
  const columns = useMemo<DataTableColumn<TestEntry>[]>(() => {
    const open = (link: CellLink) => void navigate(link)
    const launchLink = ({ test }: TestEntry): CellLink => ({
      ...browseLink(slug, test),
      search: { launch: true },
    })
    return [
      col.identity<TestEntry>({
        id: 'test',
        header: t('tests.columns.test'),
        render: ({ test }) => ({
          title: wordIn(test.title, i18n.language) || test.name,
          link: browseLink(slug, test),
          subtitle: testName(test),
        }),
      }),
      col.text<TestEntry>({
        id: 'about',
        header: t('tests.columns.about'),
        width: '38%',
        minWidth: 280,
        value: ({ test }) => wordIn(test.about, i18n.language) || undefined,
      }),
      col.custom<TestEntry>({
        id: 'scope',
        header: t('packs.list.columns.scope'),
        width: 110,
        value: ({ test }) => t(`packs.list.scope_${test.scope}`),
        cell: ({ test }) => (
          <Badge
            color={test.scope === 'shared' ? 'purple' : 'green'}
            text={t(`packs.list.scope_${test.scope}`)}
          />
        ),
      }),
      col.custom<TestEntry>({
        id: 'latest',
        header: t('packs.list.columns.latest'),
        width: 120,
        mono: true,
        value: ({ test }) => browseVersion(test),
        cell: ({ test }) => browseVersion(test) ?? '—',
      }),
      col.number<TestEntry>({
        id: 'runs',
        header: t('nav.runs'),
        width: 110,
        value: ({ usage }) => usage.runs,
      }),
      col.custom<TestEntry>({
        id: 'last',
        header: t('tests.columns.lastRun'),
        width: 190,
        value: ({ usage }) => usage.last_run?.created_at,
        cell: ({ usage }) =>
          usage.last_run ? (
            <Stack alignItems="center" gap={1}>
              <StatusBadge status={usage.last_run.status} iconOnly />
              <RelativeTime value={usage.last_run.created_at} />
            </Stack>
          ) : (
            '—'
          ),
      }),
      col.actions<TestEntry>({
        title: ({ test }) => testName(test),
        actions: (entry) => [
          {
            key: 'launch',
            label: t('tests.launch'),
            icon: 'play',
            disabled: !canRun,
            disabledReason: t('runs.actions.noPermission'),
            onClick: () => open(launchLink(entry)),
          },
          {
            key: 'runs',
            label: t('tests.allRuns'),
            icon: 'list-ul',
            onClick: () =>
              open({
                to: '/t/$slug/runs',
                params: { slug },
                search: { test: testName(entry.test) },
              }),
          },
          {
            key: 'edit',
            label: t('packs.list.edit'),
            icon: 'edit',
            onClick: () => open(editLink(slug, entry.test)),
          },
        ],
      }),
    ]
  }, [slug, t, i18n.language, navigate, canRun])
  const prefs = useTablePrefs('tests', columns)

  return (
    <Page width="wide" fill>
      <PageHeader icon="vial" title={t('nav.tests')} subtitle={t('tests.subtitle')} />
      <DataTableToolbar
        search={q ?? ''}
        onSearch={onSearchChange}
        count={rows.length}
        settings={<TableSettings prefs={prefs} />}
      />
      <DataTable<TestEntry>
        columns={prefs.visible}
        data={rows}
        getRowId={({ test }) => testName(test)}
        clientSort
        density={prefs.density}
        fill
        loading={list.isPending}
        error={list.error}
        onRetry={() => void list.refetch()}
        empty={{ message: t('tests.empty') }}
        filtered={!!q && rows.length === 0}
        onClearFilters={() => onSearchChange(undefined)}
        aria-label={t('nav.tests')}
      />
    </Page>
  )
}
