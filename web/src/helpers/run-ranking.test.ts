import { expect, it } from 'vitest'
import { representedRanks } from './run-ranking'

it('only assigns table positions to the run that represents the ranked entry', () => {
  const entries = [
    { run_id: 'other-run', rank: 1 },
    { run_id: 'this-run', rank: 2 },
    { run_id: 'this-run', rank: 1 },
  ]
  expect(representedRanks(entries, 'this-run').map((entry) => entry.rank)).toEqual([2, 1])
  expect(representedRanks(entries, 'not-a-representative')).toEqual([])
})
