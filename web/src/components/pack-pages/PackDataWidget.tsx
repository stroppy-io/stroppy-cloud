import type { Schemas } from '@api/types'
import { AppLink } from '@app/AppLink'
import { CodeBlock } from '@components/CodeBlock'
import { KeyValueList } from '@components/KeyValueList'
import { MetricSparkline } from '@components/metrics/MetricSparkline'
import { StatValue } from '@components/metrics/StatValue'
import { statValue } from '@components/metrics/stat-value'
import { css } from '@emotion/css'
import {
  type DataFrame,
  formattedValueToString,
  type GrafanaTheme2,
  type TimeRange,
} from '@grafana/data'
import { Badge, Stack, Text, useStyles2, useTheme2 } from '@grafana/ui'
import { useMeasure } from '@hooks/useMeasure'
import { type ReactNode, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { inputRows, requiresRun } from './card'
import type { PackCompare } from './compare-model'
import { codeContent, formatPackText, keyValues, type PackLocals } from './content'
import { FrameChart } from './FrameChart'
import { configureFrames } from './field-config'
import { PackBars } from './PackBars'
import { PackCompareChecks, PackCompareStat } from './PackCompareTables'
import { PackGauges } from './PackGauges'
import { PackHeatmap } from './PackHeatmap'
import { PackHistogram } from './PackHistogram'
import { PackPercentiles } from './PackPercentiles'
import { PackStateTimeline } from './PackStateTimeline'
import { PackTable } from './PackTable'
import { checkStatus } from './rendered-page'
import { type PackRunLinks, packRunLink } from './run-links'
import { numericSeries, type PageFrames, widgetFrames } from './widget-frames'

export function PackDataWidget({
  widget,
  locals,
  description,
  run,
  texts,
  batch,
  range,
  height,
  checks,
  steps,
  compact,
  compare,
  path,
}: {
  widget: Schemas['PackWidget']
  locals?: PackLocals
  description?: string
  run?: PackRunLinks
  texts: ReadonlyMap<string, string>
  batch: PageFrames
  range?: TimeRange
  height: number
  checks?: readonly Schemas['PackCheckOutcome'][]
  steps?: ReactNode
  // compact: a cell of the run table, where a series is a line, not a panel.
  compact?: boolean
  // compare: the page is read over a set of runs; `path` is where the widget
  // stands, which tells the checks of each run apart.
  compare?: PackCompare
  path?: string
}) {
  const { t } = useTranslation()
  const theme = useTheme2()
  const frames = useMemo(
    () => configureFrames(widgetFrames(widget, batch), widget.field, theme),
    [widget, batch, theme]
  )
  const series = useMemo(
    () =>
      frames && ['stat', 'chart', 'sparkline'].includes(widget.kind)
        ? numericSeries(frames, texts)
        : [],
    [widget.kind, frames, texts]
  )
  const timelines = useMemo(
    () => series.flatMap((s) => (s.timeline?.length ? [s.timeline] : [])),
    [series]
  )
  const empty = (
    <Text color="secondary" variant="bodySmall">
      {t('runs.metrics.noData')}
    </Text>
  )
  if (!range && !run && requiresRun(widget))
    return (
      <Text color="secondary" variant="bodySmall">
        {t('packs.pages.runData')}
      </Text>
    )
  if (!frames)
    return (
      <Text color="error" variant="bodySmall">
        {t('packs.pages.badField')}
      </Text>
    )
  switch (widget.kind) {
    case 'card':
    case 'inputs':
    case 'input': {
      const keys = widget.kind === 'input' ? (widget.key ? [widget.key] : []) : widget.params?.keys
      const rows = inputRows(
        locals?.input ?? new Map(),
        texts,
        Array.isArray(keys)
          ? keys.filter((key): key is string => typeof key === 'string')
          : undefined
      )
      return (
        <Stack direction="column" gap={1}>
          {widget.kind === 'card' && description && <Text element="p">{description}</Text>}
          {rows.length > 0 && <KeyValueList items={rows} />}
        </Stack>
      )
    }
    case 'logs':
    case 'file_link': {
      const file = widget.params?.file
      const label =
        widget.kind === 'logs'
          ? t('runs.tabs.logs')
          : typeof file === 'string'
            ? (texts.get(`files.${file}`) ?? file)
            : t('runs.tabs.artifacts')
      const link = range && packRunLink(widget, run, range)
      return link ? (
        <AppLink {...link}>{label}</AppLink>
      ) : (
        <Text color="secondary">
          {label} · {t(run ? 'packs.pages.fileUnavailable' : 'packs.pages.runOnly')}
        </Text>
      )
    }
    case 'fmt':
    case 'text': {
      const key = `texts.${widget.key}`
      const text = texts.get(key)
      return text === undefined ? (
        <Text color="error" variant="bodySmall">
          {t('packs.pages.missingText', { key })}
        </Text>
      ) : (
        <p style={{ margin: 0, overflowWrap: 'anywhere' }}>
          {widget.kind === 'fmt' ? formatPackText(text, widget, locals ?? {}, batch, theme) : text}
        </p>
      )
    }
    case 'code': {
      const content = codeContent(widget, frames)
      return content === undefined ? empty : <CodeBlock>{content}</CodeBlock>
    }
    case 'kv':
      return <KeyValueList items={keyValues(widget, batch, texts, theme)} />
    case 'checks':
      if (compare && path) return <PackCompareChecks compare={compare} path={path} />

      return checks?.length ? (
        <KeyValueList
          items={checks.map(({ label, ok }, i) => ({
            label: label || t('packs.pages.checkNumber', { n: i + 1 }),
            value: (
              <Badge
                color={ok === undefined ? 'blue' : ok ? 'green' : 'red'}
                text={t(`packs.pages.checkStatus.${checkStatus(ok)}`)}
              />
            ),
          }))}
        />
      ) : (
        empty
      )
    case 'steps':
      return steps ?? empty
    case 'bar':
      return <PackBars frames={frames} height={height} />
    case 'bargauge':
      return <PackGauges frames={frames} height={height} />
    case 'table':
      return frames.length ? (
        <Stack direction="column" gap={1}>
          {frames.map((frame, i) => (
            <PackTable
              key={i}
              widget={widget}
              frame={frame}
              label={frame.name ?? t('common.table.view')}
              height={height}
            />
          ))}
        </Stack>
      ) : (
        empty
      )
    case 'state_timeline':
      return range ? <PackStateTimeline frames={frames} range={range} height={height} /> : empty
    case 'heatmap':
      return range ? <PackHeatmap frames={frames} range={range} height={height} /> : empty
    case 'histogram':
      return <PackHistogram frames={frames} height={height} />
    case 'percentiles':
      return range ? <PackPercentiles frames={frames} range={range} height={height} /> : empty
    case 'chart':
      return range && timelines.length ? (
        <FrameChart frames={timelines} height={height} range={range} />
      ) : (
        empty
      )
    case 'stat':
      // Over a set of runs a stat is a value per run with its difference
      // from the baseline's.
      if (compare) return <PackCompareStat widget={widget} compare={compare} texts={texts} />
      if (compact) return <PackCompactStat series={series} />
      return <PackSeries kind="stat" series={series} height={height} />
    case 'sparkline':
      if (compare) return <PackSeries kind="sparkline" series={series} height={height} />
      if (compact) return <PackCompactLines series={series} />

      return series.length ? (
        <Stack direction="column" gap={1}>
          {series.map(({ field, label, timeline }, i) => (
            <div key={i}>
              <Text variant="bodySmall">{label}</Text>
              {widget.kind === 'sparkline' && timeline && timeline.length > 1 ? (
                <FrameSparkline frame={timeline} label={label} height={height} />
              ) : (
                <div style={{ height: theme.spacing(5) }}>
                  <StatValue field={field} />
                </div>
              )}
            </div>
          ))}
        </Stack>
      ) : (
        empty
      )
    default:
      return (
        <Text color="secondary" variant="bodySmall">
          {t('packs.pages.unsupported', { kind: widget.kind })}
        </Text>
      )
  }
}

// A stat of a page: each series with its title and its value, a sparkline
// where the widget is one and the series has a line.
function PackSeries({
  kind,
  series,
  height,
}: {
  kind: 'stat' | 'sparkline'
  series: ReturnType<typeof numericSeries>
  height: number
}) {
  const theme = useTheme2()
  const { t } = useTranslation()
  return series.length ? (
    <Stack direction="column" gap={1}>
      {series.map(({ field, label, timeline }, i) => (
        <div key={i}>
          <Text variant="bodySmall">{label}</Text>
          {kind === 'sparkline' && timeline && timeline.length > 1 ? (
            <FrameSparkline frame={timeline} label={label} height={height} />
          ) : (
            <div style={{ height: theme.spacing(5) }}>
              <StatValue field={field} />
            </div>
          )}
        </div>
      ))}
    </Stack>
  ) : (
    <Text color="secondary" variant="bodySmall">
      {t('runs.metrics.noData')}
    </Text>
  )
}

// A stat in a cell of the run table: each value under its title, the value
// first to the eye.
function PackCompactStat({ series }: { series: ReturnType<typeof numericSeries> }) {
  const { t } = useTranslation()
  const theme = useTheme2()
  const styles = useStyles2(compactStyles)
  if (!series.length) {
    return (
      <Text color="secondary" variant="bodySmall">
        {t('runs.metrics.noData')}
      </Text>
    )
  }
  return (
    <div className={styles.stats}>
      {series.map(({ field, label }, i) => (
        <div key={i} className={styles.stat}>
          <span className={styles.label} title={label}>
            {label}
          </span>
          <span className={styles.value}>{formattedValueToString(statValue(field, theme))}</span>
        </div>
      ))}
    </div>
  )
}

// A sparkline in a cell of the run table: the line alone — the stat beside
// it carries the value; its title names the measure and its last sample for
// whoever reads the cell without the canvas. A single sample is no line.
function PackCompactLines({ series }: { series: ReturnType<typeof numericSeries> }) {
  const theme = useTheme2()
  const styles = useStyles2(compactStyles)
  const lines = series.filter(({ timeline }) => (timeline?.length ?? 0) > 1)
  if (!lines.length) return null
  return (
    <div className={styles.lines}>
      {lines.map(({ field, label, timeline }, i) =>
        timeline ? (
          <MetricSparkline
            key={i}
            frame={timeline}
            label={`${label}: ${formattedValueToString(statValue(field, theme))}`}
            width={lineWidth}
            height={lineHeight}
          />
        ) : null
      )}
    </div>
  )
}

const lineHeight = 28
const lineWidth = 112

const compactStyles = (theme: GrafanaTheme2) => ({
  stats: css({
    display: 'flex',
    flexWrap: 'wrap',
    columnGap: theme.spacing(2),
    rowGap: theme.spacing(0.5),
  }),
  // The title over the value; a long title is cut, not wrapped.
  stat: css({ display: 'flex', flexDirection: 'column', minWidth: 0 }),
  lines: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(0.5) }),
  label: css({
    color: theme.colors.text.secondary,
    fontSize: theme.typography.bodySmall.fontSize,
    lineHeight: theme.typography.bodySmall.lineHeight,
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    whiteSpace: 'nowrap',
  }),
  value: css({
    fontSize: theme.typography.h5.fontSize,
    fontWeight: theme.typography.fontWeightMedium,
    lineHeight: theme.typography.h5.lineHeight,
    fontVariantNumeric: 'tabular-nums',
    whiteSpace: 'nowrap',
  }),
})

function FrameSparkline({
  frame,
  label,
  height,
}: {
  frame: DataFrame
  label: string
  height: number
}) {
  const [ref, size] = useMeasure()
  const theme = useTheme2()
  return (
    <div ref={ref} style={{ height: theme.spacing(4), maxHeight: height }}>
      {size.width > 0 && size.height > 0 && (
        <MetricSparkline frame={frame} label={label} width={size.width} height={size.height} />
      )}
    </div>
  )
}
