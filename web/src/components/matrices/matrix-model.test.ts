import type { MatrixCell } from '@api/queries/presets'
import type { RunStatus } from '@api/types'
import { describe, expect, it } from 'vitest'
import {
  axisProblem,
  axisSummary,
  axisValues,
  cellCount,
  cellCounts,
  composition,
  emptyMatrix,
  formValuesOf,
  gridRows,
  MACHINE_AXIS,
  matrixBody,
  matrixRenderRuns,
  matrixStepTotal,
  outcomeOf,
  parseAxisValue,
  parseMachine,
  sharedKinds,
  stillGoing,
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
    ['invalid boolean remains invalid', 'yes', 'bool', 'yes'],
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
    const pack = { test: 'org/test@0.1.0', title: { en: 'Sample' }, closure_sha256: 'pinned' }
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
    expect(cellCounts(cells, statusOf)).toMatchObject({
      live: 1,
      completed: 1,
      failed: 1,
      cancelled: 1,
      refused: 1,
      toRetry: 3,
      missing: 0,
      unread: 0,
    })
  })
  it('separates unsubmitted cells from a status not yet read', () => {
    expect(
      cellCounts([...cells, { index: 5, preset_id: 'p', inputs: {} }], () => undefined)
    ).toMatchObject({ live: 0, unread: 4, missing: 1, toRetry: 2 })
  })
  it('keeps reading a launch while a run goes or its status was not read yet', () => {
    // Right after the launch the list does not have the cells' runs yet.
    expect(stillGoing(cells, () => undefined)).toBe(true)
    expect(stillGoing(cells, statusOf)).toBe(true)
    expect(stillGoing(cells, (run) => (run === 'running' ? 'completed' : statuses[run]))).toBe(
      false
    )
  })
})
it('previews only the requested prefix without building the product', () => {
  const m = {
    name: 'a',
    presets: ['x', 'y'],
    axes: [
      { input: 'a', values: [1, 2] },
      { input: 'b', values: [true, false] },
    ],
  }
  expect(composition(m, 3)).toEqual([
    { id: 'x', changes: 'a: 1 · b: true' },
    { id: 'x', changes: 'a: 1 · b: false' },
    { id: 'x', changes: 'a: 2 · b: true' },
  ])
  expect(composition({ ...m, axes: [] }, 4)).toEqual([
    { id: 'x', changes: '' },
    { id: 'y', changes: '' },
  ])
  expect(composition(emptyMatrix, 5)).toEqual([])
})
it('only offers compatible keys from all presets', () => {
  expect([
    ...sharedKinds([
      [
        { key: 'a', kind: 'int' },
        { key: 'b', kind: 'str' },
        { key: 'c', kind: 'bool' },
      ],
      [
        { key: 'a', kind: 'int' },
        { key: 'b', kind: 'int' },
      ],
    ]),
  ]).toEqual([['a', 'int']])
  expect([...sharedKinds([])]).toEqual([])
})

it('keeps numeric input editable while preparing each typed value', () => {
  const row = { input: 'warehouses', values: axisValues('2, 3, 7', 'int') }
  expect(row.values.join(',')).toBe('2, 3, 7')
  expect(matrixBody({ ...emptyMatrix, axes: [row] }, kinds).axes).toEqual([
    { input: 'warehouses', values: [2, 3, 7] },
  ])
  expect(axisProblem(row, 'int')).toBeUndefined()
  expect(axisValues('x,y\nsecond', 'str')).toEqual(['x,y', 'second'])
})
it.each(['2.5, 5', '1,,2', '3,abc', '100000000000000000000', '2,'])(
  'rejects incomplete integer list %s',
  (text) => {
    expect(axisProblem({ input: 'warehouses', values: axisValues(text, 'int') }, 'int')).toBe(
      'value'
    )
  }
)

describe('the grid of a matrix', () => {
  it('lays the cells out one row per preset, in the order the presets first appear', () => {
    const cells = [
      { preset: 'b', n: 0 },
      { preset: 'a', n: 1 },
      { preset: 'b', n: 2 },
    ]
    expect(gridRows(cells, (cell) => cell.preset)).toEqual([
      ['b', [cells[0], cells[2]]],
      ['a', [cells[1]]],
    ])
    expect(gridRows([], (cell: { preset: string }) => cell.preset)).toEqual([])
  })
})

it.each([
  ['no parameter', { input: '', values: [] }, undefined, 'input'],
  ['no values', { input: 'warehouses', values: [] }, 'int', 'empty'],
  ['a bool that is not one', { input: 'ha', values: ['yes'] }, 'bool', 'value'],
  ['a duplicate parameter', { input: 'warehouses', values: ['1'] }, 'int', 'duplicate'],
] as const)('says what is wrong with an axis: %s', (_, axis, kind, problem) => {
  const taken = problem === 'duplicate' ? ['warehouses'] : []
  expect(axisProblem({ input: axis.input, values: [...axis.values] }, kind, taken)).toBe(problem)
})

describe('the machine axis', () => {
  it.each([
    ['vCPU and RAM', '16/64', { vcpu: 16, ram_gb: 64 }],
    ['with a platform', ' 8 / 32 / highfreq-v3 ', { vcpu: 8, ram_gb: 32, platform: 'highfreq-v3' }],
    ['fractional RAM', '2/0.5', { vcpu: 2, ram_gb: 0.5 }],
    ['no RAM', '16', undefined],
    ['zero vCPU', '0/16', undefined],
    ['words', 'large', undefined],
  ])('reads %s', (_, text, want) => {
    expect(parseMachine(text)).toEqual(want)
  })

  it('goes to the API as a machine axis and comes back as typed', () => {
    const values = {
      ...emptyMatrix,
      name: 'by machine',
      presets: ['p'],
      axes: [
        { input: MACHINE_AXIS, values: ['8/32', '16/64/highfreq-v3'] },
        { input: 'warehouses', values: ['10'] },
      ],
    }
    const body = matrixBody(values, kinds)
    expect(body.axes).toEqual([
      {
        machine: true,
        values: [
          { vcpu: 8, ram_gb: 32 },
          { vcpu: 16, ram_gb: 64, platform: 'highfreq-v3' },
        ],
      },
      { input: 'warehouses', values: [10] },
    ])
    expect(formValuesOf(body).axes).toEqual(values.axes)
    expect(axisSummary(body)).toBe('vCPU/RAM: 8/32, 16/64/highfreq-v3 · warehouses: 10')
    expect(cellCount(body)).toBe(2)
  })

  it('names a machine it cannot read', () => {
    expect(axisProblem({ input: MACHINE_AXIS, values: ['8/32'] }, 'machine')).toBeUndefined()
    expect(axisProblem({ input: MACHINE_AXIS, values: ['8'] }, 'machine')).toBe('value')
  })
})
