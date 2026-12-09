import { refreshToMs } from '@helpers/time-range'
import type { TelemetryRange } from '@hooks/useTelemetryRange'

export const liveMetricRefresh = '30s'
const liveRefreshMs = refreshToMs(liveMetricRefresh)

type ReadRange = Pick<
  TelemetryRange,
  'terminal' | 'isLive' | 'isDefault' | 'start' | 'end' | 'refresh' | 'refreshMs'
>

export function metricReadPolicy(range: ReadRange) {
  const interval =
    typeof range.refreshMs === 'number' ? range.refreshMs : range.isLive ? liveRefreshMs : false
  return {
    window: range.isDefault ? {} : { start: range.start, end: range.end },
    interval: range.terminal || range.refresh === 'off' ? false : interval,
  } as const
}
