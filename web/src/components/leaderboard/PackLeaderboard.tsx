import { isApiError } from '@api/errors'
import { ratingQueries } from '@api/queries/results'
import { ErrorState } from '@app/ErrorState'
import { PackRatingTable } from '@components/results/PackRatingTable'
import { packRatingTables } from '@components/results/pack-rating-model'
import { usePublicPackTexts } from '@components/results/usePublicPackTexts'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import {
  Button,
  Combobox,
  EmptyState,
  Field,
  LoadingPlaceholder,
  RadioButtonGroup,
  Stack,
  useStyles2,
} from '@grafana/ui'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useEffect, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { boardState } from './board-state'

export const RATING_PERIODS = ['7d', '30d', '90d', '1y', 'all'] as const

// Search params of the public leaderboard: the package line, its window and
// the hardware origin. The line is `stroppy/<name>`; unset = the first one
// rated in the period.
export const packRatingSearchSchema = z.object({
  pack: z.string().optional().catch(undefined),
  period: z.enum(RATING_PERIODS).default('30d').catch('30d'),
  origin: z.enum(['brought', 'provisioned']).optional().catch(undefined),
  /** Only this test's ranks, as the address names it. */
  test: z.string().optional().catch(undefined),
  /** Only this rank key. */
  rank: z.string().optional().catch(undefined),
})
export type PackRatingSearch = z.infer<typeof packRatingSearchSchema>

export const PACK_RATING_DEFAULTS = { period: '30d' } as const

const getStyles = (theme: GrafanaTheme2) => ({
  filters: css({
    display: 'flex',
    flexWrap: 'wrap',
    gap: theme.spacing(2),
    alignItems: 'flex-end',
  }),
  sections: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(3) }),
})

/**
 * The public rating: the rated system package lines, one comparison table per
 * declared rank. Data is public (`/api/v1/public/packs/*`); a 404 means the
 * installation keeps its rating switched off.
 */
export function PackLeaderboard({
  search,
  onSearchChange,
  embedded,
  onReady,
}: {
  search: PackRatingSearch
  onSearchChange: (next: Partial<PackRatingSearch>) => void
  /** In an <iframe> elsewhere: rows and the footer open the app in a new tab. */
  embedded?: boolean
  /** Called once the rows (or an error, or the "off" message) are there to draw. */
  onReady?: () => void
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const rated = useQuery(ratingQueries.publicRated(search.period))
  const off = rated.isError && isApiError(rated.error) && rated.error.status === 404
  const lines = rated.data?.data ?? []
  const options = lines.map((line) => ({
    label: `stroppy/${line.name}`,
    value: line.name,
    description: t('landing.rating.ratedRuns', { count: line.runs }),
  }))
  const name = search.pack ?? options[0]?.value
  const entries = useInfiniteQuery({
    ...ratingQueries.public({
      name: name ?? '',
      period: search.period,
      origin: search.origin,
      test: search.test,
      rank: search.rank,
    }),
    enabled: !off && !!name,
  })
  const rows = entries.data?.pages.flatMap((page) => page.data) ?? []
  const tables = useMemo(() => packRatingTables(rows), [rows])
  const texts = usePublicPackTexts(rows.map((row) => row.pack))
  const settled = boardState(rated.status, Boolean(name), entries.status) !== 'loading'
  useEffect(() => {
    if (settled) onReady?.()
  }, [settled, onReady])
  const narrowed = search.pack !== undefined || search.origin !== undefined

  if (off) return <EmptyState variant="not-found" message={t('landing.rating.off')} />

  if (rated.isError) return <ErrorState error={rated.error} onRetry={() => void rated.refetch()} />

  if (rated.isPending || (entries.isPending && !!name))
    return <LoadingPlaceholder text={t('common.misc.loading')} />

  if (lines.length === 0)
    return <EmptyState variant="not-found" message={t('landing.rating.noPackages')} />

  if (entries.isError)
    return <ErrorState error={entries.error} onRetry={() => void entries.refetch()} />

  return (
    <Stack direction="column" gap={3}>
      <div className={styles.filters}>
        <Field label={t('landing.rating.package')}>
          <Combobox
            options={options}
            value={name ?? null}
            onChange={(option) => onSearchChange({ pack: option?.value })}
          />
        </Field>
        <Field label={t('results.packRating.origin')}>
          <Combobox<'brought' | 'provisioned'>
            options={[
              { label: t('results.packRating.brought'), value: 'brought' },
              { label: t('results.packRating.provisioned'), value: 'provisioned' },
            ]}
            value={search.origin ?? null}
            placeholder={t('results.packRating.anyOrigin')}
            isClearable
            onChange={(option) => onSearchChange({ origin: option?.value })}
          />
        </Field>
        <Field label={t('results.rating.period.title')}>
          <RadioButtonGroup
            options={RATING_PERIODS.map((p) => ({
              label: t(`results.rating.period.${p}`),
              value: p,
            }))}
            value={search.period}
            onChange={(period) => onSearchChange({ period })}
          />
        </Field>
        {narrowed && (
          <Button
            size="sm"
            variant="secondary"
            fill="text"
            onClick={() => onSearchChange({ pack: undefined, origin: undefined })}
          >
            {t('results.rating.filters.reset')}
          </Button>
        )}
      </div>
      {tables.length === 0 ? (
        <EmptyState variant="not-found" message={t('landing.rating.noEntries')} />
      ) : (
        <div className={styles.sections}>
          {tables.map(([id, tableRows]) => (
            <PackRatingTable
              key={id}
              head={tableRows[0]}
              rows={tableRows}
              texts={texts.get(tableRows[0].pack)}
            />
          ))}
        </div>
      )}
      {entries.hasNextPage && (
        <Stack justifyContent="center">
          <Button
            variant="secondary"
            onClick={() => void entries.fetchNextPage()}
            disabled={entries.isFetchingNextPage}
          >
            {t('common.actions.loadMore')}
          </Button>
        </Stack>
      )}
      {embedded && <EmbedFooter name={name} period={search.period} />}
    </Stack>
  )
}

// The embed's way out: the whole leaderboard of this line in a new tab.
function EmbedFooter({ name, period }: { name: string | undefined; period: string }) {
  const { t } = useTranslation()
  const styles = useStyles2(footerStyles)
  const full = new URL('/leaderboard', window.location.origin)
  if (name) full.searchParams.set('pack', `stroppy/${name}`)
  if (period !== '30d') full.searchParams.set('period', period)
  return (
    <a className={styles.foot} href={full.toString()} target="_blank" rel="noreferrer">
      {t('landing.rating.embedFooter')}
    </a>
  )
}

const footerStyles = (theme: GrafanaTheme2) => ({
  foot: css({
    display: 'inline-flex',
    alignItems: 'center',
    gap: theme.spacing(0.5),
    alignSelf: 'flex-end',
    color: theme.colors.text.link,
    fontSize: theme.typography.bodySmall.fontSize,
  }),
})
