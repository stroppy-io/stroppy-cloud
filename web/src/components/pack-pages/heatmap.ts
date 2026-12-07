import { type DataFrame, FieldType, getFieldDisplayName } from '@grafana/data'
import { isEpochMillis } from '@helpers/time'
import { intervalAt } from './interval'

interface Cell {
  start: number
  end: number
  count: number | null
  row: number
}
interface Slice {
  start: number
  end: number
  cells: Cell[]
}
export interface Heatmap {
  label: string
  from: number
  to: number
  low: number
  high: number
  peak: number | null
  slices: Slice[]
  table: DataFrame
}

// Counts belong to their full source buckets. Clip only the painting and
// hit testing; never divide a count because the user zoomed into a bucket.
export function heatmaps(frames: DataFrame[], from: number, to: number): Heatmap[] | undefined {
  if (!isEpochMillis(from) || !isEpochMillis(to) || to <= from) return
  const out: Heatmap[] = []
  for (const frame of frames) {
    if (!frame.length) continue
    const edge = (name: string, type: FieldType) => {
      const found = frame.fields.filter((f) => f.name === name)
      return found.length === 1 && found[0].type === type ? found[0] : undefined
    }
    const x = edge('xMin', FieldType.time),
      xx = edge('xMax', FieldType.time),
      y = edge('yMin', FieldType.number),
      yy = edge('yMax', FieldType.number)
    const counts = frame.fields.filter((f) => f.name === 'count' && f.type === FieldType.number)
    if (
      !x ||
      !xx ||
      !y ||
      !yy ||
      y.config.unit !== yy.config.unit ||
      !counts.length ||
      [x, xx, y, yy, ...counts].some((f) => f.values.length !== frame.length)
    )
      return
    const rows: number[] = []
    for (let i = 0; i < frame.length; i++) {
      const a = x.values[i],
        b = xx.values[i],
        l = y.values[i],
        h = yy.values[i]
      if (
        !isEpochMillis(a) ||
        !isEpochMillis(b) ||
        b <= a ||
        !Number.isFinite(l) ||
        !Number.isFinite(h) ||
        !Number.isFinite(h - l) ||
        h <= l
      )
        return
      if (b > from && a < to) rows.push(i)
    }
    if (!rows.length) continue
    rows.sort((a, b) => x.values[a] - x.values[b] || y.values[a] - y.values[b])
    for (const field of counts) {
      const slices: Slice[] = []
      let low = Infinity,
        high = -Infinity
      let peak: number | null = null
      for (const [row, i] of rows.entries()) {
        const a = x.values[i],
          b = xx.values[i],
          l = y.values[i],
          h = yy.values[i],
          n = field.values[i] ?? null
        if (n !== null && (!Number.isFinite(n) || n < 0)) return
        let slice = slices.at(-1)
        if (!slice || slice.start !== a) {
          if (slice && a < slice.end) return
          slice = { start: a, end: b, cells: [] }
          slices.push(slice)
        }
        const previous = slice.cells.at(-1)
        if (b !== slice.end || (previous && l < previous.end)) return
        slice.cells.push({ start: l, end: h, count: n, row })
        low = Math.min(low, l)
        high = Math.max(high, h)
        if (n !== null) peak = Math.max(peak ?? 0, n)
      }
      if (!Number.isFinite(high - low)) return
      out.push({
        label: getFieldDisplayName(field, frame, frames),
        from,
        to,
        low,
        high,
        peak,
        slices,
        table: {
          ...frame,
          length: rows.length,
          fields: [x, xx, y, yy, field].map((f) => ({
            ...f,
            values: rows.map((i) => f.values[i]),
          })),
        },
      })
    }
  }
  return out
}

export function heatCellAt(panel: Heatmap, time: number, value: number) {
  if (time < panel.from || time >= panel.to) return
  const slice = intervalAt(panel.slices, time)
  return slice && intervalAt(slice.cells, value)
}
