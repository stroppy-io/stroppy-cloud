import { publicQueries } from '@api/queries/results'
import type { ExplorerSearch } from '@components/metrics/explorer-search'
import { ContentSkeleton } from '@components/Skeleton'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Tab, TabsBar, Text, useStyles2 } from '@grafana/ui'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ComparisonTable } from './ComparisonTable'
import { MatrixReport } from './MatrixReport'
import {
  PackReportResults,
  PackReportSetup,
  PackReportSummary,
  PackReportTimeline,
} from './PackReport'

import { PublicHeader } from './PublicHeader'
import { ReportExplorer } from './ReportResults'
import { ReportSummary } from './ReportSummary'
import { ReportTimeline } from './ReportTimeline'
import { ShareGone } from './ShareGone'

const getStyles = (theme: GrafanaTheme2) => ({
  root: css({
    minHeight: '100vh',
    background: theme.colors.background.canvas,
    color: theme.colors.text.primary,
    '@media print': { background: 'transparent' },
  }),
  main: css({
    maxWidth: 1100,
    margin: '0 auto',
    padding: theme.spacing(0, 3, 8),
    [theme.breakpoints.down('md')]: { padding: theme.spacing(0, 2, 6) },
  }),
  tabs: css({
    marginTop: theme.spacing(3),
    '@media print': { display: 'none' },
  }),
  // Inactive tabs stay in the page for print: paper gets the whole report.
  inactive: css({ display: 'none', '@media print': { display: 'block' } }),
  footer: css({
    marginTop: theme.spacing(6),
    paddingTop: theme.spacing(2),
    borderTop: `1px solid ${theme.colors.border.weak}`,
    color: theme.colors.text.secondary,
    fontSize: theme.typography.bodySmall.fontSize,
    display: 'flex',
    justifyContent: 'space-between',
    gap: theme.spacing(2),
    flexWrap: 'wrap',
  }),
})

export const reportTabs = ['results', 'setup', 'timeline'] as const
export type ReportTab = (typeof reportTabs)[number]
export type ReportSearch = ExplorerSearch & { tab?: ReportTab }

// Public lab-report: no AppShell, no auth. Works for run, matrix and comparison targets.
// A package run opens on its report page; a run of the old path shows what
// still holds of it: its course and its recorded series.
export function PublicReportPage({
  token,
  search,
  onSearchChange,
}: {
  token: string
  search: ReportSearch
  onSearchChange: (next: Partial<ReportSearch>) => void
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const q = useQuery(publicQueries.share(token))
  const snap = q.data
  const run = snap?.run
  const pack = run?.pack
  const withMetrics = snap !== undefined && snap.scope !== 'overview'
  const tabs: readonly ReportTab[] = pack
    ? pack.page
      ? ['results', 'setup', 'timeline']
      : ['setup', 'timeline']
    : reportTabs.filter((id) => id !== 'results' || withMetrics)
  const tab = search.tab && tabs.includes(search.tab) ? search.tab : tabs[0]
  const panel = (id: ReportTab) => (id === tab ? undefined : styles.inactive)
  return (
    <div className={styles.root}>
      <PublicHeader token={token} snapshot={snap} />
      <main className={styles.main}>
        {q.isPending ? (
          <ContentSkeleton />
        ) : q.isError || !snap ? (
          <ShareGone error={q.error} />
        ) : (
          <>
            {run && pack && (
              <>
                <PackReportSummary run={run} pack={pack} title={snap.title} />
                {!withMetrics && <p>{t('runs.share.preview.overview')}</p>}
                <TabsBar className={styles.tabs}>
                  {tabs.map((id) => (
                    <Tab
                      key={id}
                      label={t(`public.tabs.${id}`)}
                      active={id === tab}
                      onChangeTab={() => onSearchChange({ tab: id === tabs[0] ? undefined : id })}
                    />
                  ))}
                </TabsBar>
                {pack.page && (
                  <div className={panel('results')}>
                    <PackReportResults page={pack.page} texts={pack.texts} tabbed />
                  </div>
                )}
                <div className={panel('setup')}>
                  <PackReportSetup pack={pack} tabbed />
                </div>
                <div className={panel('timeline')}>
                  <PackReportTimeline pack={pack} status={run.status} tabbed />
                </div>
              </>
            )}
            {run && !pack && (
              <>
                <ReportSummary run={run} title={snap.title} />
                <TabsBar className={styles.tabs}>
                  {tabs.map((id) => (
                    <Tab
                      key={id}
                      label={t(`public.tabs.${id}`)}
                      active={id === tab}
                      onChangeTab={() => onSearchChange({ tab: id === tabs[0] ? undefined : id })}
                    />
                  ))}
                </TabsBar>
                <div className={panel('results')}>
                  <ReportExplorer
                    run={run}
                    token={token}
                    index={1}
                    tabbed
                    search={search}
                    onSearchChange={onSearchChange}
                  />
                </div>
                <div className={panel('timeline')}>
                  <ReportTimeline run={run} index={2} tabbed />
                </div>
              </>
            )}
            {snap.matrix_run && <MatrixReport matrix={snap.matrix_run} title={snap.title} />}
            {snap.comparison && (
              <ComparisonTable comparison={snap.comparison} index={1} title={snap.title} />
            )}
            <footer className={styles.footer}>
              <span>{t('public.poweredBy')}</span>
              <Text color="secondary" variant="bodySmall">
                {token}
              </Text>
            </footer>
          </>
        )}
      </main>
    </div>
  )
}
