// The model of a matrix: its form, the axes as a person types them and as
// the API takes them, and what a cell of the preview shows. Pure.
import type { MatrixCell, MatrixWrite } from '@api/queries/presets'
import type { Run, RunStatus } from '@api/types'
import type { MachineOrder } from '@helpers/machine'

// The key the machine axis takes among the axes: no input is called so (an
// input key starts with a letter). The axis gives every role the presets
// order each machine in turn.
export const MACHINE_AXIS = '#machine'

// An axis as the editor holds it: the input it varies (or MACHINE_AXIS) and
// the values as typed.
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
      input: axis.machine ? MACHINE_AXIS : (axis.input ?? ''),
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
    case 'machine':
      return parseMachine(trimmed) ?? trimmed
    case 'int':
    case 'float':
    case 'size':
      return trimmed !== '' && Number.isFinite(Number(trimmed)) ? Number(trimmed) : trimmed
    case 'bool':
      return trimmed === 'true' || trimmed === 'false' ? trimmed === 'true' : trimmed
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

// A machine as typed on the machine axis: `vCPU/RAM GB[/platform]`
// (`16/64`, `16/64/highfreq-v3`); undefined when it is not one.
export function parseMachine(text: string): MachineOrder | undefined {
  const match = /^(\d+)\s*\/\s*(\d+(?:\.\d+)?)(?:\s*\/\s*([a-z0-9-]+))?$/.exec(text.trim())
  if (!match) return undefined
  const vcpu = Number(match[1])
  const ram = Number(match[2])
  if (vcpu <= 0 || ram <= 0) return undefined
  return { vcpu, ram_gb: ram, ...(match[3] ? { platform: match[3] } : {}) }
}

// A stored value as text to edit by; a machine as it is typed.
export function textOfValue(value: unknown): string {
  if (typeof value === 'string') return value
  if (isMachine(value))
    return [value.vcpu, value.ram_gb, value.platform].filter((part) => part !== undefined).join('/')
  return JSON.stringify(value)
}

function isMachine(value: unknown): value is MachineOrder {
  return (
    typeof value === 'object' &&
    value !== null &&
    'vcpu' in value &&
    typeof value.vcpu === 'number' &&
    'ram_gb' in value &&
    typeof value.ram_gb === 'number'
  )
}

// The kind of an axis: `machine` for the machine axis, else its input's.
export function axisKind(axis: Pick<AxisRow, 'input'>, kinds: InputKinds): string | undefined {
  return axis.input === MACHINE_AXIS ? 'machine' : kinds.get(axis.input)
}

// What an axis is called in a summary: its input, or `vCPU/RAM`.
function axisLabel(axis: NonNullable<MatrixWrite['axes']>[number]): string {
  return axis.machine ? 'vCPU/RAM' : (axis.input ?? '')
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
      .map((axis) => {
        const values = axis.values
          .filter((value) => value.trim() !== '')
          .map((value) => parseAxisValue(value, axisKind({ input: axis.input.trim() }, kinds)))
        return axis.input === MACHINE_AXIS
          ? { machine: true, values }
          : { input: axis.input.trim(), values }
      }),
  }
  if (values.description.trim()) body.description = values.description.trim()
  return body
}

// What a list shows of the axes: `input: a, b, c` per axis.
export function axisSummary(matrix: MatrixWrite): string {
  return (matrix.axes ?? [])
    .map((axis) => `${axisLabel(axis)}: ${axis.values.map(textOfValue).join(', ')}`)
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

export function sharedKinds(
  groups: readonly (readonly { key: string; kind: string }[])[]
): InputKinds {
  const common = new Map((groups[0] ?? []).map(({ key, kind }) => [key, kind]))
  for (const inputs of groups.slice(1)) {
    const kinds = new Map(inputs.map(({ key, kind }) => [key, kind]))
    for (const [key, kind] of common) if (kinds.get(key) !== kind) common.delete(key)
  }
  return common
}

// Only expand the visible prefix, even for a very large Cartesian product.
export function composition(matrix: MatrixWrite, limit: number) {
  const axes = matrix.axes ?? []
  const rows: { id: string; changes: string }[] = []
  const perPreset = cellCount(matrix) / matrix.presets.length
  for (const id of matrix.presets) {
    for (let index = 0; index < perPreset; index++) {
      if (rows.length >= limit) return rows
      let stride = perPreset
      const changes = axes
        .map((axis) => {
          stride /= axis.values.length
          return `${axisLabel(axis)}: ${textOfValue(axis.values[Math.floor(index / stride) % axis.values.length])}`
        })
        .join(' · ')
      rows.push({ id, changes })
    }
  }
  return rows
}

export const outcomes = [
  'completed',
  'failed',
  'cancelled',
  'live',
  'refused',
  'missing',
  'unread',
] as const
export type Outcome = (typeof outcomes)[number]
export function cellState(
  cell: MatrixCell,
  statusOf: (run: string) => RunStatus | undefined
): Outcome {
  if (cell.refusal) return 'refused'
  if (!cell.run_id) return 'missing'
  const status = statusOf(cell.run_id)
  if (!status) return 'unread'
  if (status === 'completed' || status === 'failed' || status === 'cancelled') return status
  return 'live'
}

// What a launch still offers to do: how many of its runs are going, and
// how many cells could be launched again — refused at the launch, or whose
// run failed or was stopped. `statusOf` is how the run of a cell went;
// nothing, while it is not read.
export function cellCounts(
  cells: readonly MatrixCell[],
  statusOf: (run: string) => RunStatus | undefined
) {
  const counts = {
    completed: 0,
    failed: 0,
    cancelled: 0,
    live: 0,
    refused: 0,
    missing: 0,
    unread: 0,
  }
  for (const cell of cells) counts[cellState(cell, statusOf)]++
  return { ...counts, toRetry: counts.failed + counts.cancelled + counts.refused + counts.missing }
}

// A launch is read again while one of its runs goes or the status of a run
// was not read yet: right after the launch the run list does not hold them.
export function stillGoing(
  cells: readonly MatrixCell[],
  statusOf: (run: string) => RunStatus | undefined
) {
  const { live, unread } = cellCounts(cells, statusOf)
  return live + unread > 0
}

export function isNumericKind(kind: string | undefined) {
  return kind === 'int' || kind === 'float' || kind === 'size'
}
// A machine axis takes a machine per line, as a text one does.
export function axisValues(text: string, kind: string | undefined) {
  return text.split(isNumericKind(kind) ? ',' : '\n')
}
// What is wrong with one axis, if anything: no parameter chosen, a parameter
// another axis already varies, no values, or a value the parameter's kind
// does not take. `taken` names the parameters of the axes before it.
export type AxisProblem = 'input' | 'duplicate' | 'empty' | 'value'
export function axisProblem(
  axis: AxisRow,
  kind: string | undefined,
  taken: readonly string[] = []
): AxisProblem | undefined {
  if (!axis.input || !kind) return 'input'
  if (taken.includes(axis.input)) return 'duplicate'
  if (!axis.values.length) return 'empty'
  const bad = axis.values.some((value) => {
    if (!value.trim()) return true
    if (kind === 'machine') return parseMachine(value) === undefined
    if (!isNumericKind(kind)) return kind === 'bool' && value !== 'true' && value !== 'false'
    const n = Number(value)
    return !Number.isFinite(n) || (kind !== 'float' && !Number.isSafeInteger(n))
  })
  return bad ? 'value' : undefined
}

// The cells of a matrix as its grid: one row per preset, in the order the
// presets first appear, each row in the cells' own order.
export function gridRows<Cell>(cells: readonly Cell[], presetOf: (cell: Cell) => string) {
  const rows = new Map<string, Cell[]>()
  for (const cell of cells) {
    const preset = presetOf(cell)
    const row = rows.get(preset)
    if (row) row.push(cell)
    else rows.set(preset, [cell])
  }
  return [...rows]
}
