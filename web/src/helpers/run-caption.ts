import type { Run } from '@api/types'

type CaptionRun = Pick<Run, 'name' | 'status_reason' | 'stand_op' | 'pack'>
type TranslateOp = (key: `stands.opKind.${NonNullable<Run['stand_op']>['kind']}`) => string

// runCaption is the line under a finished run's name in a list: why it
// ended badly, else what it is — the stand operation it performed, or the
// pinned test when the run carries another name.
export function runCaption(run: CaptionRun, t: TranslateOp): string | undefined {
  if (run.status_reason) return run.status_reason
  if (run.stand_op) {
    const op = t(`stands.opKind.${run.stand_op.kind}`)
    // The run is named after its stand unless someone renamed it.
    return run.stand_op.stand === run.name ? op : `${op} · ${run.stand_op.stand}`
  }
  if (run.pack && run.pack.test !== run.name) return run.pack.test
  return undefined
}
