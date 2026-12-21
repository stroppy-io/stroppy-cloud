import type { Run, Schemas } from '@api/types'
import { describe, expect, it } from 'vitest'
import {
  cardBatches,
  cardOf,
  inputChips,
  machinesOf,
  roleShape,
  runCardsOf,
  runStages,
  scoreDelta,
  seriesTotal,
  testTitle,
} from './run-card'

const card: Schemas['PackTestCard'] = {
  texts: {
    'tests.tpcds': 'TPC-DS on a LakeHouse',
    'inputs.storage': 'S3 storage',
    'inputs.storage.minio': 'MinIO',
    'inputs.scale_factor': 'Scale factor',
    'tpcds/inputs.catalog': 'Catalog',
    'other/inputs.catalog': 'Not this test',
  },
  facets: [
    { input: 'storage', facet: 'system' },
    { input: 'scale_factor', facet: 'scale' },
    { input: 'streams', facet: 'workload' },
    { input: 'catalog', facet: 'system' },
    { input: 'tls', facet: 'system' },
  ],
  steps: ['load', 'benchmark'],
}
const yesNo = (v: boolean) => (v ? 'yes' : 'no')

describe('inputChips', () => {
  it('keeps the declared order within a facet and words keys and values', () => {
    const chips = inputChips(
      card,
      'tpcds',
      { storage: 'minio', scale_factor: '100', streams: '4', catalog: 'lakekeeper', tls: 'true' },
      yesNo
    )
    expect(chips.system).toEqual([
      { key: 'storage', facet: 'system', label: 'S3 storage', value: 'MinIO' },
      { key: 'catalog', facet: 'system', label: 'Catalog', value: 'lakekeeper' },
      { key: 'tls', facet: 'system', label: 'tls', value: 'yes' },
    ])
    expect(chips.scale).toEqual([
      { key: 'scale_factor', facet: 'scale', label: 'Scale factor', value: '100' },
    ])
    expect(chips.workload).toEqual([
      { key: 'streams', facet: 'workload', label: 'streams', value: '4' },
    ])
  })

  it.each([
    ['missing', {}],
    ['empty', { storage: '' }],
  ])('leaves out an input the run has no value for (%s)', (_name, inputs) => {
    expect(inputChips(card, 'tpcds', inputs, yesNo).system).toEqual([])
  })
})

describe('testTitle', () => {
  it.each([
    ['tpcds', 'TPC-DS on a LakeHouse'],
    ['tpch', 'tpch'],
  ])('%s', (key, title) => expect(testTitle(card, key)).toBe(title))
})

const frame = (times: number[], values: unknown[]): Schemas['PackDataFrame'] => ({
  fields: [
    { name: 'time', type: 'time', values: times },
    { name: 'v', type: 'number', values },
  ],
})

describe('seriesTotal', () => {
  it('adds the frames up at each moment, in time order', () => {
    expect(seriesTotal([frame([2, 1], [20, 10]), frame([1, 2], [1, 2])])).toEqual({
      times: [1, 2],
      values: [11, 22],
    })
  })

  it('skips points without a number', () => {
    expect(seriesTotal([frame([1, 2, 3], [1, null, Number.NaN])])).toEqual({
      times: [1],
      values: [1],
    })
  })

  it('is empty without frames', () => {
    expect(seriesTotal(undefined)).toEqual({ times: [], values: [] })
  })
})

describe('scoreDelta', () => {
  it.each([
    ['higher is better, up', 110, 100, 'higher', 'better'],
    ['higher is better, down', 90, 100, 'higher', 'worse'],
    ['lower is better, down', 90, 100, 'lower', 'better'],
    ['lower is better, up', 110, 100, 'lower', 'worse'],
    ['within the noise', 100.5, 100, 'higher', 'same'],
  ] as const)('%s', (_name, value, previous, better, trend) => {
    expect(scoreDelta(value, previous, better)?.trend).toBe(trend)
  })

  it('has no change against a zero', () => {
    expect(scoreDelta(1, 0, 'higher')).toBeUndefined()
  })
})

const live = (over: Partial<Run>) =>
  ({ status: 'running', phase: 'workload', summary: { phase_progress_pct: 40 }, ...over }) as Run
const phaseWord = (p: string) => `phase:${p}`
const stepWord = (s: string) => `step:${s}`

describe('runStages', () => {
  it('draws the workload as the test steps and stands on the running one', () => {
    const stages = runStages(
      live({
        summary: {
          pack_step: { key: 'benchmark', started_at: '2026-01-01T00:00:00Z', ratio: 0.5 },
        },
      }),
      ['load', 'benchmark'],
      phaseWord,
      stepWord
    )
    expect(stages.labels).toEqual([
      'phase:provisioning',
      'phase:deploying',
      'step:load',
      'step:benchmark',
      'phase:collecting',
      'phase:teardown',
    ])
    expect(stages.current).toBe(3)
    expect(stages.pct).toBe(50)
  })

  it.each([
    ['provisioning', 0],
    ['deploying', 1],
    ['collecting', 4],
    ['teardown', 5],
  ] as const)('stands on the platform phase %s', (phase, current) => {
    expect(runStages(live({ phase }), ['load', 'benchmark'], phaseWord, stepWord).current).toBe(
      current
    )
  })

  it('draws a test without steps as one workload stage', () => {
    const stages = runStages(live({}), [], phaseWord, stepWord)
    expect(stages.labels).toContain('phase:workload')
    expect(stages.current).toBe(2)
  })
})

describe('machinesOf', () => {
  it('counts the machines of every role as the launch ordered them', () => {
    const run = {
      pack_spec: {
        inputs: {},
        machines: { runner: { vcpu: 8, ram_gb: 16 } },
        topology: {
          roles: [
            { key: 'db', count: 3, created: 3, vcpu: 16, ram_gb: 64 },
            { key: 'runner', count: 1, created: 1 },
          ],
          services: [],
          resources: [],
          links: [],
        },
      },
    } satisfies Pick<Run, 'pack_spec'>
    expect(machinesOf(run)).toEqual({
      roles: [
        { role: 'db', count: 3, vcpu: 16, ramGb: 64 },
        { role: 'runner', count: 1, vcpu: 8, ramGb: 16 },
      ],
      count: 4,
      vcpu: 56,
      ramGb: 208,
    })
  })

  it('has none without a topology', () => {
    expect(machinesOf({}).count).toBe(0)
  })
})

describe('cardOf', () => {
  const cards = runCardsOf({
    tests: { 't@v0/1.0.0/x': card },
    runs: { a: { test: 't@v0/1.0.0/x' }, b: { test: 't@v0/1.0.0/x', unavailable: true } },
  })

  it.each([
    ['a readable run', 'a', true],
    ['an unavailable run', 'b', false],
    ['an unknown run', 'c', false],
  ])('%s', (_name, id, found) => {
    expect(cardOf(cards, id) !== undefined).toBe(found)
  })
})

describe('cardBatches', () => {
  it.each([
    ['no runs', 0, []],
    ['one batch', 3, [3]],
    ['a full batch and the rest', 23, [10, 10, 3]],
  ])('%s', (_, count, sizes) => {
    const ids = Array.from({ length: count }, (_, i) => `r${i}`)
    const batches = cardBatches(ids)
    expect(batches.map((b) => b.length)).toEqual(sizes)
    expect(batches.flat()).toEqual(ids)
  })
})

describe('roleShape', () => {
  it.each([
    ['several sized machines', { count: 3, vcpu: 8, ramGb: 32 }, '3×8/32'],
    ['one sized machine', { count: 1, vcpu: 8, ramGb: 32 }, '8/32'],
    ['several without sizes', { count: 3 }, '×3'],
    ['one without a size', { count: 1 }, ''],
  ])('%s', (_, role, want) => {
    expect(roleShape(role)).toBe(want)
  })
})
