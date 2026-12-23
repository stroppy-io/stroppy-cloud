import { expect, it } from 'vitest'
import { dashboardRatingTarget, rankLeaders } from './dashboard-ranking'

it('chooses the latest eligible test, not a failed or opted-out run', () => {
  const eligible = {
    status: 'completed',
    rating: { tenant: true, global: false },
    pack: { test: 'demo/x@0.1.2', title: { en: 'X' }, closure_sha256: 'test' },
  } as const
  expect(
    dashboardRatingTarget([
      { ...eligible, status: 'failed' },
      { ...eligible, rating: { tenant: false, global: false } },
      eligible,
      { ...eligible, pack: { ...eligible.pack, test: 'demo/other@1.0.0' } },
    ])
  ).toEqual({ owner: 'demo', name: 'x', line: '0.1.2' })
  expect(dashboardRatingTarget([{ ...eligible, pack: undefined }])).toBeUndefined()
})

it('shows leaders within their declared tables without sorting unrelated values', () => {
  expect(
    rankLeaders([
      { rank: 1, value: 22, unit: 'ms' },
      { rank: 2, value: 27, unit: 'ms' },
      { rank: 1, value: 42, unit: 'reqps' },
    ])
  ).toEqual([
    { rank: 1, value: 22, unit: 'ms' },
    { rank: 1, value: 42, unit: 'reqps' },
  ])
})
