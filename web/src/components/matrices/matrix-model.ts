// The model of a matrix: its form, the axes as a person types them and as
// the API takes them, and what a cell of the preview shows. Pure.
import type { MatrixCell, MatrixWrite } from '@api/queries/presets'
import type { Run, RunStatus } from '@api/types'
import { isTerminal } from '@helpers/run-status'

// An axis as the editor holds it: the input it varies and the values as typed.
export interface AxisRow {
  input: string
  values: string[]
}

export interface MatrixFormValues {
  name: string
  description: string
  presets: string[]
  axes: AxisRow[]
}

export const emptyMatrix: MatrixFormValues = { name: '', description: '', presets: [], axes: [] }

// The kinds of the inputs the presets take (`int`, `str`, `bool`…), by key:
// a typed value is read as the test would.
export type InputKinds = ReadonlyMap<string, string>

export function formValuesOf(matrix: MatrixWrite): MatrixFormValues {
  return {
    name: matrix.name,
    description: matrix.description ?? '',
    presets: [...matrix.presets],
    axes: (matrix.axes ?? []).map((axis) => ({
      input: axis.input,
      values: axis.values.map(textOfValue),
    })),
  }
}

// A typed value as the API takes it: a number for a numeric input, `true` or
// `false` for a boolean one, the text itself for anything else. A kind not
// known reads as JSON when it can, and as text otherwise.
export function parseAxisValue(text: string, kind: string | undefined): unknown {
  const trimmed = text.trim()
  switch (kind) {
    case 'int':
    case 'float':
    case 'size':
      return trimmed !== '' && Number.isFinite(Number(trimmed)) ? Number(trimmed) : trimmed
    case 'bool':
      return trimmed === 'true'
    default:
      break
  }
  if (kind !== undefined) return trimmed
  try {
    return JSON.parse(trimmed)
  } catch {
    return trimmed
  }
}

// A stored value as text to edit by.
export function textOfValue(value: unknown): string {
  if (typeof value === 'string') return value
  return JSON.stringify(value)
}

// The body the API takes; an axis without an input or without values is
// left out, as the form's empty last row is.
export function matrixBody(values: MatrixFormValues, kinds: InputKinds): MatrixWrite {
  const body: MatrixWrite = {
    name: values.name.trim(),
    presets: values.presets,
    axes: values.axes
      .filter(
        (axis) => axis.input.trim() !== '' && axis.values.some((value) => value.trim() !== '')
      )
      .map((axis) => ({
        input: axis.input.trim(),
        values: axis.values
          .filter((value) => value.trim() !== '')
          .map((value) => parseAxisValue(value, kinds.get(axis.input.trim()))),
      })),
  }
  if (values.description.trim()) body.description = values.description.trim()
  return body
}

// What a list shows of the axes: `input: a, b, c` per axis.
export function axisSummary(matrix: MatrixWrite): string {
  return (matrix.axes ?? [])
    .map((axis) => `${axis.input}: ${axis.values.map(textOfValue).join(', ')}`)
    .join(' · ')
}

// How many cells the matrix has, before anything is checked.
export function cellCount(matrix: MatrixWrite): number {
  return (matrix.axes ?? []).reduce(
    (count, axis) => count * axis.values.length,
    matrix.presets.length
  )
}

export function matrixStepTotal(cells: readonly MatrixCell[]): number | undefined {
  if (cells.length === 0) return undefined
  let total = 0
  for (const cell of cells) {
    if (cell.refusal || cell.expected_ms === undefined) return undefined
    total += cell.expected_ms
  }
  return Number.isSafeInteger(total) ? total : undefined
}

// One cell of a preview or of a run: what it would launch and what became of it.
export type CellOutcome = { kind: 'ready'; run?: string } | { kind: 'refused'; reason: string }

export function outcomeOf(cell: MatrixCell): CellOutcome {
  if (cell.refusal) return { kind: 'refused', reason: cell.refusal }
  return { kind: 'ready', run: cell.run_id }
}

export function matrixRenderRuns<R extends Pick<Run, 'id' | 'pack'>>(
  cells: readonly MatrixCell[],
  observed: ReadonlyMap<string, R>
): R[] {
  return cells.flatMap((cell) => {
    const outcome = outcomeOf(cell)
    const run = outcome.kind === 'ready' && outcome.run ? observed.get(outcome.run) : undefined
    return run?.pack ? [run] : []
  })
}

// What a launch still offers to do: how many of its runs are going, and
// how many cells could be launched again — refused at the launch, or whose
// run failed or was stopped. `statusOf` is how the run of a cell went;
// nothing, while it is not read.
export function cellCounts(
  cells: readonly MatrixCell[],
  statusOf: (run: string) => RunStatus | undefined
): { live: number; toRetry: number } {
  let live = 0
  let toRetry = 0
  for (const cell of cells) {
    if (cell.refusal) {
      toRetry++
      continue
    }
    const status = cell.run_id ? statusOf(cell.run_id) : undefined
    if (status === undefined || !isTerminal(status)) live++
    if (status === 'failed' || status === 'cancelled') toRetry++
  }
  return { live, toRetry }
}
