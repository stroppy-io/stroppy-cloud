import { describe, expect, it } from 'vitest'
import { type PackRatingEntry, packRatingTables } from './pack-rating-model'

const entry: PackRatingEntry = {
  table_id: 'first',
  rank: 1,
  pack: 'stroppy/x@0.1.0',
  test: 'run',
  key: 'top',
  measure: 'score',
  aggregate: 'best',
  unit: 'reqps',
  better: 'higher',
  value: 42,
  median: 40,
  runs: 3,
  last_run_at: '2026-12-04T12:00:00Z',
  run_id: 'one',
  run_at: '2026-12-04T12:00:00Z',
  origin: 'provisioned',
  labels: {},
  compare: {},
  partition: {},
}

describe('pack rating tables', () => {
  it('keeps separate leaderboards despite identical visible values and joins pages by id', () => {
    const separate = { ...entry, table_id: 'second', run_id: 'two' }
    const nextPage = { ...entry, rank: 2, pack: 'stroppy/x@0.2.0', run_id: 'three' }
    expect(packRatingTables([entry, separate, nextPage])).toEqual([
      ['first', [entry, nextPage]],
      ['second', [separate]],
    ])
  })
})
