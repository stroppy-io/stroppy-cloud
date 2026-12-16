import { packRunQueries } from '@api/queries/pack-runs'
import { runQueries, type TraceQuery } from '@api/queries/runs'
import type { TraceSpan } from '@api/types'
import { AppLink } from '@app/AppLink'
import { ErrorState } from '@app/ErrorState'
import { KeyValueList, type KV } from '@components/KeyValueList'
import { TelemetryLayout } from '@components/runs/detail/TelemetryLayout'
import { TelemetryToolbar } from '@components/runs/detail/TelemetryToolbar'
import { telemetrySearchSchema } from '@components/runs/detail/telemetry-search'
import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import {
  Badge,
  Button,
  EmptyState,
  Input,
  LoadingPlaceholder,
  PanelChrome,
  Select,
  Text,
  Tooltip,
  useStyles2,
  useTheme2,
} from '@grafana/ui'
import { isTerminal, runStatusMeta, type StatusTone } from '@helpers/run-status'
import { packStepWindow } from '@helpers/step-window'
import { formatTime } from '@helpers/time'
import { useTelemetryRange } from '@hooks/useTelemetryRange'
import { useTenant } from '@hooks/useTenant'
import { useQuery } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import {
  buildTraces,
  filterTraces,
  firstFailure,
  formatMs,
  fraction,
  type PhaseBand,
  phaseBands,
  type SpanRow,
  spanSearch,
  stepBands,
  TRACE_STATUSES,
  type TraceModel,
} from './trace-model'

const str = () => z.string().optional().catch(undefined)
export const runTraceSearchSchema = telemetrySearchSchema.extend({
  service: str(),
  q: str(),
  role: str(),
  agent: str(),
  step: str(),
  status: z.enum(TRACE_STATUSES).optional().catch(undefined),
})
export type RunTraceSearch = z.infer<typeof runTraceSearchSchema>

const TRACE_LIMIT = 100
const LIVE_POLL_MS = 15_000
// The fractions of the window the time axis is labelled at; a narrow
// track has room for its ends only.
const AXIS_TICKS = [0, 0.25, 0.5, 0.75, 1]
const AXIS_TICKS_NARROW = [0, 1]
// Theme spacing units of indentation per tree level.
const INDENT = 0.75

// The layout of Grafana's trace view. A label column, the span track and the
// duration share one grid, so the axis ticks, the phase strip and every span
// row line up.
const getStyles = (theme: GrafanaTheme2) => ({
  list: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(2) }),
  columns: css({
    display: 'grid',
    gridTemplateColumns: 'minmax(200px, 30%) minmax(0, 1fr) minmax(72px, auto)',
    columnGap: theme.spacing(1),
    [theme.breakpoints.down('md')]: {
      gridTemplateColumns: 'minmax(140px, 40%) minmax(0, 1fr) auto',
    },
  }),
  line: css({ gridColumn: '1 / -1', display: 'grid', gridTemplateColumns: 'subgrid' }),
  label: css({
    minWidth: 0,
    padding: theme.spacing(0.5, 1),
    color: theme.colors.text.secondary,
    fontSize: theme.typography.bodySmall.fontSize,
  }),
  axisLabel: css({ textAlign: 'right' }),
  axis: css({
    position: 'relative',
    height: theme.spacing(3),
    color: theme.colors.text.secondary,
    fontSize: theme.typography.bodySmall.fontSize,
    fontVariantNumeric: 'tabular-nums',
    whiteSpace: 'nowrap',
  }),
  tick: css({ position: 'absolute', top: 0, transform: 'translateX(-50%)' }),
  tickStart: css({ transform: 'none' }),
  tickEnd: css({ transform: 'translateX(-100%)' }),
  phases: css({
    paddingBottom: theme.spacing(0.5),
    marginBottom: theme.spacing(0.5),
    borderBottom: `1px solid ${theme.colors.border.weak}`,
  }),
  phaseTrack: css({
    position: 'relative',
    height: theme.spacing(1.5),
    marginBlock: theme.spacing(0.5),
    borderRadius: theme.shape.radius.pill,
    overflow: 'hidden',
    background: theme.colors.background.secondary,
  }),
  phase: css({ position: 'absolute', top: 0, bottom: 0 }),
  row: css({
    width: '100%',
    margin: 0,
    padding: 0,
    border: 0,
    borderBottom: `1px solid ${theme.colors.border.weak}`,
    borderRadius: 0,
    background: 'transparent',
    color: 'inherit',
    font: 'inherit',
    textAlign: 'left',
    cursor: 'pointer',
    '&:hover': { background: theme.colors.action.hover },
    '&:focus-visible': {
      outline: `2px solid ${theme.colors.primary.border}`,
      outlineOffset: -2,
    },
  }),
  rowOpen: css({ background: theme.colors.action.selected }),
  service: css({
    display: 'block',
    fontFamily: theme.typography.fontFamilyMonospace,
    color: theme.colors.text.link,
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    whiteSpace: 'nowrap',
  }),
  operation: css({
    display: 'block',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    whiteSpace: 'nowrap',
  }),
  track: css({
    position: 'relative',
    alignSelf: 'center',
    height: theme.spacing(2),
    backgroundImage: `linear-gradient(to right, ${theme.colors.border.weak} 1px, transparent 1px)`,
  }),
  bar: css({
    position: 'absolute',
    top: 0,
    bottom: 0,
    minWidth: theme.spacing(0.5),
    borderRadius: theme.shape.radius.pill,
  }),
  duration: css({ textAlign: 'right', whiteSpace: 'nowrap', fontVariantNumeric: 'tabular-nums' }),
  detail: css({
    gridColumn: '1 / -1',
    display: 'grid',
    gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))',
    gap: theme.spacing(2),
    padding: theme.spacing(2),
    background: theme.colors.background.canvas,
    borderBottom: `1px solid ${theme.colors.border.weak}`,
  }),
  detailActions: css({ gridColumn: '1 / -1', display: 'flex', gap: theme.spacing(2) }),
  title: css({
    fontFamily: theme.typography.fontFamilyMonospace,
    fontWeight: theme.typography.fontWeightMedium,
  }),
  titleOperation: css({
    fontFamily: theme.typography.fontFamilyMonospace,
    fontWeight: theme.typography.fontWeightRegular,
    color: theme.colors.text.secondary,
  }),
  badges: css({
    display: 'flex',
    gap: theme.spacing(0.5),
    alignItems: 'center',
    flexWrap: 'wrap',
  }),
  stats: css({
    display: 'flex',
    gap: theme.spacing(2),
    alignItems: 'baseline',
    whiteSpace: 'nowrap',
    fontVariantNumeric: 'tabular-nums',
  }),
  statLabel: css({ color: theme.colors.text.secondary, marginRight: theme.spacing(0.5) }),
})

export function RunTraceTab({
  id,
  search,
  onSearchChange,
}: {
  id: string
  search: RunTraceSearch
  onSearchChange: (next: Partial<RunTraceSearch>) => void
}) {
  const { slug } = useTenant()
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const range = useTelemetryRange(slug, id, search, onSearchChange)
  const query: TraceQuery = {
    start: range.start,
    end: range.end,
    service: search.service || undefined,
    limit: TRACE_LIMIT,
  }
  const trace = useQuery({
    ...runQueries.trace(slug, id, query),
    refetchInterval: range.isLive ? LIVE_POLL_MS : false,
  })
  const overview = useQuery({ ...runQueries.overview(slug, id), enabled: !!range.run })
  const services = useMemo(
    () => [...new Set((trace.data?.traces ?? []).flatMap((tr) => tr.services))].sort(),
    [trace.data]
  )
  const terminal = isTerminal(range.run?.status)
  const timeline = useQuery({
    ...packRunQueries.timeline(slug, id, terminal),
    enabled: !!range.run?.pack,
    refetchInterval: range.isLive ? LIVE_POLL_MS : false,
  })
  const steps = timeline.data?.steps
  const traceModels = useMemo(() => (trace.data ? buildTraces(trace.data) : []), [trace.data])
  const options = useMemo(() => {
    const roles = new Set<string>()
    const agents = new Set<string>()
    for (const { rows } of traceModels) {
      for (const { span } of rows) {
        const role = span.attributes['graphene.role']
        const agent = span.attributes['graphene.agent']
        if (role) roles.add(role)
        if (agent) agents.add(agent)
      }
    }
    return { roles: [...roles].sort(), agents: [...agents].sort() }
  }, [traceModels])
  const models = useMemo(() => {
    const stepWindows =
      search.step && steps
        ? steps.flatMap((step) => {
            if (step.key !== search.step) return []
            const window = packStepWindow(step, terminal)
            return window
              ? [
                  {
                    from: Number(window.from),
                    to: window.to === 'now' ? Infinity : Number(window.to),
                  },
                ]
              : []
          })
        : undefined
    return filterTraces(traceModels, {
      text: search.q,
      status: search.status,
      role: search.role,
      agent: search.agent,
      stepWindows,
    })
  }, [
    traceModels,
    search.q,
    search.status,
    search.role,
    search.agent,
    search.step,
    steps,
    terminal,
  ])
  const windowMs = useMemo(
    () =>
      trace.data
        ? [Date.parse(trace.data.window.start), Date.parse(trace.data.window.end)]
        : [0, 0],
    [trace.data]
  )
  const bands = useMemo(
    () => phaseBands(overview.data?.phases ?? [], windowMs[0], windowMs[1]),
    [overview.data, windowMs]
  )
  const failedStep = timeline.data?.failure?.step
  const observedSteps = useMemo(
    () => stepBands(steps ?? [], windowMs[0], windowMs[1], terminal, failedStep),
    [steps, windowMs, terminal, failedStep]
  )
  const [open, setOpen] = useState<ReadonlySet<string>>(() => new Set())
  const toggle = (key: string) =>
    setOpen((prev) => {
      const next = new Set(prev)
      if (next.has(key)) next.delete(key)
      else next.add(key)
      return next
    })

  const toolbar = (
    <TelemetryToolbar
      range={range}
      isLoading={trace.isFetching}
      onRefresh={() => void trace.refetch()}
    >
      <Select
        aria-label={t('runs.trace.service')}
        width={18}
        options={[
          { label: t('runs.trace.allServices'), value: '' },
          ...services.map((s) => ({ label: s, value: s })),
        ]}
        value={search.service ?? ''}
        onChange={(o) => onSearchChange({ service: o.value === '' ? undefined : o.value })}
      />
      <Select
        aria-label={t('runs.trace.spanStatus')}
        width={18}
        options={[
          { label: t('runs.trace.allStatuses'), value: '' },
          ...TRACE_STATUSES.map((value) => ({ label: t(`runs.trace.status.${value}`), value })),
        ]}
        value={search.status ?? ''}
        onChange={(o) =>
          onSearchChange({ status: TRACE_STATUSES.find((value) => value === o.value) })
        }
      />
      <TraceFacet
        label={t('runs.trace.role')}
        all={t('runs.trace.allRoles')}
        values={options.roles}
        value={search.role}
        onChange={(role) => onSearchChange({ role })}
      />
      <TraceFacet
        label={t('runs.trace.agent')}
        all={t('runs.trace.allAgents')}
        values={options.agents}
        value={search.agent}
        onChange={(agent) => onSearchChange({ agent })}
      />
      {range.run?.pack && (
        <TraceFacet
          label={t('runs.trace.step')}
          all={t('runs.trace.allSteps')}
          values={[...new Set(steps?.map((step) => step.key))]}
          value={search.step}
          onChange={(step) => onSearchChange({ step })}
        />
      )}
      <Input
        aria-label={t('runs.trace.search')}
        placeholder={t('runs.trace.search')}
        value={search.q ?? ''}
        onChange={(e) => onSearchChange({ q: e.currentTarget.value || undefined })}
      />
    </TelemetryToolbar>
  )

  return (
    <TelemetryLayout toolbar={toolbar}>
      {trace.error ? (
        <ErrorState error={trace.error} onRetry={() => void trace.refetch()} />
      ) : search.step && timeline.error ? (
        <ErrorState error={timeline.error} onRetry={() => void timeline.refetch()} />
      ) : trace.isPending || (search.step && range.run?.pack && timeline.isPending) ? (
        <LoadingPlaceholder text={t('common.misc.loading')} />
      ) : (
        <div className={styles.list}>
          {trace.data?.truncated && (
            <Text color="secondary">{t('runs.trace.truncated', { limit: TRACE_LIMIT })}</Text>
          )}
          {trace.data && models.length === 0 && (
            <EmptyState
              variant="not-found"
              message={t(
                search.q ||
                  search.status ||
                  search.role ||
                  search.agent ||
                  search.step ||
                  search.service
                  ? 'runs.trace.noMatches'
                  : 'runs.trace.empty'
              )}
            />
          )}
          {models.map((model) => (
            <TraceView
              key={model.traceId}
              slug={slug}
              id={id}
              model={model}
              bands={bands}
              steps={observedSteps}
              windowMs={windowMs}
              isOpen={(spanId) => open.has(`${model.traceId}/${spanId}`)}
              onToggle={(spanId) => toggle(`${model.traceId}/${spanId}`)}
            />
          ))}
        </div>
      )}
    </TelemetryLayout>
  )
}

function TraceFacet({
  label,
  all,
  values,
  value,
  onChange,
}: {
  label: string
  all: string
  values: string[]
  value?: string
  onChange: (value?: string) => void
}) {
  if (values.length === 0 && !value) return null
  const choices = value && !values.includes(value) ? [value, ...values] : values
  return (
    <Select
      aria-label={label}
      width={18}
      options={[{ label: all, value: '' }, ...choices.map((key) => ({ label: key, value: key }))]}
      value={value ?? ''}
      onChange={(option) => onChange(option.value || undefined)}
    />
  )
}

// useNarrow tells whether the viewport is below the theme's medium breakpoint.
function useNarrow(breakpoint: number): boolean {
  const query = `(max-width: ${breakpoint}px)`
  const [narrow, setNarrow] = useState(() => window.matchMedia(query).matches)

  useEffect(() => {
    const media = window.matchMedia(query)
    const onChange = () => setNarrow(media.matches)
    media.addEventListener('change', onChange)

    return () => media.removeEventListener('change', onChange)
  }, [query])

  return narrow
}

function Stat({ label, value, failed }: { label: string; value: string; failed?: boolean }) {
  const styles = useStyles2(getStyles)
  return (
    <span>
      <span className={styles.statLabel}>{label}</span>
      <Text variant="bodySmall" weight="medium" color={failed ? 'error' : 'primary'}>
        {value}
      </Text>
    </span>
  )
}

// One trace: the panel header names its root span, the grid under it places
// the run's phases, the axis and every span on the window's time.
function TraceView({
  slug,
  id,
  model,
  bands,
  steps,
  windowMs,
  isOpen,
  onToggle,
}: {
  slug: string
  id: string
  model: TraceModel
  bands: PhaseBand[]
  steps: PhaseBand[]
  windowMs: number[]
  isOpen: (spanId: string) => boolean
  onToggle: (spanId: string) => void
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const theme = useTheme2()
  const [startMs, endMs] = windowMs
  const root = model.rows[0]?.span
  const narrow = useNarrow(theme.breakpoints.values.md - 1)
  const ticks = narrow ? AXIS_TICKS_NARROW : AXIS_TICKS
  const failure = firstFailure(model.rows.map((row) => row.span))
  const errors = model.rows.filter((row) => row.span.failed).length
  const stats = (
    <div className={styles.stats}>
      <Stat label={t('runs.trace.stats.duration')} value={formatMs(model.durationMs)} />
      <Stat label={t('runs.trace.stats.spans')} value={String(model.rows.length)} />
      <Stat label={t('runs.trace.stats.errors')} value={String(errors)} failed={errors > 0} />
    </div>
  )
  return (
    <PanelChrome
      data-testid="run-trace"
      title={
        root && (
          <>
            <span className={styles.title}>{root.service}</span>
            <span className={styles.titleOperation}> › {root.operation}</span>
          </>
        )
      }
      // A narrow header gives its width to the root span's name.
      actions={narrow ? undefined : stats}
    >
      <div className={styles.badges}>
        {model.services.map((service) => (
          <Badge key={service} color="blue" text={service} />
        ))}
        <Text variant="bodySmall" color="secondary">
          {formatTime(new Date(model.startMs).toISOString())}
        </Text>
        {narrow && stats}
        {failure && (
          <Button
            size="sm"
            variant="secondary"
            onClick={() => {
              if (!isOpen(failure.span_id)) onToggle(failure.span_id)
              const button = document.getElementById(`span-${failure.trace_id}-${failure.span_id}`)
              button?.focus({ preventScroll: true })
              button?.scrollIntoView({ block: 'center' })
            }}
          >
            {t('runs.trace.firstFailure')}
          </Button>
        )}
      </div>
      <div className={styles.columns}>
        <div className={cx(styles.line, styles.phases)}>
          <span className={cx(styles.label, styles.axisLabel)}>{t('runs.trace.phases')}</span>
          <PhaseStrip bands={bands} />
          <span />
        </div>
        {steps.length > 0 && (
          <div className={cx(styles.line, styles.phases)}>
            <span className={cx(styles.label, styles.axisLabel)}>{t('runs.trace.steps')}</span>
            <PhaseStrip bands={steps} />
            <span />
          </div>
        )}
        <div className={styles.line}>
          <span className={styles.label} />
          <div className={styles.axis}>
            {ticks.map((at, index) => (
              <span
                key={at}
                className={cx(
                  styles.tick,
                  index === 0 && styles.tickStart,
                  index === ticks.length - 1 && styles.tickEnd
                )}
                style={{ left: `${at * 100}%` }}
              >
                {formatTime(new Date(startMs + at * (endMs - startMs)).toISOString())}
              </span>
            ))}
          </div>
          <span />
        </div>
        {model.rows.map((row) => (
          <SpanRowView
            key={row.span.span_id}
            row={row}
            slug={slug}
            id={id}
            startMs={startMs}
            endMs={endMs}
            open={isOpen(row.span.span_id)}
            onToggle={onToggle}
            grid={ticks.length - 1}
          />
        ))}
      </div>
    </PanelChrome>
  )
}

// The run's phases over the window every trace of the list is drawn in.
function PhaseStrip({ bands }: { bands: PhaseBand[] }) {
  const { t } = useTranslation()
  const theme = useTheme2()
  const styles = useStyles2(getStyles)
  return (
    <div className={styles.phaseTrack}>
      {bands.map((band) => {
        if (band.from === null) return null
        const to = band.to ?? 1
        const meta = runStatusMeta(band.status)
        const at = formatTime(new Date(band.fromMs ?? 0).toISOString())
        const label = `${band.id} · ${t(`common.status.${band.status}`, { defaultValue: band.status })} · ${at}`
        return (
          <Tooltip key={`${band.id}/${band.fromMs}`} content={label}>
            <span
              className={styles.phase}
              role="img"
              aria-label={label}
              style={{
                left: `${band.from * 100}%`,
                width: `${Math.max((to - band.from) * 100, 0.5)}%`,
                background: toneColor(theme, meta.tone),
              }}
            />
          </Tooltip>
        )
      })}
    </div>
  )
}

function SpanRowView({
  row,
  slug,
  id,
  startMs,
  endMs,
  open,
  onToggle,
  grid,
}: {
  // The number of equal parts the track is divided into by its gridlines.
  grid: number
  row: SpanRow
  slug: string
  id: string
  startMs: number
  endMs: number
  open: boolean
  onToggle: (spanId: string) => void
}) {
  const theme = useTheme2()
  const styles = useStyles2(getStyles)
  const span = row.span
  const left = fraction(Date.parse(span.start), startMs, endMs)
  const width = Math.max(span.duration_ms / Math.max(endMs - startMs, 1), 0.002)
  return (
    <>
      <button
        type="button"
        id={`span-${span.trace_id}-${span.span_id}`}
        aria-expanded={open}
        className={cx(styles.line, styles.row, open && styles.rowOpen)}
        onClick={() => onToggle(span.span_id)}
      >
        <div
          className={styles.label}
          style={{ paddingLeft: theme.spacing(row.depth * INDENT + 1) }}
        >
          <span className={styles.service}>{span.service}</span>
          <span className={styles.operation}>{span.operation}</span>
        </div>
        <div className={styles.track} style={{ backgroundSize: `${100 / grid}% 100%` }}>
          <span
            className={styles.bar}
            style={{
              left: `${left * 100}%`,
              width: `${width * 100}%`,
              background: span.failed
                ? theme.colors.error.main
                : theme.visualization.getColorByName('green'),
            }}
          />
        </div>
        <span className={cx(styles.label, styles.duration)}>{formatMs(span.duration_ms)}</span>
      </button>
      {open && <SpanDetail span={span} slug={slug} id={id} />}
    </>
  )
}

// The selected span under its row: what the span is, its allowlisted
// attributes and events, and the way to its logs and metrics.
function SpanDetail({ span, slug, id }: { span: TraceSpan; slug: string; id: string }) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const search = spanSearch(span)
  const none = t('common.misc.no')
  const facts: KV[] = [
    { label: t('runs.trace.details.span'), value: span.span_id },
    { label: t('runs.trace.details.parent'), value: span.parent_id || none },
    { label: t('runs.trace.details.started'), value: formatTime(span.start) },
  ]
  const source = span.source_position
  if (source) {
    facts.push({
      label: t('runs.trace.details.source'),
      value: `${source.file}:${source.line}:${source.column}`,
    })
  }
  const attributes: KV[] = Object.entries(span.attributes).map(([key, value]) => ({
    label: key,
    value,
  }))
  const events: KV[] = span.events.map((event) => ({
    label: event.name,
    value: [formatTime(event.at)]
      .concat(Object.entries(event.attributes).map(([key, value]) => `${key}=${value}`))
      .join(' · '),
  }))
  return (
    <div className={cx(styles.line, styles.detail)}>
      <KeyValueList title={t('runs.trace.details.title')} items={facts} />
      <KeyValueList
        title={t('runs.trace.attributes')}
        items={attributes.length ? attributes : [{ label: none, value: '' }]}
      />
      <KeyValueList
        title={t('runs.trace.events')}
        items={events.length ? events : [{ label: none, value: '' }]}
      />
      <div className={styles.detailActions}>
        <AppLink to="/t/$slug/runs/$id/logs" params={{ slug, id }} search={search}>
          {t('runs.trace.logs')}
        </AppLink>
        <AppLink to="/t/$slug/runs/$id/metrics" params={{ slug, id }} search={search}>
          {t('runs.trace.metrics')}
        </AppLink>
      </div>
    </div>
  )
}

const toneColor = (theme: GrafanaTheme2, tone: StatusTone): string => {
  switch (tone) {
    case 'success':
      return theme.colors.success.main
    case 'error':
      return theme.colors.error.main
    case 'warning':
      return theme.colors.warning.main
    case 'info':
      return theme.colors.info.main
    case 'secondary':
      return theme.colors.secondary.main
  }
}
