import {
  type DataFrame,
  FieldType,
  getFieldDisplayName,
  isHistogramFrameBucketMinFieldName as lower,
  sortDataFrame,
  isHistogramFrameBucketMaxFieldName as upper,
} from '@grafana/data'

interface Bucket {
  start: number
  end: number
  count: number | null
  density: number | null
}
export interface Histogram {
  label: string
  bins: Bucket[]
  table: DataFrame
}

// Input is a histogram, not raw samples or a cumulative counter. Grafana's
// histogram transformer can infer a missing edge; that is ambiguous with
// variable-width bins, so require both edges from the source instead.
export function histograms(frames: DataFrame[]): Histogram[] | undefined {
  const panels: Histogram[] = []
  for (const input of frames) {
    if (!input.length) continue
    if (input.fields.some((f) => f.values.length !== input.length)) return
    const lo = input.fields.filter((f) => lower(f.name)),
      hi = input.fields.filter((f) => upper(f.name))
    if (
      lo.length !== 1 ||
      hi.length !== 1 ||
      lo[0].type !== FieldType.number ||
      hi[0].type !== FieldType.number ||
      lo[0].config.unit !== hi[0].config.unit
    )
      return
    const left = input.fields.indexOf(lo[0]),
      right = input.fields.indexOf(hi[0])
    const frame = sortDataFrame(input, left),
      xMin = frame.fields[left],
      xMax = frame.fields[right]
    const counts = frame.fields.filter(
      (f) => f !== xMin && f !== xMax && f.type === FieldType.number
    )
    if (!counts.length) return
    for (const field of counts) {
      const bins: Bucket[] = []
      for (let i = 0; i < frame.length; i++) {
        const lo = xMin.values[i],
          hi = xMax.values[i],
          value = field.values[i],
          width = hi - lo
        if (
          typeof lo !== 'number' ||
          typeof hi !== 'number' ||
          !Number.isFinite(width) ||
          width <= 0 ||
          (i > 0 && lo < bins[i - 1].end)
        )
          return
        if (
          value !== null &&
          value !== undefined &&
          (typeof value !== 'number' || !Number.isFinite(value) || value < 0)
        )
          return
        const count = value ?? null,
          density = count === null ? null : count / width
        if (density !== null && !Number.isFinite(density)) return
        bins.push({ start: lo, end: hi, count, density })
      }
      panels.push({
        label: getFieldDisplayName(field, frame, frames),
        bins,
        table: { ...frame, fields: [xMin, xMax, field] },
      })
    }
  }
  return panels
}
