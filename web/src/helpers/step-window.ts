import type { RunOverview, Schemas } from '@api/types'

type Step = NonNullable<RunOverview['phases'][number]['steps']>[number]

// The projection reuses a step for retries: a running attempt can still
// carry the previous attempt's finish, and a pending one both timestamps.
export function stepWindow(
  step: Pick<Step, 'status' | 'started_at' | 'finished_at'>,
  terminal: boolean
) {
  if (!step.started_at || step.status === 'pending' || step.status === 'skipped') return
  const start = Date.parse(step.started_at)
  if (!Number.isFinite(start)) return
  const from = String(start)
  if (step.status === 'running') return terminal ? undefined : { from, to: 'now' }
  if (!step.finished_at) return
  const end = Date.parse(step.finished_at)
  if (end > start) return { from, to: String(end) }
}

export function stepWindows(
  steps: readonly Pick<Step, 'title' | 'status' | 'started_at' | 'finished_at'>[],
  terminal: boolean
) {
  return steps.flatMap((step) => {
    const window = stepWindow(step, terminal)
    return window ? [{ title: step.title, ...window }] : []
  })
}

export function packStepWindow(
  step: Pick<Schemas['PackRunStepWindow'], 'started_at' | 'finished_at'>,
  terminal: boolean
) {
  return stepWindow(
    { ...step, status: step.finished_at === undefined ? 'running' : 'completed' },
    terminal
  )
}

/** A package window's label: the step's words, then the run of it a name tells apart. */
export function packWindowLabel(step: { key: string; name?: string }, text?: string): string {
  const title = text ?? step.key
  return step.name ? `${title} · ${step.name}` : title
}

/** The window a failure at a step belongs to: the step's last window. */
export function failedWindowIndex(
  steps: readonly Pick<Schemas['PackRunStepWindow'], 'key'>[],
  failedStep: string | undefined
): number {
  for (let i = steps.length - 1; i >= 0; i--) if (steps[i]?.key === failedStep) return i
  return -1
}
