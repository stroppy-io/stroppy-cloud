import type { Run } from '@api/types'
import { Dash } from '@components/DataTable/cells'
import { useDensity } from '@components/DataTable/prefs'
import { MetricSparkline } from '@components/metrics/MetricSparkline'
import { RelativeTime } from '@components/RelativeTime'
import { css, cx } from '@emotion/css'
import type { GrafanaTheme2, IconName } from '@grafana/data'
import { Icon, Tooltip, useStyles2, useTheme2 } from '@grafana/ui'
import { seriesToFrame } from '@helpers/dataframe'
import { dbLabel, durationSeconds, formatDuration } from '@helpers/format'
import { queueText } from '@helpers/queue'
import { formatTime } from '@helpers/time'
import { topologyText } from '@helpers/topology'
import { useNow } from '@hooks/useNow'
import type { TFunction } from 'i18next'
import { type ReactNode, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { runReadings } from './readings'

// Cells of the runs table (web/docs/tables-guide.md §14). Pure views over a `Run`; the column
// definitions in `RunListPage` only place them.

interface Segment {
  name?: string
  script?: string
  duration?: number
  warmup?: number
  vus?: number
}

// Workload segments from the run snapshot (the list payload carries it).
export function runSegments(r: Run): Segment[] {
  const segs = (r.snapshot?.workload?.segments ?? []) as {
    name?: string
    warmup?: string
    workload?: { script?: string }
    run?: { duration?: string; vus?: number }
  }[]
  return segs.map((s) => ({
    name: s.name,
    script: s.workload?.script,
    duration: durationSeconds(s.run?.duration),
    warmup: durationSeconds(s.warmup),
    vus: s.run?.vus,
  }))
}

export function workloadView(r: Run, t: TFunction) {
  const segs = runSegments(r)
  const scripts = [...new Set(segs.map((s) => s.script).filter(Boolean))] as string[]
  // The server's workload_name is already the full label («tpch/tx +1»); only a local fallback
  // from the snapshot needs the «+N».
  const named = r.summary?.workload_name || r.snapshot?.workload_name
  const first = scripts[0] ?? segs[0]?.name
  const primary =
    named ?? (first ? `${first}${scripts.length > 1 ? ` +${scripts.length - 1}` : ''}` : undefined)
  const vus = Math.max(0, ...segs.map((s) => s.vus ?? 0))
  const secondary = [
    r.summary?.protocol,
    r.summary?.stroppy_version ? `stroppy ${r.summary.stroppy_version}` : undefined,
    segs.length ? t('runs.list.segments', { count: segs.length }) : undefined,
    vus ? t('runs.list.vus', { count: vus }) : undefined,
  ]
    .filter(Boolean)
    .join(' · ')
  const title = segs
    .map(
      (s) =>
        `${s.name ?? '—'}: ${s.script ?? '—'}${s.duration ? `, ${formatDuration(s.duration)}` : ''}${s.vus ? `, ${s.vus} VU` : ''}`
    )
    .join('\n')
  return { primary, secondary, title }
}

export function databaseView(r: Run, t: TFunction) {
  const s = r.summary
  if (!s?.db_kind) return { primary: undefined }
  const primary = dbLabel(s.db_kind, s.db_version)
  const secondary = [
    topologyText(s.topology),
    s.node_count ? t('runs.list.nodes', { count: s.node_count }) : undefined,
  ]
    .filter(Boolean)
    .join(' · ')
  return { primary, secondary, title: secondary ? `${primary}\n${secondary}` : primary }
}

export function providerView(r: Run) {
  const s = r.summary
  const sizes = Object.entries((s?.sizes ?? {}) as Record<string, { size?: string }>)
    .map(([role, v]) => `${role}:${v?.size ?? '?'}`)
    .join(' · ')
  const primary = s?.provider_profile?.name
  return {
    primary,
    secondary: sizes || undefined,
    title: [primary, sizes].filter(Boolean).join('\n') || undefined,
  }
}

const getStyles = (theme: GrafanaTheme2) => ({
  metrics: css({ display: 'flex', flexDirection: 'column', gap: 2, minWidth: 0 }),
  top: css({ display: 'flex', alignItems: 'center', gap: theme.spacing(1), minWidth: 0 }),
  num: css({
    marginLeft: 'auto',
    fontFamily: theme.typography.fontFamilyMonospace,
    fontSize: theme.typography.bodySmall.fontSize,
    fontVariantNumeric: 'tabular-nums',
    whiteSpace: 'nowrap',
  }),
  sub: css({
    color: theme.colors.text.secondary,
    fontSize: theme.typography.bodySmall.fontSize,
    fontFamily: theme.typography.fontFamilyMonospace,
    fontVariantNumeric: 'tabular-nums',
    whiteSpace: 'nowrap',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    textAlign: 'right',
  }),
  err: css({ color: theme.colors.error.text }),
  empty: css({ textAlign: 'right' }),
  time: css({ display: 'flex', flexDirection: 'column', minWidth: 0 }),
  timeSub: css({
    color: theme.colors.text.secondary,
    fontSize: theme.typography.bodySmall.fontSize,
    whiteSpace: 'nowrap',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
  }),
  eta: css({ color: theme.colors.info.text }),
  late: css({ color: theme.colors.warning.text }),
})

const SPARK_W = 72
const SPARK_H = 20

// «Показатели»: throughput sparkline + QPS over p99 · p50 · errors.
export function RunMetricsCell({ run }: { run: Run }) {
  const styles = useStyles2(getStyles)
  const theme = useTheme2()
  const density = useDensity()
  const { t } = useTranslation()
  const series = run.summary?.qps_series
  const frame = useMemo(
    () =>
      series && series.length > 1
        ? seriesToFrame(
            'QPS',
            series.map(({ t, v }) => [t, v]),
            'reqps',
            theme
          )
        : undefined,
    [series, theme]
  )
  const readings = runReadings(run.summary, t)
  const [primary, ...rest] = readings
  if (!primary)
    return (
      <div className={styles.empty}>
        <Dash />
      </div>
    )
  return (
    <div className={styles.metrics} title={readings.map((r) => r.text).join(' · ')}>
      <div className={styles.top}>
        {frame && (
          <MetricSparkline
            frame={frame}
            width={SPARK_W}
            height={SPARK_H}
            label={t('runs.list.qpsTrend')}
            color={theme.colors.primary.main}
          />
        )}
        <span className={cx(styles.num, primary.alarm && styles.err)}>{primary.text}</span>
      </div>
      {density !== 'compact' && rest.length > 0 && (
        <div className={styles.sub}>
          {rest.map((reading, i) => (
            <span key={reading.text} className={reading.alarm ? styles.err : undefined}>
              {i > 0 ? ' · ' : ''}
              {reading.text}
            </span>
          ))}
        </div>
      )}
    </div>
  )
}

// «Время»: start over (running) time left / (finished) finish · duration.
export function RunTimeCell({ run }: { run: Run }) {
  const styles = useStyles2(getStyles)
  const density = useDensity()
  const { t } = useTranslation()
  const running = run.status === 'running' || run.status === 'cancelling'
  const now = useNow(1000, running)
  const start = run.started_at ?? undefined
  if (run.queue)
    return (
      <Tooltip content={queueText(run.queue)}>
        <span className={styles.timeSub}>
          {t('runs.list.queued')} · {t('runs.queue.position', { position: run.queue.position })}
        </span>
      </Tooltip>
    )
  if (run.status === 'pending')
    return <span className={styles.timeSub}>{t('runs.list.queued')}</span>
  // Cancelled (or failed) while still queued: it never got machines.
  if (!start) return <span className={styles.timeSub}>{t('runs.list.notStarted')}</span>

  let sub: ReactNode
  if (running) {
    const eta = (run.summary as { expected_finish_at?: string | null } | undefined)
      ?.expected_finish_at
    const left = eta ? (new Date(eta).getTime() - now) / 1000 : undefined
    const elapsed = (now - new Date(start).getTime()) / 1000
    sub =
      left === undefined ? (
        t('runs.list.elapsed', { time: formatDuration(elapsed) })
      ) : left > 0 ? (
        <span className={styles.eta}>
          {t('runs.list.remaining', { time: formatDuration(left) })}
        </span>
      ) : (
        <span className={styles.late}>
          {t('runs.list.overdue', { time: formatDuration(-left) })}
        </span>
      )
  } else {
    const dur = durationSeconds(run.duration)
    sub = [
      run.finished_at
        ? t('runs.list.finishedAt', { time: formatTime(run.finished_at).slice(0, 5) })
        : undefined,
      dur !== undefined ? formatDuration(dur) : undefined,
    ]
      .filter(Boolean)
      .join(' · ')
  }
  return (
    <div className={styles.time}>
      <RelativeTime value={start} />
      {density !== 'compact' && sub && <span className={cx(styles.timeSub)}>{sub}</span>}
    </div>
  )
}

// Trigger marker before the run name; manual runs (the common case) get none.
export function TriggerMark({ trigger, icon }: { trigger: string; icon: IconName }) {
  const { t } = useTranslation()
  const label = t(`common.trigger.${trigger}`)
  return (
    <Tooltip content={label}>
      <Icon name={icon} aria-label={label} />
    </Tooltip>
  )
}
