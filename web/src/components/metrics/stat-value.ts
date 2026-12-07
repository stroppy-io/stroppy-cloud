import {
  type DisplayValue,
  type Field,
  type GrafanaTheme2,
  getDisplayProcessor,
} from '@grafana/data'

// A stat shows the current sample, never an average or an older non-null
// sample. The caller supplies the final result as a single-sample field.
export function statValue(field: Field<number | null>, theme: GrafanaTheme2): DisplayValue {
  const value = field.values.at(-1)
  if (typeof value !== 'number' || !Number.isFinite(value)) {
    return { numeric: Number.NaN, text: field.config.noValue ?? '—' }
  }
  const display = field.display ?? getDisplayProcessor({ field, theme })
  return display(value)
}
