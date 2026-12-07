import type { Schemas } from '@api/types'
import {
  type DataFrame,
  FieldType,
  type GrafanaTheme2,
  getDisplayProcessor,
  getFieldDisplayName,
  sortDataFrame,
} from '@grafana/data'

// Sort the source before projecting: the sort key need not be visible.
// Frames are shared by widgets in a page batch; never reorder one in place.
function project(source: DataFrame, params: Schemas['PackWidget']['params']): DataFrame {
  const sort = params?.sort
  const index =
    typeof sort === 'string' ? source.fields.findIndex((field) => field.name === sort) : -1
  const frame = index < 0 ? source : sortDataFrame(source, index)
  const columns = params?.columns
  if (!Array.isArray(columns) || !columns.length) return frame
  const fields = new Map<string, DataFrame['fields']>()
  for (const field of frame.fields) {
    const group = fields.get(field.name)
    if (group) group.push(field)
    else fields.set(field.name, [field])
  }
  return {
    ...frame,
    fields: [
      ...new Set(columns.filter((name): name is string => typeof name === 'string')),
    ].flatMap(
      (name) =>
        fields.get(name) ?? [
          {
            name,
            type: FieldType.string,
            config: { noValue: '—' },
            values: Array<null>(frame.length).fill(null),
          },
        ]
    ),
  }
}

// TableNG calls field.display for raw cells too, including a requested field
// absent from a file. Preserve processors already prepared for the source.
export function tableData(
  source: DataFrame,
  params: Schemas['PackWidget']['params'],
  theme: GrafanaTheme2
): DataFrame {
  const projected = project(source, params)
  // TableNG keys row cells by the cached display name. Two fields can have
  // the same wire name and different labels (e.g. read and write rates).
  const data = {
    ...projected,
    fields: projected.fields.map((f) => ({ ...f, state: { ...f.state } })),
  }
  const used = new Set<string>()
  for (const field of data.fields) {
    const label = getFieldDisplayName(field, data)
    let unique = label
    for (let n = 2; used.has(unique); n++) unique = `${label} (${n})`
    used.add(unique)
    field.state.displayName = unique
    if (!field.display) {
      field.config = { noValue: '—', ...field.config }
      field.display = getDisplayProcessor({ field, theme })
    }
  }
  return data
}
