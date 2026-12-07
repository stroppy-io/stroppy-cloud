import type { DataFrame, TimeRange } from '@grafana/data'
import { LegendDisplayMode, TimeSeries, TooltipDisplayMode } from '@grafana/ui'
import { useMeasure } from '@hooks/useMeasure'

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
  return (
    <div ref={ref}>
      {width > 0 && (
        <TimeSeries
          width={width}
          height={height}
          frames={frames}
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
