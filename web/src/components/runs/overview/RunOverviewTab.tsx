import { packRunQueries } from '@api/queries/pack-runs'
import { runQueries } from '@api/queries/runs'
import type { Run, RunOverview } from '@api/types'
import { AppLink } from '@app/AppLink'
import { ErrorState } from '@app/ErrorState'
import { SectionTitle } from '@app/PageHeader'
import { KeyValueList } from '@components/KeyValueList'
import { RelativeTime } from '@components/RelativeTime'
import { PackRunPage } from '@components/runs/detail/PackRunPage'
import { PackRunTimeline } from '@components/runs/detail/PackRunTimeline'
import type { PackResultsSearch } from '@components/runs/detail/pack-run-view'
import { TopologyMini } from '@components/runs/topology/TopologyView'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Alert, Badge, LoadingPlaceholder, Stack, Text, useStyles2 } from '@grafana/ui'
import { isTerminal } from '@helpers/run-status'
import { useRun } from '@hooks/useRun'
import { useTelemetryRange } from '@hooks/useTelemetryRange'
import { useTenant } from '@hooks/useTenant'
import { useTopic } from '@hooks/useTopic'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ConnectivityPanel } from './ConnectivityPanel'
import { PhaseTimeline } from './PhaseTimeline'
import { RunSidebar } from './RunSidebar'
import { ComponentsTable, MachinesTable } from './StandTables'

const getStyles = (theme: GrafanaTheme2) => ({
  grid: css({
    display: 'grid',
    gridTemplateColumns: 'minmax(0, 1fr) 320px',
    gap: theme.spacing(3),
    alignItems: 'start',
    [theme.breakpoints.down('lg')]: { gridTemplateColumns: 'minmax(0, 1fr)' },
  }),
  main: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(3), minWidth: 0 }),
  section: css({ minWidth: 0, '& > *': { minWidth: 0 } }),
  side: css({
    position: 'sticky',
    top: 48 + 16,
    [theme.breakpoints.down('lg')]: { position: 'static' },
  }),
  panel: css({
    border: `1px solid ${theme.colors.border.weak}`,
    borderRadius: theme.shape.radius.default,
    background: theme.colors.background.primary,
    padding: theme.spacing(2),
  }),
  reasons: css({ margin: theme.spacing(0.5, 0, 0), paddingLeft: theme.spacing(2) }),
  sourceRow: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(1),
    color: theme.colors.text.secondary,
    fontSize: theme.typography.bodySmall.fontSize,
  }),
})

export function RunOverviewTab({
  id,
  search,
  onSearchChange,
}: {
  id: string
  search: PackResultsSearch
  onSearchChange: (next: Partial<PackResultsSearch>) => void
}) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const { slug } = useTenant()
  const runQ = useRun(slug, id)
  const run = runQ.data
  // A package run shows its pages in the window the telemetry tabs share.
  const range = useTelemetryRange(slug, id, search, onSearchChange)
  const terminal = isTerminal(run?.status)
  const ov = useQuery({
    ...runQueries.overview(slug, id),
    refetchInterval: terminal ? false : 10_000,
  })
  useTopic<RunOverview, RunOverview>({
    topic: `run.overview/${id}`,
    queryKey: runQueries.overview(slug, id).queryKey,
    enabled: !!run && !terminal,
    merge: (_prev, payload) => payload,
  })

  if (!run) return null
  if (ov.isPending) return <LoadingPlaceholder text={t('common.misc.loading')} />
  if (ov.isError) return <ErrorState error={ov.error} onRetry={() => void ov.refetch()} compact />
  const o = ov.data

  return (
    <div className={styles.grid}>
      <div className={styles.main}>
        {o.source !== 'live' && !terminal && !run.stand_op && (
          <Alert
            severity={o.source === 'synthetic' ? 'info' : 'warning'}
            title={t(`runs.overview.source.${o.source}Title`)}
          >
            {t(`runs.overview.source.${o.source}`)}
            {o.degraded_reasons?.length ? (
              <ul className={styles.reasons}>
                {o.degraded_reasons.map((r) => (
                  <li key={r}>{r}</li>
                ))}
              </ul>
            ) : null}
          </Alert>
        )}
        {o.source === 'live' && o.degraded_reasons?.length ? (
          <Alert severity="warning" title={t('runs.overview.source.degradedTitle')}>
            <ul className={styles.reasons}>
              {o.degraded_reasons.map((r) => (
                <li key={r}>{r}</li>
              ))}
            </ul>
          </Alert>
        ) : null}
        {o.pending_activity?.activity && !terminal && (
          <Alert severity="info" title={t('runs.overview.pending.title')}>
            <code>{o.pending_activity.activity}</code>
            {o.pending_activity.attempt && o.pending_activity.attempt > 1
              ? ` · ${t('runs.events.attempt', { n: o.pending_activity.attempt })}`
              : ''}
            {o.pending_activity.since ? (
              <>
                {' · '}
                {t('runs.overview.pending.since')}{' '}
                <RelativeTime value={o.pending_activity.since} refresh={5000} />
              </>
            ) : null}
            {o.pending_activity.last_failure && (
              <div>
                <Text color="error" variant="bodySmall">
                  {o.pending_activity.last_failure}
                </Text>
              </div>
            )}
          </Alert>
        )}
        {run.pack && (
          <PackRunPage
            slug={slug}
            id={id}
            surface="overview"
            selection={search.pageTabs}
            onSelect={(next) => onSearchChange({ pageTabs: next })}
            range={range}
            height={280}
            timeline="below"
            onStepWindow={(window) => onSearchChange(window)}
          />
        )}
        {run.stand_op && <StandOpSummary run={run} op={run.stand_op} slug={slug} />}
        {run.stand_op && !run.pack && <StandOpTimeline slug={slug} id={id} terminal={terminal} />}
        {o.connectivity && <ConnectivityPanel runId={run.id} check={o.connectivity} />}
        {o.phases.some((phase) => phase.steps?.some((step) => (step.attempt ?? 0) > 1)) && (
          <section className={styles.panel}>
            <Stack direction="column" gap={2}>
              <SectionTitle
                right={
                  <span className={styles.sourceRow}>
                    <Badge
                      text={t(`common.status.${o.source}`)}
                      color={
                        o.source === 'live'
                          ? 'green'
                          : o.source === 'persisted'
                            ? 'darkgrey'
                            : 'orange'
                      }
                      icon={o.source === 'live' ? 'sync' : undefined}
                    />
                    <span>
                      {t('runs.overview.observed')}{' '}
                      <RelativeTime value={o.observed_at} refresh={5000} />
                    </span>
                  </span>
                }
              >
                {t('runs.overview.phases')}
              </SectionTitle>
              <PhaseTimeline phases={o.phases} slug={slug} id={id} terminal={terminal} />
            </Stack>
          </section>
        )}
        {(!run.stand_op || o.machines.length > 0) && (
          <section>
            <Stack direction="column" gap={1}>
              <SectionTitle
                right={
                  <AppLink to="/t/$slug/runs/$id/topology" params={{ slug, id: run.id }}>
                    {t('runs.tabs.topology')}
                  </AppLink>
                }
              >
                {t('runs.topology.title')}
              </SectionTitle>
              <TopologyMini id={run.id} height={280} />
            </Stack>
          </section>
        )}
        {o.components.length > 0 && (
          <Stack direction="column" gap={1}>
            <SectionTitle
              right={
                <Text color="secondary" variant="bodySmall">
                  {t('runs.overview.components.count', { count: o.components.length })}
                </Text>
              }
            >
              {t('runs.overview.components.title')}
            </SectionTitle>
            <div className={styles.section}>
              <ComponentsTable components={o.components} />
            </div>
          </Stack>
        )}
        {(!run.stand_op || o.machines.length > 0) && (
          <Stack direction="column" gap={1}>
            <SectionTitle
              right={
                <Text color="secondary" variant="bodySmall">
                  {t('runs.overview.machines.online', {
                    online: o.machines.filter((m) => m.presence === 'online').length,
                    total: o.machines.length,
                  })}
                </Text>
              }
            >
              {t('runs.overview.machines.title')}
            </SectionTitle>
            <div className={styles.section}>
              <MachinesTable machines={o.machines} />
            </div>
          </Stack>
        )}
      </div>
      <aside className={styles.side}>
        <RunSidebar
          run={run}
          pageTabs={search.pageTabs}
          onSelect={(next) => onSearchChange({ pageTabs: next })}
        />
      </aside>
    </div>
  )
}

// A stand operation's own record: why it failed and the platform phases it
// went through, when it has either; an enrollment that went well has none.
function StandOpTimeline({ slug, id, terminal }: { slug: string; id: string; terminal: boolean }) {
  const styles = useStyles2(getStyles)
  const timeline = useQuery({
    ...packRunQueries.timeline(slug, id, terminal),
    refetchInterval: terminal ? false : 10_000,
  })
  const data = timeline.data
  if (data && !data.failure && !data.refusal && !data.phases.length && !data.alerts?.length)
    return null
  return (
    <section className={styles.panel}>
      <PackRunTimeline slug={slug} id={id} terminal={terminal} phases steps={false} />
    </section>
  )
}

// What a stand operation works on: the stand and the machines it takes, and
// once it went well, what came of it.
function StandOpSummary({
  run,
  op,
  slug,
}: {
  run: Run
  op: NonNullable<Run['stand_op']>
  slug: string
}) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  return (
    <section className={styles.panel}>
      <Stack direction="column" gap={1}>
        <KeyValueList
          title={t(`stands.opKind.${op.kind}`)}
          items={[
            {
              label: t('stands.op.stand'),
              value: (
                <AppLink to="/t/$slug/stands" params={{ slug }} search={{ q: op.stand }}>
                  {op.stand}
                </AppLink>
              ),
            },
            ...(op.machines?.length
              ? [{ label: t('stands.op.machines'), value: op.machines.join(', ') }]
              : []),
          ]}
        />
        {run.status === 'completed' && (
          <Text color="success">{t(`stands.op.done.${op.kind}`)}</Text>
        )}
      </Stack>
    </section>
  )
}
