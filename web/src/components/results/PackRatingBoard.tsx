import { api, unwrap } from '@api/client'
import { keys } from '@api/queries/keys'
import { packQueries } from '@api/queries/packs'
import { readTenantPackRating, type TenantPackRatingQuery } from '@api/queries/results'
import { ErrorState } from '@app/ErrorState'
import {
  Button,
  Combobox,
  Field,
  LoadingPlaceholder,
  RadioButtonGroup,
  Stack,
  Text,
} from '@grafana/ui'
import { usePackDictionaries } from '@hooks/usePackDictionaries'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { PackRatingTable } from './PackRatingTable'
import { packRatingTables } from './pack-rating-model'
import type { RatingSearch } from './RatingPage'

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
  const { t } = useTranslation()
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
  const params: TenantPackRatingQuery = {
    owner,
    name,
    period: search.period,
    origin: search.packOrigin,
  }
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
        : readTenantPackRating(slug, { ...params, cursor }, signal)
    },
    getNextPageParam: (page) => page.meta.next_cursor ?? undefined,
  })
  const rows = rating.data?.pages.flatMap((page) => page.data) ?? []
  const tables = packRatingTables(rows)
  // A row names its release as `owner/name@version`; the release carries
  // the titles of its tests, ranks and inputs.
  const dictionaries = usePackDictionaries(
    slug,
    rows.map((row) => row.pack)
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
        packs.isPending ? (
          <LoadingPlaceholder text={t('common.misc.loading')} />
        ) : (
          <Stack direction="column" gap={2}>
            <Text color="secondary">
              {t(options.length ? 'results.packRating.guide' : 'results.packRating.noPacks')}
            </Text>
            <Stack wrap="wrap">
              {options.slice(0, 8).map((option) => (
                <Button
                  key={option.value}
                  variant="secondary"
                  onClick={() => onSearchChange({ pack: option.value })}
                >
                  {option.label}
                </Button>
              ))}
            </Stack>
          </Stack>
        )
      ) : rating.isPending ? (
        <LoadingPlaceholder text={t('common.misc.loading')} />
      ) : rating.isError ? (
        <ErrorState error={rating.error} onRetry={() => void rating.refetch()} compact />
      ) : !tables.length ? (
        <Text color="secondary">{t('results.packRating.empty')}</Text>
      ) : null}
      {tables.map(([id, tableRows]) => (
        <PackRatingTable
          key={id}
          head={tableRows[0]}
          rows={tableRows}
          texts={dictionaries.get(tableRows[0].pack)}
          slug={global ? undefined : slug}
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
