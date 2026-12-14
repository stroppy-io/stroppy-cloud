import {
  applyFieldOverrides,
  type DataFrame,
  type Field,
  type TimeRange,
  toDataFrame,
} from '@grafana/data'
import { LegendDisplayMode, TimeSeries, TooltipDisplayMode, useTheme2 } from '@grafana/ui'
import { useMeasure } from '@hooks/useMeasure'
import { useMemo } from 'react'
import { lineName } from './widget-frames'

export function FrameChart({
  frames,
  height,
  range,
}: {
  frames: DataFrame[]
  height: number
  range: TimeRange
}) {
  const [ref, { width }] = useMeasure()
  const theme = useTheme2()
  // The axes and the legend read every value through the display processors
  // the field overrides attach, as in the metric explorer. A line of a metric
  // expression is named by its labels.
  const lines = useMemo(
    () =>
      frames.map((frame) =>
        toDataFrame({
          ...frame,
          fields: frame.fields.map((field) => {
            const name =
              field.type === 'number' && field.name === 'value' ? lineName(field.labels) : undefined
            return name ? { ...field, config: { ...field.config, displayName: name } } : field
          }),
        })
      ),
    [frames]
  )
  const series = useMemo(
    () =>
      applyFieldOverrides({
        data: lines,
        fieldConfig: { defaults: {}, overrides: [] },
        replaceVariables: (v) => v,
        theme,
      }),
    [lines, theme]
  )
  // One line needs no legend to tell it from another.
  const several = useMemo(
    () =>
      lines.reduce(
        (n, frame) => n + frame.fields.filter((f: Field) => f.type === 'number').length,
        0
      ) > 1,
    [lines]
  )
  return (
    <div ref={ref}>
      {width > 0 && (
        <TimeSeries
          width={width}
          height={height}
          frames={series}
          timeRange={range}
          timeZone="browser"
          legend={{
            displayMode: LegendDisplayMode.List,
            placement: 'bottom',
            calcs: [],
            showLegend: several,
          }}
          options={{ tooltip: { mode: TooltipDisplayMode.Multi } }}
        />
      )}
    </div>
  )
}
