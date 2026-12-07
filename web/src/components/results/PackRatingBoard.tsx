import { api, unwrap } from '@api/client'
import { keys } from '@api/queries/keys'
import { packQueries } from '@api/queries/packs'
import type { Paths } from '@api/types'
import { ErrorState } from '@app/ErrorState'
import { col } from '@components/DataTable/columns'
import { DataTable, type DataTableColumn } from '@components/DataTable/DataTable'
import {
  Badge,
  Button,
  Combobox,
  EmptyState,
  Field,
  LoadingPlaceholder,
  RadioButtonGroup,
  Stack,
  Text,
} from '@grafana/ui'
import { formatMetric, shortId } from '@helpers/format'
import { useInfiniteQuery, useQueries, useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { type PackRatingEntry, packRatingTables } from './pack-rating-model'
import type { RatingSearch } from './RatingPage'

type Query = Paths['/api/v1/t/{slug}/packs/rating']['get']['parameters']['query']

export function PackRatingBoard({
  slug,
  search,
  onSearchChange,
  globalEnabled,
}: {
  slug: string
  search: RatingSearch
  onSearchChange: (next: Partial<RatingSearch>) => void
  globalEnabled: boolean
}) {
  const { t, i18n } = useTranslation()
  const global = search.packScope === 'global' && globalEnabled
  const packs = useQuery(packQueries.list(slug))
  const options = (packs.data?.data ?? [])
    .filter((pack) => !global || pack.owner === 'stroppy')
    .map((pack) => {
      const address = `${pack.owner}/${pack.name}`
      return { label: address, value: address, description: pack.description }
    })
  const selected = options.find((pack) => pack.value === search.pack)
  const [owner = '', name = ''] = selected?.value.split('/') ?? []
  const params: Query = { owner, name, period: search.period, origin: search.packOrigin }
  const rating = useInfiniteQuery({
    queryKey: [...keys.t(slug), 'packs', 'rating', global, params],
    enabled: !!selected,
    initialPageParam: '',
    queryFn: ({ pageParam, signal }) => {
      const cursor = pageParam || undefined
      return global
        ? unwrap(
            api.GET('/api/v1/public/packs/rating', {
              params: { query: { name, period: params.period, origin: params.origin, cursor } },
              signal,
            })
          )
        : unwrap(
            api.GET('/api/v1/t/{slug}/packs/rating', {
              params: { path: { slug }, query: { ...params, cursor } },
              signal,
            })
          )
    },
    getNextPageParam: (page) => page.meta.next_cursor ?? undefined,
  })
  const rows = rating.data?.pages.flatMap((page) => page.data) ?? []
  const tables = packRatingTables(rows)
  // A row names its release as `owner/name@version`; the release carries
  // the titles of its tests, ranks and inputs.
  const addresses = [...new Set(rows.map((row) => row.pack))]
  const dictionaries = useQueries({
    queries: addresses.map((address) => {
      const [owner = '', name = '', version = ''] = address.split(/[/@]/)
      return packQueries.texts(slug, owner, name, version, i18n.language)
    }),
    combine: (results) => new Map(results.map((result, i) => [addresses[i], result.data])),
  })
  const columns = useMemo<DataTableColumn<PackRatingEntry>[]>(
    () => [
      col.custom<PackRatingEntry>({
        id: 'place',
        header: t('results.rating.columns.rank'),
        width: 75,
        align: 'right',
        value: (row) => row.rank,
        cell: (row) => row.rank,
      }),
      col.identity<PackRatingEntry>({
        id: 'run',
        header: t('results.rating.columns.run'),
        minWidth: 170,
        render: (row) =>
          global
            ? { title: row.tenant_name ?? t('results.rating.anonymous'), subtitle: row.pack }
            : {
                title: row.pack,
                subtitle: shortId(row.run_id),
                link: { to: '/t/$slug/runs/$id', params: { slug, id: row.run_id } },
              },
      }),
      col.custom<PackRatingEntry>({
        id: 'value',
        header: t('results.packRating.value'),
        align: 'right',
        value: (row) => row.value,
        cell: (row) => formatMetric(row.value, row.unit),
      }),
      col.custom<PackRatingEntry>({
        id: 'origin',
        header: t('results.rating.columns.hardware'),
        value: (row) => row.origin,
        cell: (row) =>
          row.origin === 'brought' ? (
            <Badge color="orange" text={t('results.packRating.brought')} />
          ) : (
            row.class || '—'
          ),
      }),
      col.custom<PackRatingEntry>({
        id: 'count',
        header: t('results.rating.columns.runs'),
        align: 'right',
        value: (row) => row.runs,
        cell: (row) => row.runs,
      }),
    ],
    [global, slug, t]
  )

  return (
    <Stack direction="column" gap={2}>
      <Stack gap={2} wrap="wrap" alignItems="flex-end">
        {globalEnabled && (
          <Field label={t('results.packRating.scope')}>
            <RadioButtonGroup<'tenant' | 'global'>
              value={global ? 'global' : 'tenant'}
              options={[
                { label: t('results.rating.tabs.tenant'), value: 'tenant' },
                { label: t('results.rating.tabs.global'), value: 'global' },
              ]}
              onChange={(packScope) =>
                onSearchChange({
                  packScope,
                  pack: packScope === 'global' && owner !== 'stroppy' ? undefined : search.pack,
                })
              }
            />
          </Field>
        )}
        <Field label={t('results.packRating.package')}>
          <Combobox
            options={options}
            value={selected?.value ?? null}
            loading={packs.isPending}
            onChange={(option) => onSearchChange({ pack: option?.value })}
          />
        </Field>
        <Field label={t('results.packRating.origin')}>
          <Combobox<'brought' | 'provisioned'>
            options={[
              { label: t('results.packRating.brought'), value: 'brought' },
              { label: t('results.packRating.provisioned'), value: 'provisioned' },
            ]}
            value={search.packOrigin ?? null}
            isClearable
            onChange={(option) => onSearchChange({ packOrigin: option?.value })}
          />
        </Field>
      </Stack>
      {packs.isError ? (
        <ErrorState error={packs.error} onRetry={() => void packs.refetch()} compact />
      ) : !selected ? (
        <EmptyState variant="not-found" message={t('results.packRating.select')} />
      ) : rating.isPending ? (
        <LoadingPlaceholder text={t('common.misc.loading')} />
      ) : rating.isError ? (
        <ErrorState error={rating.error} onRetry={() => void rating.refetch()} compact />
      ) : !tables.length ? (
        <EmptyState variant="not-found" message={t('results.packRating.empty')} />
      ) : null}
      {tables.map(([id, rows]) => (
        <RatingTable
          key={id}
          head={rows[0]}
          rows={rows}
          columns={columns}
          texts={dictionaries.get(rows[0].pack)}
        />
      ))}
      {rating.hasNextPage ? (
        <Button
          variant="secondary"
          disabled={rating.isFetchingNextPage}
          onClick={() => void rating.fetchNextPage()}
        >
          {t('results.packRating.more')}
        </Button>
      ) : null}
    </Stack>
  )
}

// One comparison table: the rank it ranks by, the values every row of the
// table shares, then the places.
function RatingTable({
  head,
  rows,
  columns,
  texts,
}: {
  head: PackRatingEntry
  rows: PackRatingEntry[]
  columns: DataTableColumn<PackRatingEntry>[]
  texts: ReadonlyMap<string, string> | undefined
}) {
  const { t } = useTranslation()
  const title = (key: string) => texts?.get(key) ?? key
  const shared = { ...head.labels, ...head.compare, ...head.partition }
  // The result column is named after the measure the rank compares.
  const titled = columns.map((column) =>
    column.id === 'value'
      ? {
          ...column,
          header: texts?.get(`measures.${head.measure}`) ?? t('results.packRating.value'),
        }
      : column
  )
  return (
    <section>
      <Text element="h3" variant="h5">
        {title(`tests.${head.test}`)} · {title(`ranks.${head.key}`)}
      </Text>
      <Stack gap={1} wrap="wrap">
        <Badge color="blue" text={t(`results.packRating.aggregate.${head.aggregate}`)} />
        {Object.entries(shared).map(([key, value]) => (
          <Badge
            key={key}
            color="darkgrey"
            text={`${texts?.get(`inputs.${key}`) ?? key}: ${value}`}
          />
        ))}
      </Stack>
      <DataTable columns={titled} data={rows} getRowId={(row) => `${row.pack}/${row.run_id}`} />
    </section>
  )
}
