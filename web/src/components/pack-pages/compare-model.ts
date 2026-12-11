// The model of a comparison rendered over a set of runs: what each run is
// called, the one batch a page reads over every run, and the value with its
// difference that a stat shows per run. Pure: the page renders it.

import type { Schemas } from '@api/types'
import { createDataFrame, type DataFrame, type Field, FieldType } from '@grafana/data'
import { type PageFrames, seriesLabel } from './widget-frames'

export interface CompareRun {
  id: string
  // What the column of this run is called.
  label: string
  // The run's frames, by source key.
  batch: PageFrames
  // The verdicts of the run's checks at a widget's path.
  checks: (path: string) => readonly Schemas['PackCheckOutcome'][] | undefined
}

export interface PackCompare {
  runs: readonly CompareRun[]
  baselineId: string
  deadbandPct: number
  // Which way a measure is better; nothing for a measure the comparison
  // does not know.
  higherIsBetter: (measure: string) => boolean | undefined
}

// What each compared run is called: its name, numbered where names repeat,
// so two runs of one test are told apart.
export function compareLabels(columns: readonly { run_id: string; name?: string }[]) {
  const names = columns.map((column) => column.name?.trim() || column.run_id)
  const repeats = new Set(names.filter((name, at) => names.indexOf(name) !== at))
  return new Map(
    columns.map((column, at) => [
      column.run_id,
      repeats.has(names[at]) ? `${names[at]} · ${at + 1}` : names[at],
    ])
  )
}

// A run's frames with its series named after the run, so a chart overlays
// them and its legend tells them apart.
function namedFrames(
  frames: readonly DataFrame[],
  label: string,
  texts: ReadonlyMap<string, string>
): DataFrame[] {
  return frames.map((frame) =>
    createDataFrame({
      ...frame,
      fields: frame.fields.map((field) =>
        field.type === FieldType.number
          ? {
              ...field,
              config: {
                ...field.config,
                displayName: `${label} · ${seriesLabel(field, frame, frames, texts)}`,
              },
            }
          : field
      ),
    })
  )
}

// One batch over every run, the baseline's series first.
export function mergedBatch(compare: PackCompare, texts: ReadonlyMap<string, string>): PageFrames {
  const merged = new Map<string, DataFrame[]>()
  const baseline = compare.runs.find((run) => run.id === compare.baselineId)
  const order = baseline
    ? [baseline, ...compare.runs.filter((run) => run !== baseline)]
    : compare.runs
  for (const run of order) {
    for (const [key, frames] of run.batch) {
      merged.set(key, [...(merged.get(key) ?? []), ...namedFrames(frames, run.label, texts)])
    }
  }
  return merged
}

export interface Window {
  start: string
  end: string
}

// The window that covers every run; nothing when none has one. The ends are
// RFC 3339 texts and are compared as the instants they name: two runs may
// write one instant with different offsets.
export function mergedWindow(windows: readonly (Window | undefined)[]): Window | undefined {
  const [first, ...rest] = windows.filter((window): window is Window => window !== undefined)
  if (!first) return undefined

  const start = rest.reduce(
    (earliest, window) =>
      Date.parse(window.start) < Date.parse(earliest) ? window.start : earliest,
    first.start
  )
  const end = rest.reduce(
    (latest, window) => (Date.parse(window.end) > Date.parse(latest) ? window.end : latest),
    first.end
  )

  return { start, end }
}

export type Verdict = 'better' | 'worse' | 'same'

// Whether a value is better than the baseline's, as the comparison counts
// it: inside the deadband it is the same.
export function verdictOf(
  value: number,
  base: number,
  higherIsBetter: boolean,
  deadbandPct: number
): Verdict {
  const bound = (Math.abs(base) * deadbandPct) / 100
  if (value === base || (value >= base - bound && value <= base + bound)) return 'same'
  return value > base === higherIsBetter ? 'better' : 'worse'
}

// The difference in percent of the baseline; none against a zero baseline.
export function diffPct(value: number, base: number): number | undefined {
  if (base === 0) return undefined
  const pct = ((value - base) / Math.abs(base)) * 100
  return Number.isFinite(pct) ? pct : undefined
}

// The last recorded number of a field: what a stat shows for it.
export function lastValue(field: Field): number | undefined {
  for (let at = field.values.length - 1; at >= 0; at--) {
    const value = field.values[at]
    if (typeof value === 'number' && Number.isFinite(value)) return value
  }
  return undefined
}

export interface StatCell {
  value: number
  // How the value differs from the baseline's; none for the baseline, or
  // against a zero baseline, or for a measure with no better direction.
  diff?: { pct: number; verdict: Verdict }
}

export interface StatRow {
  label: string
  // By run id.
  cells: Map<string, StatCell>
}

// A stat over the runs: a row per measure with a value per run, and beside
// every value but the baseline's how it differs from the baseline.
export function compareStat(
  seriesOf: (run: CompareRun) => readonly { label: string; field: Field }[],
  compare: PackCompare,
  higherIsBetter: boolean | undefined
): StatRow[] {
  const baseline = compare.runs.find((run) => run.id === compare.baselineId)
  const order = baseline
    ? [baseline, ...compare.runs.filter((run) => run !== baseline)]
    : compare.runs
  const rows = new Map<string, StatRow>()
  for (const run of order) {
    for (const { label, field } of seriesOf(run)) {
      const value = lastValue(field)
      if (value === undefined) continue
      const row = rows.get(label) ?? { label, cells: new Map<string, StatCell>() }
      row.cells.set(run.id, { value })
      rows.set(label, row)
    }
  }

  const baseCellOf = (row: StatRow) => (baseline ? row.cells.get(baseline.id) : undefined)
  for (const row of rows.values()) {
    const base = baseCellOf(row)
    if (!base || higherIsBetter === undefined) continue
    for (const [id, cell] of row.cells) {
      const pct = diffPct(cell.value, base.value)
      if (id === baseline?.id || pct === undefined) continue
      cell.diff = {
        pct,
        verdict: verdictOf(cell.value, base.value, higherIsBetter, compare.deadbandPct),
      }
    }
  }
  return [...rows.values()]
}

export interface CheckCell {
  label: string
  // By run id: the verdict, or nothing where the run has no such check.
  cells: Map<string, boolean | undefined>
}

// The checks of a widget over the runs: a row per check with the verdict
// each run gave it.
export function compareChecks(
  compare: PackCompare,
  path: string,
  fallbackLabel: (at: number) => string
): CheckCell[] {
  const rows = new Map<string, CheckCell>()
  for (const run of compare.runs) {
    run.checks(path)?.forEach(({ label, ok }, at) => {
      const key = label || fallbackLabel(at)
      const row = rows.get(key) ?? { label: key, cells: new Map<string, boolean | undefined>() }
      row.cells.set(run.id, ok)
      rows.set(key, row)
    })
  }
  return [...rows.values()]
}
