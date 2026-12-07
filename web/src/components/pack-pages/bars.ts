import {
  type DataFrame,
  type Field,
  FieldType,
  formattedValueToString,
  type GrafanaTheme2,
  getDisplayProcessor,
  getFieldDisplayName,
} from '@grafana/data'
import type { ChartSeries } from '@/kit/chart'

interface BarPanel {
  categories: string[]
  series: ChartSeries
  format: (value: number) => string
  table: DataFrame
}

function panel(
  frame: DataFrame,
  category: Field,
  field: Field,
  title: string,
  theme: GrafanaTheme2
): BarPanel {
  const format = field.display ?? getDisplayProcessor({ field, theme })
  const label = category.display ?? getDisplayProcessor({ field: category, theme })
  return {
    categories: category.values.map((v) =>
      v === null || v === undefined ? '—' : formattedValueToString(label(v))
    ),
    series: {
      title,
      unit: field.config.unit,
      points: field.values.map((v, i) => [
        i,
        typeof v === 'number' && Number.isFinite(v) ? v : null,
      ]),
    },
    format: (value) => formattedValueToString(format(value)),
    table: { ...frame, fields: [category, field] },
  }
}

// A categorical table retains the source rows (including repeated names).
// A scalar result instead contributes a named category, compared with other
// scalars from the same source only when the unit and precision agree.
export function barPanels(frames: DataFrame[], theme: GrafanaTheme2): BarPanel[] | undefined {
  const panels: BarPanel[] = []
  const scalars = new Map<string, { category: Field<string>; field: Field<number | null> }>()
  for (const frame of frames) {
    if (!frame.length) continue
    const category = frame.fields.find(
      (f) => f.type === FieldType.string || f.type === FieldType.time
    )
    const numbers = frame.fields.filter((f) => f.type === FieldType.number)
    if (!numbers.length || (!category && frame.length !== 1)) return
    for (const field of numbers) {
      const title = getFieldDisplayName(field, frame, frames)
      if (category) panels.push(panel(frame, category, field, title, theme))
      else {
        const key = JSON.stringify([field.config.unit, field.config.decimals])
        const group = scalars.get(key) ?? {
          category: { name: 'category', type: FieldType.string, config: {}, values: [] },
          field: { ...field, name: field.name, values: [] },
        }
        group.category.values.push(title)
        group.field.values.push(field.values[0])
        scalars.set(key, group)
      }
    }
  }
  for (const { category, field } of scalars.values()) {
    const frame = { length: category.values.length, fields: [category, field] }
    panels.push(panel(frame, category, field, field.name, theme))
  }
  return panels
}
