import type { Schemas } from '@api/types'
import { type RatedRun, rankedPackageTest } from '@helpers/run-ranking'

const visibleLeaders = 5

export function dashboardRatingTarget(runs: readonly RatedRun[]) {
  for (const run of runs) {
    const test = rankedPackageTest(run)
    if (test) return test
  }
}

export function rankLeaders<Entry extends Pick<Schemas['PackRatingEntry'], 'rank'>>(
  entries: readonly Entry[]
): Entry[] {
  return entries.filter((entry) => entry.rank === 1).slice(0, visibleLeaders)
}
