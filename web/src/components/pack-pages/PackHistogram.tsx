import { type DataFrame, formattedValueToString, getDisplayProcessor } from '@grafana/data'
import {
  AxisPlacement,
  measureText,
  ScaleDirection,
  ScaleOrientation,
  Stack,
  Text,
  UPLOT_AXIS_FONT_SIZE,
  UPlotChart,
  UPlotConfigBuilder,
  useTheme2,
} from '@grafana/ui'
import { useMeasure } from '@hooks/useMeasure'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type uPlot from 'uplot'
import { FrameValues } from './FrameValues'
import { type Histogram, histograms } from './histogram'
import { intervalAt } from './interval'

export function PackHistogram({ frames, height }: { frames: DataFrame[]; height: number }) {
  const { t } = useTranslation()
  const panels = useMemo(() => histograms(frames), [frames])
  if (!panels)
    return (
      <Text color="error" variant="bodySmall">
        {t('packs.pages.badHistogram')}
      </Text>
    )
  if (!panels.length)
    return (
      <Text color="secondary" variant="bodySmall">
        {t('runs.metrics.noData')}
      </Text>
    )
  return (
    <Stack direction="column" gap={2}>
      {panels.map((panel, i) => (
        <BucketPlot key={i} panel={panel} height={height} />
      ))}
    </Stack>
  )
}

function BucketPlot({ panel, height }: { panel: Histogram; height: number }) {
  const { t } = useTranslation()
  const theme = useTheme2()
  const [ref, { width }] = useMeasure()
  const [hoverEdge, setHover] = useState<number>()
  const hover = hoverEdge === undefined ? undefined : intervalAt(panel.bins, hoverEdge)
  const [bound, , count] = panel.table.fields
  const formatBound = useMemo(
    () => bound.display ?? getDisplayProcessor({ field: bound, theme }),
    [bound, theme]
  )
  const formatCount = useMemo(
    () => count.display ?? getDisplayProcessor({ field: count, theme }),
    [count, theme]
  )
  const data = useMemo(
    () =>
      [
        panel.bins.map((b) => b.start),
        panel.bins.map((b) => b.density),
      ] satisfies uPlot.AlignedData,
    [panel]
  )
  const config = useMemo(() => {
    const b = new UPlotConfigBuilder()
    const bins = panel.bins
    const endLabel = formattedValueToString(formatBound(bins[bins.length - 1].end))
    b.setPadding([
      null,
      Math.ceil(measureText(endLabel, UPLOT_AXIS_FONT_SIZE).width / 2) + theme.spacing.gridSize,
      null,
      null,
    ])
    b.addScale({
      scaleKey: 'x',
      isTime: false,
      orientation: ScaleOrientation.Horizontal,
      direction: ScaleDirection.Right,
      range: () => [bins[0].start, bins[bins.length - 1].end],
    })
    const top = bins.reduce((n, bin) => Math.max(n, bin.density ?? 0), 0) || 1
    b.addScale({
      scaleKey: 'y',
      orientation: ScaleOrientation.Vertical,
      direction: ScaleDirection.Up,
      range: () => [0, top],
    })
    b.addAxis({
      scaleKey: 'x',
      theme,
      placement: AxisPlacement.Bottom,
      isTime: false,
      formatValue: (v) => formattedValueToString(formatBound(v)),
    })
    b.addAxis({ scaleKey: 'y', theme, placement: AxisPlacement.Left })
    b.addSeries({
      theme,
      scaleKey: 'y',
      lineWidth: 0,
      lineColor: theme.colors.primary.main,
      fillOpacity: 85,
      pointsBuilder: () => false,
      pathBuilder: (u, _series, first, last) => {
        // uPlot's bars() uses the first bucket's width for the whole series.
        // Map both edges of each measured interval to preserve its area.
        const path = new Path2D(),
          base = u.valToPos(0, 'y', true)
        for (let i = first; i <= last; i++) {
          const bin = bins[i]
          if (!bin || bin.density === null) continue
          const left = u.valToPos(bin.start, 'x', true),
            right = u.valToPos(bin.end, 'x', true),
            y = u.valToPos(bin.density, 'y', true)
          path.rect(left, y, right - left, base - y)
        }
        return { fill: path, stroke: path }
      },
    })
    b.setCursor({ points: { show: false }, y: false, drag: { x: false, y: false } })
    b.addHook('setCursor', (u) => {
      const left = u.cursor.left
      setHover(
        left === undefined || left < 0 ? undefined : intervalAt(bins, u.posToVal(left, 'x'))?.start
      )
    })
    return b
  }, [panel, theme, formatBound])
  return (
    <section aria-label={panel.label}>
      <Text element="h4" variant="h6">
        {panel.label}
      </Text>
      <Text variant="bodySmall" color="secondary">
        {t('packs.pages.histogramDensity')}
      </Text>
      <div ref={ref}>
        {width > 0 && <UPlotChart width={width} height={height} data={data} config={config} />}
      </div>
      {hover && (
        <Text variant="bodySmall">
          {formattedValueToString(formatBound(hover.start))} ≤ x &lt;{' '}
          {formattedValueToString(formatBound(hover.end))}:{' '}
          {hover.count === null ? '—' : formattedValueToString(formatCount(hover.count))}
        </Text>
      )}
      <FrameValues frame={panel.table} label={panel.label} height={height} />
    </section>
  )
}
