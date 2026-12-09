import type { Run, RunPhase } from '@api/types'
import { formatDuration } from '@helpers/format'
import { packWindowLabel } from '@helpers/step-window'

type StepProgressRun = Pick<Run, 'status' | 'summary'>
type TranslateStage = (
  key: 'runs.stage.step' | 'runs.progress' | 'runs.pack.stepRemaining' | 'runs.list.overdue',
  values?: { step?: string; pct?: number; time?: string }
) => string

function currentPackStep(run: StepProgressRun) {
  return run.status === 'running' || run.status === 'cancelling'
    ? run.summary?.pack_step
    : undefined
}

export function packStepPercent(run: StepProgressRun): number | undefined {
  const ratio = currentPackStep(run)?.ratio
  return ratio === undefined ? undefined : Math.min(100, Math.max(0, ratio * 100))
}

// phasePct is how far the current phase is: the current package step by its
// measured ratio, every other phase by the server's phase_progress_pct.
export function phasePct(run: Run): number {
  if (run.status === 'completed') return 100
  if (currentPackStep(run)) return packStepPercent(run) ?? run.summary?.phase_progress_pct ?? 0
  return run.summary?.phase_progress_pct ?? 0
}

// barPct places the fill under the phase labels: every phase owns an equal stretch of the bar and
// the current one fills only its own, so a long phase never reaches into the next label.
export function barPct(run: Run, phases: RunPhase[]): number {
  if (run.status === 'completed') return 100
  const current = phases.indexOf(run.phase)
  if (current < 0) return run.phase === 'done' ? 100 : 0
  const inPhase = Math.max(0, Math.min(0.99, phasePct(run) / 100))
  return ((current + inPhase) / phases.length) * 100
}

// stageText says what a running package step does ("Step · 45% · 21m to go").
// Undefined outside an active step of a live run.
export function stageText(
  run: StepProgressRun,
  t: TranslateStage,
  now: number
): string | undefined {
  if (run.status !== 'running' && run.status !== 'cancelling') return undefined
  const step = currentPackStep(run)
  if (!step) return undefined
  const parts = [t('runs.stage.step', { step: packWindowLabel(step) })]
  const pct = packStepPercent(run)
  if (pct !== undefined) parts.push(t('runs.progress', { pct: Math.round(pct) }))
  if (step.expected_ms) {
    const elapsed = Math.max(0, now - Date.parse(step.started_at))
    const remaining = step.expected_ms - elapsed
    if (remaining > 0)
      parts.push(t('runs.pack.stepRemaining', { time: formatDuration(remaining / 1000) }))
    else if (remaining <= -1000)
      parts.push(t('runs.list.overdue', { time: formatDuration(-remaining / 1000) }))
  }
  return parts.join(' · ')
}
