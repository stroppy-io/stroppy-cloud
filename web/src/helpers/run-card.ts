// What the run list works out beside the card the server sends with a run:
// the change of the score, the stages of a live run and the machines of its
// stand. Pure: the cells render it.
import type { Run, RunPhase } from '@api/types'
import { phasePct } from '@helpers/run-progress'
import { packWindowLabel } from '@helpers/step-window'

// Within this share two scores are the same: a smaller difference is noise.
export const SAME_SCORE_PCT = 1

export type ScoreTrend = 'better' | 'worse' | 'same'

// How a score compares with the previous one: the change in percent and
// whether it is better, by the measure's own direction.
export function scoreDelta(
  value: number,
  previous: number,
  better: 'higher' | 'lower'
): { pct: number; trend: ScoreTrend } | undefined {
  if (previous === 0) return undefined
  const pct = ((value - previous) / Math.abs(previous)) * 100
  if (Math.abs(pct) < SAME_SCORE_PCT) return { pct, trend: 'same' }
  const up = pct > 0
  return { pct, trend: up === (better === 'higher') ? 'better' : 'worse' }
}

// The phases of a run before and after its test's steps.
const BEFORE: RunPhase[] = ['provisioning', 'deploying']
const AFTER: RunPhase[] = ['collecting', 'teardown']

export interface RunStages {
  stages: number
  current: number
  pct: number
  labels: string[]
}

// The stages of a live run: the platform's phases, the workload drawn as the
// test's steps in the order the test declares them. The current stage is the
// run's phase, or in the workload the step the run is in.
export function runStages(
  run: Run,
  steps: readonly string[],
  phaseWord: (phase: RunPhase) => string,
  stepWord: (step: string) => string
): RunStages {
  const middle = steps.length > 0 ? steps.map(stepWord) : [phaseWord('workload')]
  const labels = [...BEFORE.map(phaseWord), ...middle, ...AFTER.map(phaseWord)]
  let current: number
  if (run.phase === 'workload') {
    const step = run.summary?.pack_step
    current = BEFORE.length + Math.max(0, step === undefined ? 0 : steps.indexOf(step.key))
    // The running step is named with the part of it a run is at.
    if (step) labels[current] = packWindowLabel(step, labels[current])
  } else if (BEFORE.includes(run.phase)) {
    current = BEFORE.indexOf(run.phase)
  } else if (AFTER.includes(run.phase)) {
    current = BEFORE.length + middle.length + AFTER.indexOf(run.phase)
  } else {
    current = 0
  }
  return { stages: labels.length, current, pct: phasePct(run), labels }
}

export interface RoleMachines {
  role: string
  count: number
  vcpu?: number
  ramGb?: number
}

// The machines of a run by role and their totals, as the launch ordered them.
export function machinesOf(run: Pick<Run, 'pack_spec'>): {
  roles: RoleMachines[]
  count: number
  vcpu: number
  ramGb: number
} {
  const roles = (run.pack_spec?.topology?.roles ?? []).map((r) => {
    const order = run.pack_spec?.machines?.[r.key]
    return {
      role: r.key,
      count: r.count,
      vcpu: r.vcpu ?? order?.vcpu,
      ramGb: r.ram_gb ?? order?.ram_gb,
    }
  })
  return {
    roles,
    count: roles.reduce((n, r) => n + r.count, 0),
    vcpu: roles.reduce((n, r) => n + r.count * (r.vcpu ?? 0), 0),
    ramGb: roles.reduce((n, r) => n + r.count * (r.ramGb ?? 0), 0),
  }
}

// A role's machines as the stand line writes them: `3×8/32`, `8/32` for one,
// `×3` when the run kept no sizes.
export function roleShape(role: { count: number; vcpu?: number; ramGb?: number }): string {
  const size = role.vcpu === undefined ? '' : `${role.vcpu}/${role.ramGb ?? '?'}`
  if (role.count <= 1) return size
  return size ? `${role.count}×${size}` : `×${role.count}`
}
