import type { MatrixCell } from '@api/queries/presets'
import type { RunStatus } from '@api/types'
import { describe, expect, it } from 'vitest'
import {
  axisSummary,
  cellCount,
  cellCounts,
  emptyMatrix,
  formValuesOf,
  matrixBody,
  matrixRenderRuns,
  matrixStepTotal,
  outcomeOf,
  parseAxisValue,
  textOfValue,
} from './matrix-model'

const kinds = new Map([
  ['warehouses', 'int'],
  ['version', 'str'],
  ['ha', 'bool'],
])

describe('a typed value of an axis', () => {
  it.each([
    ['an int', ' 12 ', 'int', 12],
    ['an int that is not one', 'twelve', 'int', 'twelve'],
    ['a float', '1.5', 'float', 1.5],
    ['a string that looks like a number', '17', 'str', '17'],
    ['a true boolean', 'true', 'bool', true],
    ['anything else for a boolean', 'yes', 'bool', false],
    ['JSON of an unknown input', '{"a":1}', undefined, { a: 1 }],
    ['a number of an unknown input', '3', undefined, 3],
    ['text of an unknown input', 'primary', undefined, 'primary'],
  ])('reads %s', (_name, text, kind, want) => {
    expect(parseAxisValue(text, kind)).toEqual(want)
  })

  it('comes back as text to edit by', () => {
    expect(textOfValue(17)).toBe('17')
    expect(textOfValue('17')).toBe('17')
    expect(textOfValue(true)).toBe('true')
    expect(textOfValue({ a: 1 })).toBe('{"a":1}')
  })
})

describe('a matrix body', () => {
  it('takes the axes that are filled in, with values read by the input kind', () => {
    const body = matrixBody(
      {
        ...emptyMatrix,
        name: ' sizes  ',
        description: '  ',
        presets: ['p1', 'p2'],
        axes: [
          { input: 'warehouses', values: ['10', '20', ''] },
          { input: ' version', values: ['17'] },
          { input: 'ha', values: ['true'] },
          { input: '', values: ['1'] },
          { input: 'count', values: ['', ''] },
        ],
      },
      kinds
    )
    expect(body).toEqual({
      name: 'sizes',
      presets: ['p1', 'p2'],
      axes: [
        { input: 'warehouses', values: [10, 20] },
        { input: 'version', values: ['17'] },
        { input: 'ha', values: [true] },
      ],
    })
  })

  it('is edited back from what is stored', () => {
    const stored = {
      name: 'sizes',
      presets: ['p1'],
      axes: [{ input: 'warehouses', values: [10, 20] }],
    }
    expect(formValuesOf(stored)).toEqual({
      name: 'sizes',
      description: '',
      presets: ['p1'],
      axes: [{ input: 'warehouses', values: ['10', '20'] }],
    })
  })

  it('counts its cells and names its axes', () => {
    const stored = {
      name: 'sizes',
      presets: ['p1', 'p2'],
      axes: [
        { input: 'warehouses', values: [10, 20, 30] },
        { input: 'version', values: ['17'] },
      ],
    }
    expect(cellCount(stored)).toBe(6)
    expect(axisSummary(stored)).toBe('warehouses: 10, 20, 30 · version: 17')
    expect(axisSummary({ name: 'x', presets: [], axes: [] })).toBe('')
  })
})

describe('declarative matrix rows', () => {
  it('renders only current, observed package runs in matrix cell order', () => {
    const pack = { test: 'org/test@0.1.0/sample', closure_sha256: 'pinned' }
    const first = { id: 'first', pack }
    const second = { id: 'second', pack }
    const runs = new Map([
      ['previous-attempt', { id: 'previous-attempt', pack }],
      [second.id, second],
      ['refused-run', { id: 'refused-run', pack }],
      [first.id, first],
    ])
    const cells: MatrixCell[] = [
      { index: 0, preset_id: 'p', inputs: {}, run_id: first.id },
      { index: 1, preset_id: 'p', inputs: {}, run_id: 'refused-run', refusal: 'forbidden' },
      { index: 2, preset_id: 'p', inputs: {}, run_id: 'not-observed' },
      { index: 3, preset_id: 'p', inputs: {}, run_id: second.id },
    ]
    expect(matrixRenderRuns(cells, runs)).toEqual([first, second])
  })
})

describe('planned matrix work', () => {
  const cell = { index: 0, preset_id: 'p', inputs: {}, expected_ms: 1000 }

  it('adds step time without assuming parallelism', () => {
    expect(matrixStepTotal([cell, { ...cell, index: 1, expected_ms: 3000 }])).toBe(4000)
  })

  it('does not report a total when a cell has no estimate or cannot start', () => {
    expect(matrixStepTotal([])).toBeUndefined()
    expect(matrixStepTotal([cell, { ...cell, expected_ms: undefined }])).toBeUndefined()
    expect(matrixStepTotal([cell, { ...cell, refusal: 'pack_start_refused' }])).toBeUndefined()
  })
})

describe('a cell', () => {
  it.each([
    [
      'refused',
      { index: 0, preset_id: 'p1', inputs: {}, refusal: 'pack_start_refused' },
      { kind: 'refused', reason: 'pack_start_refused' },
    ],
    [
      'launched',
      { index: 0, preset_id: 'p1', inputs: {}, run_id: 'r1' },
      { kind: 'ready', run: 'r1' },
    ],
    [
      'ready to launch',
      { index: 0, preset_id: 'p1', inputs: {} },
      { kind: 'ready', run: undefined },
    ],
  ])('is %s', (_name, cell, want) => {
    expect(outcomeOf(cell)).toEqual(want)
  })
})

describe('what a launch still offers to do', () => {
  const cells: MatrixCell[] = [
    { index: 0, preset_id: 'p1', inputs: {}, run_id: 'running' },
    { index: 1, preset_id: 'p1', inputs: {}, run_id: 'done' },
    { index: 2, preset_id: 'p1', inputs: {}, run_id: 'failed' },
    { index: 3, preset_id: 'p1', inputs: {}, run_id: 'stopped' },
    { index: 4, preset_id: 'p1', inputs: {}, refusal: 'pack_start_refused' },
  ]
  const statuses: Record<string, RunStatus> = {
    running: 'running',
    done: 'completed',
    failed: 'failed',
    stopped: 'cancelled',
  }
  const statusOf = (run: string) => statuses[run]

  it('counts the runs that go and the cells to launch again', () => {
    expect(cellCounts(cells, statusOf)).toEqual({ live: 1, toRetry: 3 })
  })

  it('keeps a run whose status is not read yet as going', () => {
    expect(cellCounts(cells, () => undefined)).toEqual({ live: 4, toRetry: 1 })
  })
})
