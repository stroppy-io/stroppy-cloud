import {
  colorManipulator,
  type DataFrame,
  FieldType,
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
  UPLOT_AXIS_FONT_SIZE,
  UPlotChart,
  UPlotConfigBuilder,
  useTheme2,
} from '@grafana/ui'
import { instantFormatter } from '@helpers/time'
import { useMeasure } from '@hooks/useMeasure'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type uPlot from 'uplot'
import { intervalAt } from './interval'
import { PackTable } from './PackTable'
import { type StateLane, stateLanes } from './state-timeline'

export function PackStateTimeline({
  frames,
  range,
  height,
}: {
  frames: DataFrame[]
  range: TimeRange
  height: number
}) {
  const { t } = useTranslation()
  const from = range.from.valueOf(),
    to = range.to.valueOf()
  const lanes = useMemo(() => stateLanes(frames, from, to), [frames, from, to])
  if (!lanes)
    return (
      <Text variant="bodySmall" color="error">
        {t('packs.pages.badTimeline')}
      </Text>
    )
  if (!lanes.length)
    return (
      <Text variant="bodySmall" color="secondary">
        {t('runs.metrics.noData')}
      </Text>
    )
  return (
    <Stack direction="column" gap={1}>
      {lanes.map((lane, i) => (
        <Lane key={i} lane={lane} from={from} to={to} height={height} />
      ))}
    </Stack>
  )
}

function Lane({
  lane,
  from,
  to,
  height,
}: {
  lane: StateLane
  from: number
  to: number
  height: number
}) {
  const { t, i18n } = useTranslation(),
    theme = useTheme2()
  const [ref, { width }] = useMeasure()
  const [edge, setEdge] = useState<number>(),
    [table, setTable] = useState(false)
  const selected = edge === undefined ? undefined : intervalAt(lane.periods, edge)
  const display = useMemo(
    () => lane.field.display ?? getDisplayProcessor({ field: lane.field, theme }),
    [lane.field, theme]
  )
  const stamp = useMemo(() => instantFormatter(i18n.language), [i18n.language])
  const data = useMemo(
    () =>
      [
        [from, to],
        [0, 0],
      ] satisfies uPlot.AlignedData,
    [from, to]
  )
  const config = useMemo(() => {
    const b = new UPlotConfigBuilder('browser')
    b.addScale({
      scaleKey: 'x',
      isTime: true,
      orientation: ScaleOrientation.Horizontal,
      direction: ScaleDirection.Right,
      range: () => [from, to],
    })
    b.addScale({
      scaleKey: 'y',
      orientation: ScaleOrientation.Vertical,
      direction: ScaleDirection.Up,
      range: () => [0, 1],
    })
    b.addAxis({
      scaleKey: 'x',
      theme,
      placement: AxisPlacement.Bottom,
      isTime: true,
      timeZone: 'browser',
    })
    b.addAxis({ scaleKey: 'y', theme, placement: AxisPlacement.Hidden, show: false })
    b.setPadding([0, theme.spacing.gridSize * 4, null, theme.spacing.gridSize * 4])
    b.addSeries({ scaleKey: 'y', theme, pointsBuilder: () => false, pathBuilder: () => null })
    b.setCursor({ y: false, points: { show: false }, drag: { x: false, y: false } })
    b.addHook('setCursor', (u) => {
      const x = u.cursor.left
      setEdge(
        x === undefined || x < 0 ? undefined : intervalAt(lane.periods, u.posToVal(x, 'x'))?.start
      )
    })
    b.addHook('draw', (u) => {
      const { ctx, bbox } = u,
        dpr = bbox.width / Math.max(1, u.over.clientWidth)
      ctx.save()
      ctx.beginPath()
      ctx.rect(bbox.left, bbox.top, bbox.width, bbox.height)
      ctx.clip()
      ctx.font = `${UPLOT_AXIS_FONT_SIZE * dpr}px ${theme.typography.fontFamily}`
      ctx.textBaseline = 'middle'
      ctx.textAlign = 'center'
      for (const period of lane.periods) {
        if (period.value === null) continue
        const left = u.valToPos(period.start, 'x', true),
          right = u.valToPos(period.end, 'x', true),
          span = right - left
        const val = display(period.value),
          label = formattedValueToString(val)
        const ink =
          (lane.field.config.mappings?.length || lane.field.config.color ? val.color : undefined) ??
          theme.colors.primary.main
        ctx.fillStyle = colorManipulator.alpha(ink, 0.22)
        ctx.fillRect(left, bbox.top, Math.max(0, span - dpr), bbox.height)
        ctx.fillStyle = ink
        ctx.fillRect(left, bbox.top, Math.max(0, span - dpr), 2 * dpr)
        if (ctx.measureText(label).width + theme.spacing.gridSize * dpr <= span) {
          ctx.fillStyle = theme.colors.text.primary
          ctx.fillText(label, (left + right) / 2, bbox.top + bbox.height / 2)
        }
      }
      ctx.restore()
    })
    return b
  }, [lane, theme, from, to, display])
  const rows = useMemo(
    () =>
      !table
        ? undefined
        : {
            length: lane.periods.length,
            fields: [
              {
                name: t('common.fields.started'),
                type: FieldType.time,
                config: {},
                values: lane.periods.map((p) => p.start),
              },
              {
                name: t('common.fields.finished'),
                type: FieldType.time,
                config: {},
                values: lane.periods.map((p) => p.end),
              },
              {
                name: t('common.fields.status'),
                type: FieldType.string,
                config: {},
                values: lane.periods.map((p) =>
                  p.value === null ? null : formattedValueToString(display(p.value))
                ),
              },
            ],
          },
    [lane, table, t, display]
  )
  return (
    <section aria-label={lane.label}>
      <Text element="h4" variant="h6">
        {lane.label}
      </Text>
      <div ref={ref}>
        {width > 0 && (
          <UPlotChart
            data={data}
            config={config}
            width={width}
            height={Math.min(height, theme.spacing.gridSize * 9)}
          />
        )}
      </div>
      {selected && (
        <Text variant="bodySmall">
          {stamp.format(selected.start)} – {stamp.format(selected.end)}:{' '}
          {selected.value === null ? '—' : formattedValueToString(display(selected.value))}
        </Text>
      )}
      <details onToggle={(e) => setTable(e.currentTarget.open)}>
        <summary>{t('common.table.view')}</summary>
        {rows && (
          <PackTable frame={rows} widget={{ kind: 'table' }} label={lane.label} height={height} />
        )}
      </details>
    </section>
  )
}
