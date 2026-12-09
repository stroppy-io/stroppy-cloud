import type { Run, RunPhase } from '@api/types'
import { describe, expect, it } from 'vitest'
import { barPct, packStepPercent, phasePct, stageText } from './run-progress'

const phases: RunPhase[] = ['provisioning', 'deploying', 'workload', 'collecting', 'teardown']
const run = (over: Partial<Run>, pct?: number) =>
  ({
    status: 'running',
    phase: 'workload',
    summary: { phase_progress_pct: pct },
    ...over,
  }) as Run

describe('barPct', () => {
  it('fills the current phase within its own stretch', () => {
    expect(barPct(run({}, 50), phases)).toBe(50)
    expect(barPct(run({ phase: 'provisioning' }, 0), phases)).toBe(0)
  })

  it('never reaches the next phase while the current one runs over its plan', () => {
    expect(barPct(run({}, 100), phases)).toBeLessThan(60)
  })

  it('is full only for a completed run', () => {
    expect(barPct(run({ status: 'completed', phase: 'done' }), phases)).toBe(100)
    expect(barPct(run({ status: 'cancelled', phase: 'teardown' }, 0), phases)).toBe(80)
  })
})

describe('phasePct', () => {
  it("falls back to the server's percent", () => {
    expect(phasePct(run({ phase: 'deploying' }, 40))).toBe(40)
    expect(phasePct(run({}))).toBe(0)
  })

  it('prefers the measured share of the current package step', () => {
    const r = run({
      summary: {
        phase_progress_pct: 7,
        pack_step: { key: 'measure', started_at: new Date().toISOString(), ratio: 0.4 },
      },
    })
    expect(phasePct(r)).toBe(40)
  })
})

describe('stageText', () => {
  const t: Parameters<typeof stageText>[1] = (key, values) =>
    values?.step ? `${key}:${values.step}` : (values?.time ?? key)
  const since = '2026-10-16T13:55:32Z'
  const base = { status: 'running', phase: 'workload' } as Run

  it('shows progress for a live package step and stays silent for a terminal one', () => {
    const step = { key: 'measure', started_at: since, ratio: 0.4 }
    const packageRun = { ...base, summary: { pack_step: step } }
    expect(stageText(packageRun, t, Date.parse(since))).toBe(
      'runs.stage.step:measure · runs.progress'
    )
    expect(stageText({ ...packageRun, status: 'completed' }, t, Date.parse(since))).toBeUndefined()
  })

  it('does not estimate more than the full step duration when clocks differ', () => {
    const step = { key: 'measure', started_at: since, expected_ms: 60_000 }
    const packageRun = { ...base, summary: { pack_step: step } }
    expect(stageText(packageRun, t, Date.parse(since) - 5000)).toBe('runs.stage.step:measure · 1m')
  })

  it('shows the overrun of a step past its expected time', () => {
    const start = Date.parse(since)
    const r = {
      ...base,
      summary: {
        pack_step: {
          key: 'measure',
          started_at: since,
          expected_ms: 1000,
        },
      },
    }
    const withKeys: Parameters<typeof stageText>[1] = (key, values) =>
      values?.time ? `${key}:${values.time}` : t(key, values)
    expect(stageText(r, withKeys, start + 3000)).toBe(
      'runs.stage.step:measure · runs.list.overdue:2s'
    )
  })

  it('stays silent without an active step', () => {
    expect(stageText(base, t, Date.now())).toBeUndefined()
  })
})

it('packStepPercent clamps the measured ratio', () => {
  const r = run({
    summary: {
      pack_step: { key: 'measure', started_at: new Date().toISOString(), ratio: 1.4 },
    },
  })
  expect(packStepPercent(r)).toBe(100)
})
