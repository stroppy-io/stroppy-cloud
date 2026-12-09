import { css } from '@emotion/css'
import {
  type DataFrame,
  dateTime,
  type GrafanaTheme2,
  LoadingState,
  type TimeRange,
} from '@grafana/data'
import {
  LegendDisplayMode,
  PanelChrome,
  Text,
  TimeSeries,
  TooltipDisplayMode,
  useStyles2,
  useTheme2,
} from '@grafana/ui'
import { type SeriesInput, seriesToFrames } from '@helpers/dataframe'
import { useMeasure } from '@hooks/useMeasure'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

const getStyles = (theme: GrafanaTheme2) => ({
  root: css({ minWidth: 0, width: '100%' }),
  body: css({ width: '100%', minHeight: 0, minWidth: 0 }),
  empty: css({
    height: '100%',
    display: 'grid',
    placeItems: 'center',
    color: theme.colors.text.secondary,
    fontSize: theme.typography.bodySmall.fontSize,
  }),
  aggs: css({
    display: 'flex',
    gap: theme.spacing(1.5),
    fontSize: theme.typography.bodySmall.fontSize,
    color: theme.colors.text.secondary,
    fontVariantNumeric: 'tabular-nums',
  }),
})

export interface MetricPanelProps {
  title: string
  description?: string
  /** The series to draw; empty shows the empty state. */
  series: SeriesInput[]
  window: { start: string; end: string }
  height?: number
  loading?: boolean
  streaming?: boolean
  range?: TimeRange
}

export function rangeOf(window: { start: string; end: string }): TimeRange {
  const start = window.start ? new Date(window.start) : new Date(Date.now() - 600_000)
  const end = window.end ? new Date(window.end) : new Date()
  return {
    from: dateTime(start),
    to: dateTime(end),
    raw: { from: start.toISOString(), to: end.toISOString() },
  }
}

// One PanelChrome + TimeSeries for a set of series; width/height are measured.
export function MetricPanel({
  title,
  description,
  series,
  window,
  height = 260,
  loading,
  streaming,
  range,
}: MetricPanelProps) {
  const styles = useStyles2(getStyles)
  const theme = useTheme2()
  const { t } = useTranslation()
  const [ref, size] = useMeasure<HTMLDivElement>()
  const frames: DataFrame[] = useMemo(
    () => seriesToFrames(series, theme).filter((f) => f.length > 0),
    [series, theme]
  )
  const timeRange = useMemo(() => range ?? rangeOf(window), [range, window])
  const structureRev = frames.map((f) => f.refId).join('|').length
  return (
    <div className={styles.root}>
      <PanelChrome
        title={title}
        description={description}
        loadingState={
          loading ? LoadingState.Loading : streaming ? LoadingState.Streaming : undefined
        }
      >
        <div ref={ref} className={styles.body} style={{ height }}>
          {frames.length === 0 ? (
            <div className={styles.empty}>
              <Text color="secondary">
                {loading ? t('common.misc.loading') : t('runs.metrics.noData')}
              </Text>
            </div>
          ) : size.width > 0 ? (
            <TimeSeries
              frames={frames}
              structureRev={structureRev}
              width={size.width}
              height={height}
              timeRange={timeRange}
              timeZone="browser"
              legend={{
                displayMode: frames.length > 1 ? LegendDisplayMode.List : LegendDisplayMode.Hidden,
                placement: 'bottom',
                showLegend: frames.length > 1,
                calcs: [],
              }}
              options={{ tooltip: { mode: TooltipDisplayMode.Multi } }}
            />
          ) : null}
        </div>
      </PanelChrome>
    </div>
  )
}
