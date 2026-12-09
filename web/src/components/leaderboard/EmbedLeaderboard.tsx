import { isApiError } from '@api/errors'
import { meQueries } from '@api/queries/me'
import { ratingQueries } from '@api/queries/results'
import { PackLeaderboard, packRatingSearchSchema } from '@components/leaderboard/PackLeaderboard'
import { usePublicPackTexts } from '@components/results/usePublicPackTexts'
import { css, cx } from '@emotion/css'
import { type GrafanaTheme2, ThemeContext } from '@grafana/data'
import { EmptyState, LoadingPlaceholder, useStyles2 } from '@grafana/ui'
import { formatMetric } from '@helpers/format'
import { type EmbedTheme, useEmbedBridge, useEmbedNavigationGuard } from '@hooks/useEmbedBridge'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { getAppTheme } from '@/styles/theme'

// The rating for an <iframe> elsewhere (stroppy.io): no chrome, the host
// picks the theme, the package line and how many rows; every row and the
// footer open Stroppy Cloud in a new tab. With filters=1 it is the whole
// public leaderboard with its filters in the frame's URL. The frame tells
// its page its height and takes theme changes by postMessage
// (useEmbedBridge; protocol in web/AGENTS.md §6a).

export const embedSearchSchema = packRatingSearchSchema.extend({
  theme: z.enum(['dark', 'light']).default('dark').catch('dark'),
  limit: z.coerce.number().int().min(1).max(50).default(10).catch(10),
  /** 1 = the full board with its filters. */
  filters: z.coerce.number().int().optional().catch(undefined),
  /** transparent = no background of its own (the page shows through). */
  bg: z.enum(['transparent']).optional().catch(undefined),
})
export type EmbedSearch = z.infer<typeof embedSearchSchema>

const getStyles = (theme: GrafanaTheme2) => ({
  // No minimum height: the frame takes this height (a 100vh minimum would
  // feed the frame's own height back into it).
  root: css({
    display: 'flex',
    flexDirection: 'column',
    gap: theme.spacing(1.5),
    padding: theme.spacing(2),
    background: theme.colors.background.primary,
    color: theme.colors.text.primary,
    fontFamily: theme.typography.fontFamily,
  }),
  transparent: css({ background: 'transparent' }),
  // Out of the column's flow (no extra gap); the menus inside are fixed-positioned.
  portal: css({ position: 'absolute', top: 0, left: 0 }),
  rootBox: css({ position: 'relative' }),
  head: css({
    display: 'flex',
    alignItems: 'baseline',
    gap: theme.spacing(1),
    fontWeight: theme.typography.fontWeightMedium,
  }),
  unit: css({ color: theme.colors.text.secondary, fontWeight: theme.typography.fontWeightRegular }),
  rows: css({ display: 'flex', flexDirection: 'column' }),
  row: css({
    display: 'grid',
    gridTemplateColumns: '2em minmax(0, 1fr) auto',
    alignItems: 'center',
    columnGap: theme.spacing(1.5),
    padding: theme.spacing(0.75, 0),
    borderBottom: `1px solid ${theme.colors.border.weak}`,
    textDecoration: 'none',
    color: theme.colors.text.primary,
    '&:hover': { background: theme.colors.action.hover, color: theme.colors.text.primary },
    '&:focus-visible': { outline: `2px solid ${theme.colors.primary.main}`, outlineOffset: 2 },
  }),
  place: css({
    textAlign: 'right',
    fontVariantNumeric: 'tabular-nums',
    color: theme.colors.text.secondary,
  }),
  who: css({ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }),
  value: css({
    fontFamily: theme.typography.fontFamilyMonospace,
    fontVariantNumeric: 'tabular-nums',
    whiteSpace: 'nowrap',
  }),
  foot: css({
    display: 'inline-flex',
    alignItems: 'center',
    gap: theme.spacing(0.5),
    alignSelf: 'flex-end',
    color: theme.colors.text.link,
    fontSize: theme.typography.bodySmall.fontSize,
  }),
})

// The compact widget: one package line, `limit` rows, the measure the line's
// rank compares. The line is `pack` (stroppy/<name>) or the first one rated.
function Rows({ search, onReady }: { search: EmbedSearch; onReady: () => void }) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const rated = useQuery(ratingQueries.publicRated(search.period))
  const off = rated.isError && isApiError(rated.error) && rated.error.status === 404
  const lines = rated.data?.data ?? []
  const name = search.pack ? search.pack.replace(/^stroppy\//, '') : lines[0]?.name
  const rating = useInfiniteQuery({
    ...ratingQueries.public({
      name: name ?? '',
      period: search.period,
      origin: search.origin,
      test: search.test,
      rank: search.rank,
    }),
    enabled: !off && !!name,
  })
  const settled = !off && !rated.isPending && !rating.isPending
  useEffect(() => {
    if (settled) onReady()
  }, [settled, onReady])
  const rows = (rating.data?.pages.flatMap((page) => page.data) ?? []).slice(0, search.limit)
  const texts = usePublicPackTexts(rows.map((row) => row.pack))
  const origin = window.location.origin
  const full = new URL('/leaderboard', origin)
  if (name) full.searchParams.set('pack', `stroppy/${name}`)
  if (search.period !== '30d') full.searchParams.set('period', search.period)

  if (off) return <EmptyState variant="not-found" message={t('landing.rating.off')} />
  if (rated.isError)
    return <EmptyState variant="not-found" message={t('landing.rating.unavailable')} />
  if (rating.isPending) return <LoadingPlaceholder text={t('common.misc.loading')} />
  if (rating.isError)
    return <EmptyState variant="not-found" message={t('landing.rating.unavailable')} />
  if (rows.length === 0)
    return <EmptyState variant="not-found" message={t('landing.rating.noEntries')} />
  const measure = texts.get(rows[0]?.pack ?? '')?.get(`measures.${rows[0].measure}`)
  return (
    <>
      <div className={styles.head}>{measure ?? t('landing.rating.metric')}</div>
      <div className={styles.rows}>
        {rows.map((row) => (
          <a
            key={row.pack}
            className={styles.row}
            href={full.toString()}
            target="_blank"
            rel="noreferrer"
          >
            <span className={styles.place}>{row.rank}</span>
            <span className={styles.who}>{row.tenant_name ?? t('results.rating.anonymous')}</span>
            <span className={styles.value}>{formatMetric(row.value, row.unit)}</span>
          </a>
        ))}
      </div>
      <a className={styles.foot} href={full.toString()} target="_blank" rel="noreferrer">
        {t('landing.rating.embedFooter')}
      </a>
    </>
  )
}

function Board({
  search,
  onSearchChange,
  onReady,
}: {
  search: EmbedSearch
  onSearchChange: (next: Partial<EmbedSearch>) => void
  onReady: () => void
}) {
  return (
    <PackLeaderboard search={search} onSearchChange={onSearchChange} embedded onReady={onReady} />
  )
}

function Embed({
  search,
  onSearchChange,
  onTheme,
}: {
  search: EmbedSearch
  onSearchChange: (next: Partial<EmbedSearch>) => void
  onTheme: (t: EmbedTheme) => void
}) {
  const styles = useStyles2(getStyles)
  const root = useRef<HTMLDivElement>(null)
  const config = useQuery(meQueries.publicConfig())
  const origins = useMemo(() => config.data?.embed_origins ?? [], [config.data])
  const [ready, setReady] = useState(false)
  const markReady = useMemo(() => () => setReady(true), [])
  useEmbedBridge(root, { ready, origins, onTheme })
  useEmbedNavigationGuard()
  const transparent = search.bg === 'transparent'
  useEffect(() => {
    if (!transparent) return
    // The app's global styles paint the page; the host page shows through
    // instead. A browser paints an opaque backdrop under a frame whose
    // color-scheme differs from its <iframe> element's (the app says dark),
    // so the page drops to `normal`; the host gives the <iframe> the same.
    for (const el of [document.documentElement, document.body]) {
      el.style.setProperty('background', 'transparent', 'important')
      el.style.setProperty('color-scheme', 'normal', 'important')
    }
  }, [transparent])
  return (
    <div ref={root} className={cx(styles.root, styles.rootBox, transparent && styles.transparent)}>
      {search.filters === 1 ? (
        <Board search={search} onSearchChange={onSearchChange} onReady={markReady} />
      ) : (
        <Rows search={search} onReady={markReady} />
      )}
      {/* Dropdowns render here, inside the frame's measured root (Grafana's
          Portal looks this id up), not at the end of <body>. */}
      <div id="grafana-portal-container" className={styles.portal} />
    </div>
  )
}

export function EmbedLeaderboard({
  search,
  onSearchChange,
}: {
  search: EmbedSearch
  onSearchChange: (next: Partial<EmbedSearch>) => void
}) {
  // The page may switch the theme later by postMessage, without a reload.
  const [override, setOverride] = useState<EmbedTheme>()
  const name = override ?? search.theme
  const theme = useMemo(() => getAppTheme(name), [name])
  return (
    <ThemeContext.Provider value={theme}>
      <Embed search={search} onSearchChange={onSearchChange} onTheme={setOverride} />
    </ThemeContext.Provider>
  )
}
