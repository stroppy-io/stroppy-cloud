import type { MatrixRun } from '@api/queries/presets'
import { ratingQueries } from '@api/queries/results'
import type { Run, Schedule } from '@api/types'
import { AppLink } from '@app/AppLink'
import { ErrorState } from '@app/ErrorState'
import { PackRunCell } from '@components/pack-pages/PackRunCell'
import { RelativeTime } from '@components/RelativeTime'
import { StatusBadge } from '@components/StatusBadge'
import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Badge, Icon, LoadingPlaceholder, Text, useStyles2 } from '@grafana/ui'
import { formatMetric } from '@helpers/format'
import { matrixSubmissionCounts } from '@helpers/matrix-submission'
import { packStepPercent, stageText } from '@helpers/run-progress'
import { inputSummary, type TestAddress, testName } from '@helpers/test-address'
import { relativeTime } from '@helpers/time'
import { useNow } from '@hooks/useNow'
import { usePackDictionaries } from '@hooks/usePackDictionaries'
import { usePackRows } from '@hooks/usePackRows'
import { useRunTitle } from '@hooks/useRunTitle'
import { useStepWords } from '@hooks/useTestWords'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { rankLeaders } from './dashboard-ranking'
import { Panel, PanelEmpty } from './Panel'

const getStyles = (theme: GrafanaTheme2) => ({
  row: css({
    display: 'grid',
    gridTemplateColumns: '20px minmax(0, 1fr) auto',
    alignItems: 'center',
    gap: theme.spacing(1.5),
    padding: theme.spacing(0.75, 2),
    color: 'inherit',
    textDecoration: 'none',
    '&:hover': { background: theme.colors.action.hover, color: 'inherit' },
  }),
  main: css({ minWidth: 0 }),
  // A run row: status, name, the package's tile, time. Each row is its own
  // grid, so the tile and time columns have set widths and line up down the list.
  runRow: css({
    gridTemplateColumns: `20px minmax(0, 1fr) ${theme.spacing(30)} ${theme.spacing(14)}`,
  }),
  tile: css({ minWidth: 0 }),
  name: css({
    display: 'block',
    fontWeight: theme.typography.fontWeightMedium,
    whiteSpace: 'nowrap',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
  }),
  sub: css({
    color: theme.colors.text.secondary,
    fontSize: theme.typography.bodySmall.fontSize,
    whiteSpace: 'nowrap',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
  }),
  right: css({
    textAlign: 'right',
    fontSize: theme.typography.bodySmall.fontSize,
    color: theme.colors.text.secondary,
    whiteSpace: 'nowrap',
    fontVariantNumeric: 'tabular-nums',
  }),
  mono: css({ fontFamily: theme.typography.fontFamilyMonospace, color: theme.colors.text.primary }),
  progress: css({
    height: 4,
    borderRadius: 2,
    background: theme.colors.background.secondary,
    overflow: 'hidden',
    marginTop: theme.spacing(0.5),
    div: { height: '100%', background: theme.colors.info.main, transition: 'width .4s' },
  }),
  rank: css({
    width: 20,
    textAlign: 'center',
    fontWeight: theme.typography.fontWeightMedium,
    color: theme.colors.text.secondary,
    fontVariantNumeric: 'tabular-nums',
  }),
})

function ViewAll({
  to,
  slug,
  label,
}: {
  to: '/t/$slug/runs' | '/t/$slug/matrices' | '/t/$slug/schedules' | '/t/$slug/rating'
  slug: string
  label: string
}) {
  return (
    <AppLink to={to} params={{ slug }}>
      <Text variant="bodySmall">{label}</Text>
    </AppLink>
  )
}

export function LiveNow({ runs, slug }: { runs: Run[]; slug: string }) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const pack = usePackRows({ slug, surface: 'tile' }, runs, false)
  const runTitle = useRunTitle()
  const stepWord = useStepWords(slug, runs)
  const now = useNow(
    1000,
    runs.some((run) => !!run.summary?.pack_step)
  )
  return (
    <Panel
      title={
        <>
          {t('dashboard.live.title')}{' '}
          {runs.length > 0 && <Badge text={String(runs.length)} color="blue" />}
        </>
      }
      right={<ViewAll to="/t/$slug/runs" slug={slug} label={t('dashboard.live.viewAll')} />}
    >
      {runs.length === 0 ? (
        <PanelEmpty>{t('dashboard.live.empty')}</PanelEmpty>
      ) : (
        runs.map((r) => {
          const step = r.summary?.pack_step ? stageText(r, t, now, stepWord(r)) : undefined
          const pct = step ? packStepPercent(r) : r.summary?.progress_pct
          return (
            <div key={r.id} className={cx(styles.row, styles.runRow)}>
              <StatusBadge status={r.status} iconOnly />
              <div className={styles.main}>
                <AppLink
                  to="/t/$slug/runs/$id"
                  params={{ slug, id: r.id }}
                  plain
                  className={styles.name}
                >
                  {runTitle(r)}
                </AppLink>
                <div className={styles.sub}>{step ?? t(`common.phase.${r.phase}`)}</div>
                {!r.stand_op && r.status !== 'pending' && pct !== undefined && (
                  <div className={styles.progress}>
                    <div style={{ width: `${pct}%` }} />
                  </div>
                )}
              </div>
              <div className={styles.tile}>
                {r.pack && <PackRunCell run={r} rows={pack} slug={slug} />}
              </div>
              <div className={styles.right}>
                <div className={styles.mono}>
                  {!step && !r.stand_op && pct !== undefined ? t('runs.progress', { pct }) : null}
                </div>
                <RelativeTime value={r.started_at ?? r.created_at} />
              </div>
            </div>
          )
        })
      )}
    </Panel>
  )
}

export function RecentRuns({ runs, slug }: { runs: Run[]; slug: string }) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const pack = usePackRows({ slug, surface: 'tile' }, runs, false)
  const runTitle = useRunTitle()
  return (
    <Panel
      title={t('dashboard.recent.title')}
      right={<ViewAll to="/t/$slug/runs" slug={slug} label={t('dashboard.recent.viewAll')} />}
    >
      {runs.length === 0 ? (
        <PanelEmpty>{t('dashboard.recent.empty')}</PanelEmpty>
      ) : (
        runs.map((r) => (
          <div key={r.id} className={cx(styles.row, styles.runRow)}>
            <StatusBadge status={r.status} iconOnly />
            <div className={styles.main}>
              <AppLink
                to="/t/$slug/runs/$id"
                params={{ slug, id: r.id }}
                plain
                className={styles.name}
              >
                {runTitle(r)}
              </AppLink>
              {r.status_reason && <div className={styles.sub}>{r.status_reason}</div>}
            </div>
            <div className={styles.tile}>
              {r.pack && <PackRunCell run={r} rows={pack} slug={slug} />}
            </div>
            <div className={styles.right}>
              <RelativeTime value={r.finished_at ?? r.created_at} />
            </div>
          </div>
        ))
      )}
    </Panel>
  )
}

export function RecentMatrixRuns({
  items,
  slug,
  pending,
  error,
  onRetry,
}: {
  items: readonly MatrixRun[]
  slug: string
  pending: boolean
  error: Error | null
  onRetry: () => void
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  return (
    <Panel
      title={t('dashboard.matrixRuns.title')}
      right={
        <ViewAll to="/t/$slug/matrices" slug={slug} label={t('dashboard.matrixRuns.viewAll')} />
      }
    >
      {error ? (
        <ErrorState error={error} onRetry={onRetry} compact />
      ) : pending ? (
        <LoadingPlaceholder text={t('common.misc.loading')} />
      ) : items.length === 0 ? (
        <PanelEmpty>{t('dashboard.matrixRuns.empty')}</PanelEmpty>
      ) : (
        items.map((matrix) => {
          const { launched, refused } = matrixSubmissionCounts(matrix.cells)
          return (
            <AppLink
              key={matrix.id}
              to="/t/$slug/matrix-runs/$id"
              params={{ slug, id: matrix.id }}
              plain
              className={styles.row}
            >
              <Icon name="layer-group" />
              <div className={styles.main}>
                <div className={styles.name}>{matrix.name}</div>
                <div className={styles.sub}>
                  {t('dashboard.matrixRuns.launched', { launched, total: matrix.cells.length })}
                  {refused > 0 && ` · ${t('dashboard.matrixRuns.refused', { count: refused })}`}
                </div>
              </div>
              <div className={styles.right}>
                <RelativeTime value={matrix.created_at} />
              </div>
            </AppLink>
          )
        })
      )}
    </Panel>
  )
}

export function Upcoming({ items, slug }: { items: Schedule[]; slug: string }) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  return (
    <Panel
      title={t('dashboard.upcoming.title')}
      right={
        <ViewAll to="/t/$slug/schedules" slug={slug} label={t('dashboard.upcoming.viewAll')} />
      }
    >
      {items.length === 0 ? (
        <PanelEmpty>{t('dashboard.upcoming.empty')}</PanelEmpty>
      ) : (
        items.map((s) => (
          <AppLink
            key={s.id}
            to="/t/$slug/schedules/$id"
            params={{ slug, id: s.id }}
            plain
            className={styles.row}
          >
            <StatusBadge status={s.last_run?.status ?? 'pending'} iconOnly />
            <div className={styles.main}>
              <div className={styles.name}>{s.name}</div>
              <div className={styles.sub}>
                {s.target.name ?? s.target.id} · <span className={styles.mono}>{s.cron}</span> ·{' '}
                {s.timezone}
              </div>
            </div>
            <div className={styles.right}>
              {t('dashboard.upcoming.next', { when: relativeTime(s.next_run_at) })}
            </div>
          </AppLink>
        ))
      )}
    </Panel>
  )
}

export function TestLeaders({ slug, test }: { slug: string; test: TestAddress }) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const address = testName(test)
  const ranking = useQuery(ratingQueries.testPreview(slug, { owner: test.owner, name: test.name }))
  const leaders = rankLeaders(ranking.data?.data ?? [])
  const dictionaries = usePackDictionaries(
    slug,
    leaders.map((entry) => entry.test)
  )
  return (
    <Panel
      title={t('dashboard.testLeaders.title', {
        test: dictionaries.get(leaders[0]?.test ?? '')?.get('title') ?? address,
      })}
      right={
        <AppLink to="/t/$slug/rating" params={{ slug }} search={{ test: address }}>
          <Text variant="bodySmall">{t('dashboard.testLeaders.open')}</Text>
        </AppLink>
      }
    >
      {ranking.isPending ? (
        <LoadingPlaceholder text={t('common.misc.loading')} />
      ) : ranking.isError ? (
        <ErrorState error={ranking.error} onRetry={() => void ranking.refetch()} compact />
      ) : leaders.length === 0 ? (
        <PanelEmpty>{t('dashboard.testLeaders.empty')}</PanelEmpty>
      ) : (
        leaders.map((entry) => (
          <AppLink
            key={entry.table_id}
            to="/t/$slug/runs/$id"
            params={{ slug, id: entry.run_id }}
            plain
            className={styles.row}
          >
            <div className={styles.rank}>{entry.rank}</div>
            <div className={styles.main}>
              <div className={styles.name}>
                {dictionaries.get(entry.test)?.get(`ranks.${entry.key}`) ?? entry.key}
              </div>
              <div className={styles.sub}>
                {entry.origin === 'brought' && `${t('results.packRating.brought')} · `}
                {inputSummary(
                  { ...entry.labels, ...entry.compare, ...entry.partition },
                  3,
                  (text) => dictionaries.get(entry.test)?.get(text)
                ) || entry.test}
              </div>
            </div>
            <div className={styles.right}>
              <span className={styles.mono}>{formatMetric(entry.value, entry.unit)}</span>
            </div>
          </AppLink>
        ))
      )}
    </Panel>
  )
}
