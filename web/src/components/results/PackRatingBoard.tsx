import { api, unwrap } from '@api/client'
import { keys } from '@api/queries/keys'
import { readTenantTestRating, type TenantTestRatingQuery } from '@api/queries/results'
import { testQueries } from '@api/queries/tests'
import { ErrorState } from '@app/ErrorState'
import { Combobox } from '@components/Combobox'
import { Button, Field, LoadingPlaceholder, RadioButtonGroup, Stack, Text } from '@grafana/ui'
import { wordIn } from '@helpers/pack-texts'
import { testName } from '@helpers/test-address'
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
  const { t, i18n } = useTranslation()
  const global = search.packScope === 'global' && globalEnabled
  const tests = useQuery(testQueries.list(slug))
  const options = (tests.data?.data ?? [])
    .filter(({ test }) => !global || test.owner === 'stroppy')
    .map(({ test }) => {
      const address = testName(test)
      return {
        label: wordIn(test.title, i18n.language) || address,
        value: address,
        description: address,
      }
    })
  const selected = options.find((option) => option.value === search.test)
  const [owner = '', name = ''] = selected?.value.split('/') ?? []
  const params: TenantTestRatingQuery = {
    owner,
    name,
    period: search.period,
    origin: search.packOrigin,
  }
  const rating = useInfiniteQuery({
    queryKey: [...keys.t(slug), 'tests', 'rating', global, params],
    enabled: !!selected,
    initialPageParam: '',
    queryFn: ({ pageParam, signal }) => {
      const cursor = pageParam || undefined
      return global
        ? unwrap(
            api.GET('/api/v1/public/tests/rating', {
              params: { query: { name, period: params.period, origin: params.origin, cursor } },
              signal,
            })
          )
        : readTenantTestRating(slug, { ...params, cursor }, signal)
    },
    getNextPageParam: (page) => page.meta.next_cursor ?? undefined,
  })
  const rows = rating.data?.pages.flatMap((page) => page.data) ?? []
  const tables = packRatingTables(rows)
  // A row names its release as `owner/name@version`; the release carries
  // the titles of its ranks and inputs.
  const dictionaries = usePackDictionaries(
    slug,
    rows.map((row) => row.test)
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
                  test: packScope === 'global' && owner !== 'stroppy' ? undefined : search.test,
                })
              }
            />
          </Field>
        )}
        <Field label={t('results.packRating.test')}>
          <Combobox
            options={options}
            value={selected?.value ?? null}
            loading={tests.isPending}
            onChange={(option) => onSearchChange({ test: option?.value })}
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
      {tests.isError ? (
        <ErrorState error={tests.error} onRetry={() => void tests.refetch()} compact />
      ) : !selected ? (
        tests.isPending ? (
          <LoadingPlaceholder text={t('common.misc.loading')} />
        ) : (
          <Stack direction="column" gap={2}>
            <Text color="secondary">
              {t(options.length ? 'results.packRating.guide' : 'results.packRating.noTests')}
            </Text>
            <Stack wrap="wrap">
              {options.slice(0, 8).map((option) => (
                <Button
                  key={option.value}
                  variant="secondary"
                  onClick={() => onSearchChange({ test: option.value })}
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
          texts={dictionaries.get(tableRows[0].test)}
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
