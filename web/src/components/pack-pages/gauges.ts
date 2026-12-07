import { statValue } from '@components/metrics/stat-value'
import { type DataFrame, type GrafanaTheme2, getDisplayProcessor } from '@grafana/data'
import { numericSeries } from './widget-frames'

// Compare the current values, not historical peaks. Only fields of the
// same unit share an inferred scale; an explicit bound always wins.
export function gaugeValues(frames: DataFrame[], theme: GrafanaTheme2) {
  const series = numericSeries(frames)
  const ranges = new Map<string, { min: number; max: number }>()
  for (const { field } of series) {
    const unit = field.config.unit ?? 'none'
    const bounds = ranges.get(unit) ?? {
      min: 0,
      max: unit === 'percent' ? 100 : unit === 'percentunit' ? 1 : 0,
    }
    const last = field.values.at(-1)
    if (typeof last === 'number' && Number.isFinite(last)) {
      bounds.min = Math.min(bounds.min, last)
      bounds.max = Math.max(bounds.max, last)
    }
    ranges.set(unit, bounds)
  }
  return series.map(({ label, field }) => {
    const bounds = ranges.get(field.config.unit ?? 'none')
    let min = field.config.min ?? bounds?.min ?? 0
    let max = field.config.max ?? bounds?.max ?? 0
    if (min >= max) {
      if (typeof field.config.max === 'number') min = max - 1
      else max = min + 1
    }
    const config = { ...field.config, min, max }
    const scaled = {
      ...field,
      config,
      state: { ...field.state, range: { min, max, delta: max - min } },
    }
    const display = getDisplayProcessor({ field: scaled, theme })
    return { label, config, display, value: statValue({ ...scaled, display }, theme) }
  })
}
