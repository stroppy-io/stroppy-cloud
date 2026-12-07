import type { Schemas } from '@api/types'
import { type DataFrame, type Field, FieldType, getFieldDisplayName } from '@grafana/data'
import { sourceKey } from './sources'

export type PageFrames = ReadonlyMap<string, readonly DataFrame[]>

export function widgetFrames(widget: Schemas['PackWidget'], batch: PageFrames): DataFrame[] {
  return (widget.sources ?? []).flatMap((source) => batch.get(sourceKey(source)) ?? [])
}

// One value per labelled numeric field, even for a wide frame. The plots
// need time first; don't mutate the shared frame or invent time for a scalar.
export function numericSeries(frames: readonly DataFrame[], texts?: ReadonlyMap<string, string>) {
  return frames.flatMap((frame) => {
    const time = frame.fields.find((f) => f.type === FieldType.time)
    return frame.fields
      .filter((f) => f.type === FieldType.number)
      .map((field) => ({
        label: seriesLabel(field, frame, frames, texts),
        field,
        timeline: time ? { ...frame, fields: [time, field] } : undefined,
      }))
  })
}

// What a number field is called on a chart: the name the field declares, or
// else the measure's title in the package's words with what the name adds
// to it (`tps {tx="read"}` reads as the title of `tps` and the rest).
export function seriesLabel(
  field: Field,
  frame: DataFrame,
  frames: readonly DataFrame[],
  texts?: ReadonlyMap<string, string>
) {
  const original = getFieldDisplayName(field, frame, [...frames])
  const localized = field.config.displayName ? undefined : texts?.get(`measures.${field.name}`)
  return localized && (original === field.name || original.startsWith(`${field.name} `))
    ? localized + original.slice(field.name.length)
    : original
}
