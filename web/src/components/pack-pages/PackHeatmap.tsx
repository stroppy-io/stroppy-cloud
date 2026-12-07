import {
  colorManipulator,
  type DataFrame,
  formattedValueToString,
  getDisplayProcessor,
  type TimeRange,
} from '@grafana/data'
import {
  AxisPlacement,
  ScaleDirection,
  ScaleOrientation,
  Stack,
  Text,
  UPlotChart,
  UPlotConfigBuilder,
  useTheme2,
} from '@grafana/ui'
import { instantFormatter } from '@helpers/time'
import { useMeasure } from '@hooks/useMeasure'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type uPlot from 'uplot'
import { FrameValues } from './FrameValues'
import { type Heatmap, heatCellAt, heatmaps } from './heatmap'

export function PackHeatmap({
  frames,
  height,
  range,
}: {
  frames: DataFrame[]
  height: number
  range: TimeRange
}) {
  const { t } = useTranslation()
  const from = range.from.valueOf(),
    to = range.to.valueOf()
  const panels = useMemo(() => heatmaps(frames, from, to), [frames, from, to])
  if (!panels)
    return (
      <Text color="error" variant="bodySmall">
        {t('packs.pages.badHeatmap')}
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
        <HeatPlot key={i} panel={panel} height={height} />
      ))}
    </Stack>
  )
}

const baseOpacity = 0.16
function HeatPlot({ panel, height }: { panel: Heatmap; height: number }) {
  const { t, i18n } = useTranslation(),
    theme = useTheme2()
  const [ref, { width }] = useMeasure()
  const [cursor, setCursor] = useState<{ panel: Heatmap; row: number }>()
  const [x, xEnd, y, yEnd, count] = panel.table.fields
  const formatY = useMemo(() => y.display ?? getDisplayProcessor({ field: y, theme }), [y, theme])
  const formatCount = useMemo(
    () => count.display ?? getDisplayProcessor({ field: count, theme }),
    [count, theme]
  )
  const stamp = useMemo(() => instantFormatter(i18n.language), [i18n.language])
  const data = useMemo(
    () =>
      [
        [panel.from, panel.to],
        [panel.low, panel.high],
      ] satisfies uPlot.AlignedData,
    [panel]
  )
  const config = useMemo(() => {
    const b = new UPlotConfigBuilder('browser')
    b.addScale({
      scaleKey: 'x',
      isTime: true,
      orientation: ScaleOrientation.Horizontal,
      direction: ScaleDirection.Right,
      range: () => [panel.from, panel.to],
    })
    b.addScale({
      scaleKey: 'y',
      orientation: ScaleOrientation.Vertical,
      direction: ScaleDirection.Up,
      range: () => [panel.low, panel.high],
    })
    b.addAxis({
      theme,
      scaleKey: 'x',
      isTime: true,
      timeZone: 'browser',
      placement: AxisPlacement.Bottom,
    })
    b.addAxis({
      theme,
      scaleKey: 'y',
      placement: AxisPlacement.Left,
      formatValue: (v) => formattedValueToString(formatY(v)),
    })
    b.setPadding([null, theme.spacing.gridSize * 4, null, null])
    b.addSeries({ theme, scaleKey: 'y', pathBuilder: () => null, pointsBuilder: () => false })
    b.setCursor({ points: { show: false }, drag: { x: false, y: false } })
    b.addHook('setCursor', (u) => {
      const { left, top } = u.cursor
      const row =
        left === undefined || top === undefined || left < 0 || top < 0
          ? undefined
          : heatCellAt(panel, u.posToVal(left, 'x'), u.posToVal(top, 'y'))?.row
      setCursor((prev) =>
        row === undefined
          ? undefined
          : prev?.panel === panel && prev.row === row
            ? prev
            : { panel, row }
      )
    })
    b.addHook('draw', (u) => {
      const { ctx, bbox } = u,
        px = bbox.width / Math.max(1, u.over.clientWidth)
      ctx.save()
      ctx.beginPath()
      ctx.rect(bbox.left, bbox.top, bbox.width, bbox.height)
      ctx.clip()
      ctx.fillStyle = theme.colors.primary.main
      ctx.strokeStyle = theme.colors.text.secondary
      ctx.lineWidth = px
      ctx.setLineDash([3 * px, 2 * px])
      for (const slice of panel.slices) {
        const left = u.valToPos(Math.max(panel.from, slice.start), 'x', true),
          right = u.valToPos(Math.min(panel.to, slice.end), 'x', true)
        for (const cell of slice.cells) {
          const top = u.valToPos(cell.end, 'y', true),
            bottom = u.valToPos(cell.start, 'y', true)
          const w = right - left,
            h = bottom - top,
            gap = Math.min(px, w / 4, h / 4)
          if (cell.count === null) {
            ctx.globalAlpha = 1
            ctx.strokeRect(left + gap, top + gap, w - 2 * gap, h - 2 * gap)
          } else {
            ctx.globalAlpha = baseOpacity + ((1 - baseOpacity) * cell.count) / (panel.peak || 1)
            ctx.fillRect(left + gap, top + gap, w - 2 * gap, h - 2 * gap)
          }
        }
      }
      ctx.restore()
    })
    return b
  }, [panel, theme, formatY])
  const row = cursor?.panel === panel ? cursor.row : undefined
  return (
    <section aria-label={panel.label}>
      <Text element="h4" variant="h6">
        {panel.label}
      </Text>
      <div ref={ref}>
        {width > 0 && <UPlotChart width={width} height={height} config={config} data={data} />}
      </div>
      <Stack alignItems="center" gap={1} wrap="wrap">
        {panel.peak === 0 && (
          <Text variant="bodySmall">{formattedValueToString(formatCount(0))}</Text>
        )}
        {panel.peak !== null && panel.peak > 0 && (
          <>
            <Text variant="bodySmall">0</Text>
            <span
              aria-hidden
              style={{
                width: theme.spacing(8),
                height: theme.spacing(1),
                background: `linear-gradient(to right, ${colorManipulator.alpha(theme.colors.primary.main, baseOpacity)}, ${theme.colors.primary.main})`,
              }}
            />
            <Text variant="bodySmall">{formattedValueToString(formatCount(panel.peak))}</Text>
          </>
        )}
        <Text color="secondary" variant="bodySmall">
          {t('packs.pages.heatmapKey')}
        </Text>
      </Stack>
      {row !== undefined && (
        <p style={{ margin: 0, overflowWrap: 'anywhere' }}>
          {stamp.format(x.values[row])} – {stamp.format(xEnd.values[row])} ·{' '}
          {formattedValueToString(formatY(y.values[row]))} ≤ y &lt;{' '}
          {formattedValueToString(formatY(yEnd.values[row]))}:{' '}
          {count.values[row] === null || count.values[row] === undefined
            ? '—'
            : formattedValueToString(formatCount(count.values[row]))}
        </p>
      )}
      <FrameValues frame={panel.table} label={panel.label} height={height} />
    </section>
  )
}
