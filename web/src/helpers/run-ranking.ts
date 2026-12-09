import type { Run, Schemas } from '@api/types'
import { parseTestAddress } from './test-address'

export type RatedRun = Pick<Run, 'status' | 'rating' | 'pack'>

export function rankedPackageTest(run: RatedRun) {
  if (run.status === 'completed' && run.rating?.tenant && run.pack) {
    return parseTestAddress(run.pack.test)
  }
}

export function representedRanks<Entry extends Pick<Schemas['PackRatingEntry'], 'run_id'>>(
  entries: readonly Entry[],
  runId: string
): Entry[] {
  return entries.filter((entry) => entry.run_id === runId)
}
