import type { ProgressSource, Schemas } from '@api/types'

type NativeProgress = Schemas['NativeProgress']

// activeSources are the activities stroppy is working on right now, in a
// stable order (step, then worker), so the panel does not jump between
// samples. Finished sources are dropped.
export function activeSources(np: NativeProgress | undefined): ProgressSource[] {
  return (np?.sources ?? [])
    .filter((s) => s.active)
    .sort((a, b) => sourceKey(a).localeCompare(sourceKey(b)))
}

// sourceRatio is one activity's completed share, 0..1, or undefined when its
// total is unknown or zero (no meaningful bar to draw).
export function sourceRatio(s: ProgressSource): number | undefined {
  if (s.total === undefined || s.total <= 0) return undefined
  return Math.max(0, Math.min(1, s.current / s.total))
}

function sourceKey(s: ProgressSource): string {
  return `${s.step}/${s.worker ?? 0}/${s.unit}/${s.activity ?? ''}`
}
