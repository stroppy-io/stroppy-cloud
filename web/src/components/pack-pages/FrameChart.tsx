import { applyFieldOverrides, type DataFrame, type TimeRange } from '@grafana/data'
import { LegendDisplayMode, TimeSeries, TooltipDisplayMode, useTheme2 } from '@grafana/ui'
import { useMeasure } from '@hooks/useMeasure'
import { useMemo } from 'react'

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
  // the field overrides attach, as in the metric explorer.
  const series = useMemo(
    () =>
      applyFieldOverrides({
        data: frames,
        fieldConfig: { defaults: {}, overrides: [] },
        replaceVariables: (v) => v,
        theme,
      }),
    [frames, theme]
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
            showLegend: true,
          }}
          options={{ tooltip: { mode: TooltipDisplayMode.Multi } }}
        />
      )}
    </div>
  )
}
