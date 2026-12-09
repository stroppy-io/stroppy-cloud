import type { Run, RunPhase } from '@api/types'
import { describe, expect, it } from 'vitest'
import { barPct, phasePct, stageText } from './run-progress'

const phases: RunPhase[] = ['provisioning', 'deploying', 'workload', 'collecting', 'teardown']
const run = (over: Partial<Run>, phasePct?: number) =>
  ({
    status: 'running',
    phase: 'workload',
    summary: { phase_progress_pct: phasePct },
    ...over,
  }) as Run

describe('barPct', () => {
  it('fills the current phase within its own stretch', () => {
    expect(barPct(run({}, 50), phases, 0)).toBe(50)
    expect(barPct(run({ phase: 'provisioning' }, 0), phases, 0)).toBe(0)
  })

  it('never reaches the next phase while the current one runs over its plan', () => {
    expect(barPct(run({}, 100), phases, 0)).toBeLessThan(60)
  })

  it('is full only for a completed run', () => {
    expect(barPct(run({ status: 'completed', phase: 'done' }), phases, 0)).toBe(100)
    expect(barPct(run({ status: 'cancelled', phase: 'teardown' }, 0), phases, 0)).toBe(80)
  })
})

describe('phasePct', () => {
  const from = Date.parse('2026-10-16T16:00:00Z')
  const planned = (over: Partial<Run['summary']>) =>
    ({
      status: 'running',
      phase: 'workload',
      summary: {
        phase_progress_pct: 7,
        workload_from: '2026-10-16T16:00:00Z',
        expected_finish_at: '2026-10-16T16:10:00Z',
        ...over,
      },
    }) as Run
  it('counts the workload between the anchors at any instant', () => {
    expect(phasePct(planned({}), from + 150_000)).toBe(25)
    expect(phasePct(planned({}), from + 151_000)).toBeCloseTo(25.17, 1)
    expect(phasePct(planned({}), from + 20 * 60_000)).toBe(100)
  })
  it("falls back to the server's percent without a plan", () => {
    expect(phasePct(planned({ expected_finish_at: undefined }), from)).toBe(7)
    expect(phasePct(run({ phase: 'deploying' }, 40), from)).toBe(40)
  })
})

describe('stageText', () => {
  const t: Parameters<typeof stageText>[1] = (key, values) =>
    values?.step ? `${key}:${values.step}` : (values?.time ?? key)
  const since = '2026-10-16T13:55:32Z'
  const base = { status: 'running', phase: 'workload' } as Run
  it('says the data is being prepared, with the step and how long', () => {
    const r = {
      ...base,
      summary: { stage: { kind: 'preparing', step: 'validate_population', since } },
    } as Run
    expect(stageText(r, t, new Date(since).getTime() + 21 * 60_000)).toBe(
      'runs.stage.preparing · runs.stage.step:validate_population · 21m'
    )
  })
  it('shows progress for a live package step but ignores a stale step on a terminal run', () => {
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

  it('freezes elapsed time during pause and shows an overrun based on active time', () => {
    const start = Date.parse(since)
    const r = {
      ...base,
      summary: {
        pack_step: {
          key: 'measure',
          started_at: since,
          expected_ms: 1000,
          active_since_ms: start + 4000,
          paused_at_ms: start + 7000,
        },
      },
    }
    const withKeys: Parameters<typeof stageText>[1] = (key, values) =>
      values?.time ? `${key}:${values.time}` : t(key, values)
    expect(stageText(r, withKeys, start + 60_000)).toBe(
      'runs.stage.step:measure · runs.pack.stepPaused · runs.list.overdue:2s'
    )
  })

  it('uses measured package progress rather than the legacy workload clock', () => {
    const now = Date.parse(since)
    const r = {
      ...base,
      summary: {
        pack_step: { key: 'measure', started_at: since, ratio: 0.4 },
        workload_from: new Date(now - 300_000).toISOString(),
        expected_finish_at: new Date(now + 300_000).toISOString(),
      },
    }
    expect(phasePct(r, now)).toBe(40)
  })

  it('stays silent under load or without a stage', () => {
    const r = {
      ...base,
      summary: { stage: { kind: 'load', step: 'validate_population', since } },
    } as Run
    expect(stageText(r, t, Date.now())).toBeUndefined()
    expect(stageText(base, t, Date.now())).toBeUndefined()
  })
})
