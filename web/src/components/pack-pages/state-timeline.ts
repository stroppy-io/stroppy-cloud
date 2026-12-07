import {
  type DataFrame,
  type Field,
  FieldType,
  getFieldDisplayName,
  sortDataFrame,
} from '@grafana/data'

import { isEpochMillis } from '@helpers/time'

type State = string | number | boolean | null
interface Period {
  start: number
  end: number
  value: State
}
export interface StateLane {
  label: string
  field: Field
  periods: Period[]
}

// One time field records changes; two time fields describe explicit [start,end)
// intervals. A missing state ends the preceding state, not a transition to 0.
export function stateLanes(frames: DataFrame[], from: number, to: number): StateLane[] | undefined {
  if (!isEpochMillis(from) || !isEpochMillis(to) || to <= from) return
  const lanes: StateLane[] = []
  for (const source of frames) {
    if (!source.length) continue
    if (source.fields.some((f) => f.values.length !== source.length)) return
    const time = source.fields.filter((f) => f.type === FieldType.time)
    if (
      !time.length ||
      time.length > 2 ||
      time.some((f) => f.values.some((v) => !isEpochMillis(v)))
    )
      return
    const frame = sortDataFrame(source, source.fields.indexOf(time[0]))
    const [starts, ends] = frame.fields.filter((f) => f.type === FieldType.time)
    const states = frame.fields.filter((f) => f.type !== FieldType.time)
    if (!states.length) return
    const tracks = states.map<StateLane>((field) => ({
      field,
      label: getFieldDisplayName(field, frame, frames),
      periods: [],
    }))
    for (let i = 0; i < frame.length; i++) {
      const start = starts.values[i],
        next = starts.values[i + 1],
        end = ends ? ends.values[i] : (next ?? to)
      if (
        (next !== undefined && start === next) ||
        (ends && (end <= start || (next !== undefined && end > next)))
      )
        return
      const a = Math.max(start, from),
        b = Math.min(end, to)
      if (a >= b) continue
      for (const track of tracks) {
        const value = track.field.values[i] ?? null
        if (
          value !== null &&
          typeof value !== 'string' &&
          typeof value !== 'boolean' &&
          !(typeof value === 'number' && Number.isFinite(value))
        )
          return
        const prev = track.periods.at(-1)
        if (prev && prev.end === a && prev.value === value) prev.end = b
        else track.periods.push({ start: a, end: b, value })
      }
    }
    for (const track of tracks) if (track.periods.length) lanes.push(track)
  }
  return lanes
}
