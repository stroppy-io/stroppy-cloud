// The tenant's registry: every package it can see, with the way into the
// editor. A list page like the library's: header, toolbar, one table.
import { type PackPackage, packQueries } from '@api/queries/packs'
import { AppLink } from '@app/AppLink'
import { Page } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import type { CellLink } from '@components/DataTable/cells'
import { col } from '@components/DataTable/columns'
import { DataTable, type DataTableColumn } from '@components/DataTable/DataTable'
import { useTablePrefs } from '@components/DataTable/prefs'
import { TableSettings } from '@components/DataTable/TableSettings'
import { DataTableToolbar } from '@components/DataTable/Toolbar'
import { Badge } from '@grafana/ui'
import { filterReleases } from '@helpers/pack-search'
import { wordIn } from '@helpers/pack-texts'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import type { TFunction } from 'i18next'
import { useCallback, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { browseLink, browseVersion, editLink, newestVersion } from './list-model'

// The list's search lives in the URL; an absent or empty q shows everything.
export const packListSearchSchema = z.object({
  q: z.string().optional().catch(undefined),
})

type Pack = PackPackage

function scopeOf(t: TFunction, pkg: Pack): string {
  return pkg.scope === 'shared' ? t('packs.list.scope_shared') : t('packs.list.scope_tenant')
}

// columns is the table: the package (its title under the name), the
// area, the latest release, how many, when the newest one came, and Edit.
function columns(
  slug: string,
  t: TFunction,
  language: string,
  open: (link: CellLink) => void
): DataTableColumn<Pack>[] {
  return [
    col.identity<Pack>({
      id: 'package',
      header: t('packs.list.columns.package'),
      render: (pkg) => ({
        title: `${pkg.owner}/${pkg.name}`,
        link: browseLink(slug, pkg),
        subtitle: wordIn(pkg.title, language) || undefined,
      }),
    }),
    col.custom<Pack>({
      id: 'scope',
      header: t('packs.list.columns.scope'),
      value: (pkg) => scopeOf(t, pkg),
      cell: (pkg) => (
        <Badge color={pkg.scope === 'shared' ? 'purple' : 'green'} text={scopeOf(t, pkg)} />
      ),
    }),
    col.custom<Pack>({
      id: 'latest',
      header: t('packs.list.columns.latest'),
      value: browseVersion,
      mono: true,
      cell: (pkg) => {
        const version = browseVersion(pkg)
        return version ? (
          <AppLink
            to="/t/$slug/packs/$owner/$name/$version"
            params={{ slug, owner: pkg.owner, name: pkg.name, version }}
          >
            {version}
          </AppLink>
        ) : (
          '—'
        )
      },
    }),
    col.number<Pack>({
      id: 'versions',
      header: t('packs.list.columns.versions'),
      value: (pkg) => pkg.versions.length,
      width: 120,
    }),
    col.time<Pack>({
      id: 'updated',
      header: t('packs.list.columns.updated'),
      value: newestVersion,
    }),
    col.actions<Pack>({
      title: (pkg) => `${pkg.owner}/${pkg.name}`,
      actions: (pkg) => [
        {
          key: 'edit',
          label: t('packs.list.edit'),
          icon: 'edit',
          onClick: () => open(editLink(slug, pkg)),
        },
      ],
    }),
  ]
}

export function PackListPage({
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
  const list = useQuery(packQueries.list(slug))
  const packs = useMemo(() => filterReleases(list.data?.data ?? [], q), [list.data, q])
  const open = useCallback((link: CellLink) => void navigate(link), [navigate])
  const cols = useMemo(() => columns(slug, t, i18n.language, open), [slug, t, i18n.language, open])
  const prefs = useTablePrefs('packs', cols)

  return (
    <Page width="wide" fill>
      <PageHeader
        icon="layers-alt"
        title={t('packs.list.title')}
        subtitle={t('packs.list.subtitle')}
      />
      <DataTableToolbar
        search={q ?? ''}
        onSearch={onSearchChange}
        count={packs.length}
        settings={<TableSettings prefs={prefs} />}
      />
      <DataTable<Pack>
        columns={prefs.visible}
        data={packs}
        getRowId={(pkg) => `${pkg.owner}/${pkg.name}`}
        clientSort
        density={prefs.density}
        fill
        loading={list.isPending}
        error={list.error}
        onRetry={() => void list.refetch()}
        empty={{ message: t('packs.list.empty') }}
        filtered={!!q && packs.length === 0}
        onClearFilters={() => onSearchChange(undefined)}
        aria-label={t('packs.list.title')}
      />
    </Page>
  )
}
