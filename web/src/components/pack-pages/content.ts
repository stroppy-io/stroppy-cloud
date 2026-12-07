import type { Schemas } from '@api/types'
import { statValue } from '@components/metrics/stat-value'
import {
  type DataFrame,
  type Field,
  FieldType,
  formattedValueToString,
  type GrafanaTheme2,
  getDisplayProcessor,
  getFieldDisplayName,
} from '@grafana/data'
import { sourceKey } from './sources'
import { type PageFrames, widgetFrames } from './widget-frames'

type Widget = Schemas['PackWidget']

function jsonText(data: object | null | boolean | number | bigint, indent?: number): string {
  return JSON.stringify(
    data,
    (_key, value) => (typeof value === 'bigint' ? value.toString() : value),
    indent
  )
}

// Print data, not Grafana internals (processors, caches and links). Column
// vectors retain duplicate field names, labels and row alignment.
export function codeContent(widget: Widget, frames: readonly DataFrame[]): string | undefined {
  const literal = widget.params?.content
  if (typeof literal === 'string') return literal
  const [frame] = frames
  if (!frame) return
  const [field] = frame.fields
  if (
    frames.length === 1 &&
    frame.fields.length === 1 &&
    field &&
    !Object.keys(field.labels ?? {}).length
  ) {
    const data = field.values.length === 1 ? field.values[0] : field.values
    return typeof data === 'string' || data === undefined ? data : jsonText(data, 2)
  }
  return jsonText(
    frames.map((f) => ({
      name: f.name,
      fields: f.fields.map(({ name, labels, values }) => ({ name, labels, values })),
    })),
    2
  )
}

function currentValue(field: Field, theme: GrafanaTheme2): string {
  if (field.type === FieldType.number) return formattedValueToString(statValue(field, theme))
  const value = field.values.at(-1)
  if (value === undefined || value === null) return '—'
  if (field.type === FieldType.time)
    return formattedValueToString((field.display ?? getDisplayProcessor({ field, theme }))(value))
  if (typeof value === 'object') return jsonText(value)
  return String(value)
}

function frameValues(frames: DataFrame[], theme: GrafanaTheme2) {
  return frames.flatMap((frame) =>
    frame.fields
      .filter((field) => field.type !== FieldType.time || frame.fields.length === 1)
      .map((field) => ({
        label: getFieldDisplayName(field, frame, frames),
        value: currentValue(field, theme),
      }))
  )
}

export function keyValues(
  widget: Widget,
  batch: PageFrames,
  texts: ReadonlyMap<string, string>,
  theme: GrafanaTheme2
) {
  return (widget.tabs ?? []).flatMap((entry) => {
    const title = texts.get(entry.key) ?? entry.key
    const frames = widgetFrames(entry.widget, batch)
    const values = frameValues(frames, theme)
    if (!values.length) return [{ label: title, value: '—' }]
    return values.map((item) => ({
      label: values.length === 1 ? title : `${title} · ${item.label}`,
      value: item.value,
    }))
  })
}

export type PackLocals = Partial<Record<'input' | 'label' | 'step', ReadonlyMap<string, string>>>

// The publisher checks the same single-brace placeholder syntax. Replace in
// one pass: input text (including braces and markup) stays literal.
export function formatPackText(
  template: string,
  widget: Widget,
  locals: PackLocals,
  batch: PageFrames,
  theme: GrafanaTheme2
): string {
  const args = new Map<string, string>()
  for (const [name, param] of Object.entries(widget.params ?? {})) {
    if (typeof param === 'object' && param !== null && !Array.isArray(param)) {
      const entries = Object.entries(param)
      const ref = entries[0]
      if (
        entries.length === 1 &&
        ref &&
        (ref[0] === 'input' || ref[0] === 'label' || ref[0] === 'step') &&
        typeof ref[1] === 'string'
      ) {
        args.set(name, locals[ref[0]]?.get(ref[1]) ?? '—')
        continue
      }
    }
    args.set(name, typeof param === 'object' ? jsonText(param) : String(param))
  }
  for (const source of widget.sources ?? []) {
    if (!source.placeholder) continue
    const values = frameValues([...(batch.get(sourceKey(source)) ?? [])], theme)
    args.set(
      source.placeholder,
      values.length
        ? values.map((v) => (values.length === 1 ? v.value : `${v.label}: ${v.value}`)).join(', ')
        : '—'
    )
  }
  return template.replace(/\{([a-z][a-z0-9_]*)\}/g, (_match, name: string) => args.get(name) ?? '—')
}
