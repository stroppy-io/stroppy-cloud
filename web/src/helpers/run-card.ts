// What the run list shows of a package run, the same way for every package:
// the system under test, the load, the stand's machines, the test's score
// with its series and the stages of the run. Pure: the cells render it.
import type { Run, RunPhase, Schemas } from '@api/types'
import { testTexts } from '@helpers/pack-texts'
import { phasePct } from '@helpers/run-progress'

type TestCard = Schemas['PackTestCard']
type RunCard = Schemas['PackRunCard']
type Facet = Schemas['PackInputFacet']

export interface RunCards {
  // The card of each pinned test, by the address the server pins it under.
  tests: ReadonlyMap<string, TestCard>
  // What each run brings to its card, by run id.
  runs: ReadonlyMap<string, RunCard>
}

export const noRunCards: RunCards = { tests: new Map(), runs: new Map() }

// A server reads the cards of one request one run after another: small
// batches are read side by side, and the first rows fill first.
const cardBatchSize = 10

export function cardBatches(ids: readonly string[]): string[][] {
  return Array.from({ length: Math.ceil(ids.length / cardBatchSize) }, (_, i) =>
    ids.slice(i * cardBatchSize, (i + 1) * cardBatchSize)
  )
}

export function runCardsOf(...sets: readonly (Schemas['PackRunCards'] | undefined)[]): RunCards {
  return {
    tests: new Map(sets.flatMap((set) => Object.entries(set?.tests ?? {}))),
    runs: new Map(sets.flatMap((set) => Object.entries(set?.runs ?? {}))),
  }
}

// The card of a run and its test's; none for a run the server could not read.
export function cardOf(
  cards: RunCards,
  runId: string
): { run: RunCard; test: TestCard } | undefined {
  const run = cards.runs.get(runId)
  const test = run?.test === undefined ? undefined : cards.tests.get(run.test)
  return run && test && !run.unavailable ? { run, test } : undefined
}

export interface InputChip {
  key: string
  facet: Facet
  // The package's word for the input, else its key.
  label: string
  // The package's word for a choice's value, else the value as the run has it.
  value: string
}

// The chips of a run's inputs by facet, each list in the order the test
// declares its inputs. An input the run has no value for has no chip.
export function inputChips(
  card: TestCard,
  testKey: string,
  inputs: Readonly<Record<string, string>>,
  yesNo: (value: boolean) => string
): { system: InputChip[]; scale: InputChip[]; workload: InputChip[] } {
  const words = testTexts(new Map(Object.entries(card.texts)), testKey)
  const out = { system: [] as InputChip[], scale: [] as InputChip[], workload: [] as InputChip[] }
  for (const { input, facet } of card.facets) {
    const raw = inputs[input]
    if (raw === undefined || raw === '') continue
    const value =
      raw === 'true' || raw === 'false'
        ? yesNo(raw === 'true')
        : (words.get(`inputs.${input}.${raw}`) ?? raw)
    out[facet].push({ key: input, facet, label: words.get(`inputs.${input}`) ?? input, value })
  }
  return out
}

// The test's name in its package's words, else its key.
export function testTitle(card: TestCard, testKey: string): string {
  return card.texts[`tests.${testKey}`] ?? testKey
}

// The total of a score's series: the values of every frame added up at each
// moment, in time order. A series split by a label (a transaction kind) is
// drawn as its total.
export function seriesTotal(frames: Schemas['PackDataFrame'][] | undefined): {
  times: number[]
  values: number[]
} {
  const byTime = new Map<number, number>()
  for (const frame of frames ?? []) {
    const times = frame.fields.find((f) => f.type === 'time')?.values ?? []
    const values = frame.fields.find((f) => f.type === 'number')?.values ?? []
    times.forEach((at, i) => {
      const value = values[i]
      if (typeof at !== 'number' || typeof value !== 'number' || !Number.isFinite(value)) return
      byTime.set(at, (byTime.get(at) ?? 0) + value)
    })
  }
  const sorted = [...byTime.entries()].sort(([a], [b]) => a - b)
  return { times: sorted.map(([at]) => at), values: sorted.map(([, value]) => value) }
}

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
    const step = run.summary?.pack_step?.key
    current = BEFORE.length + Math.max(0, step === undefined ? 0 : steps.indexOf(step))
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
