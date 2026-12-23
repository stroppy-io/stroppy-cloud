import type { Run } from '@api/types'
import { wordIn } from './pack-texts'
import { parseTestAddress, testName } from './test-address'

export type TitledRun = Pick<Run, 'id' | 'stand_op' | 'pack'>
type TranslateOp = (key: `stands.opKind.${NonNullable<Run['stand_op']>['kind']}`) => string

// What a run is called: the test it runs, or what it does to a stand. A run
// has no name of its own.
export function runTitle(run: TitledRun, language: string, t: TranslateOp): string {
  if (run.stand_op) return `${t(`stands.opKind.${run.stand_op.kind}`)} · ${run.stand_op.stand}`
  if (!run.pack) return run.id.slice(0, 8)
  const at = parseTestAddress(run.pack.test)
  return wordIn(run.pack.title, language) || (at ? testName(at) : run.pack.test)
}
