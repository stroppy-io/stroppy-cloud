import type { Run } from '@api/types'
import { describe, expect, it } from 'vitest'
import { machinesOf, roleShape, runStages, scoreDelta } from './run-card'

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

  it('names the part of the running step', () => {
    const stages = runStages(
      live({
        summary: {
          pack_step: { key: 'load', name: '4 streams', started_at: '2026-01-01T00:00:00Z' },
        },
      }),
      ['load', 'benchmark'],
      phaseWord,
      stepWord
    )
    expect(stages.labels[stages.current]).toBe('step:load · 4 streams')
    expect(stages.labels[stages.current + 1]).toBe('step:benchmark')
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
          components: [],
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
