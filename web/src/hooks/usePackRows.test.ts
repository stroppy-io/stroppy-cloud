import type { Schemas } from '@api/types'
import { QueryClient, QueryObserver } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { packRowQueries } from './usePackRows'

type RenderedSet = Schemas['PackRenderedSet']

// The key of a list's cells names every run, so another list of runs is
// another query. Its columns are built from what it answers: while the
// new list loads, the list keeps what it had.
it('keeps the cells of a list while the cells of another list load', async () => {
  const client = new QueryClient()
  const [shown] = packRowQueries({ slug: 'acme' }, ['run-1'], 'en', false, false)
  const [next] = packRowQueries({ slug: 'acme' }, ['run-2', 'run-1'], 'en', false, false)
  const before: RenderedSet = { pages: {}, runs: {} }
  const after: RenderedSet = { pages: {}, runs: {} }
  let answer: (set: RenderedSet) => void = () => undefined
  const loading = new Promise<RenderedSet>((resolve) => {
    answer = resolve
  })

  const observer = new QueryObserver(client, { ...shown, queryFn: () => Promise.resolve(before) })
  const stop = observer.subscribe(vi.fn())
  await vi.waitFor(() => expect(observer.getCurrentResult().data).toBe(before))

  observer.setOptions({ ...next, queryFn: () => loading })

  expect(observer.getCurrentResult().data).toBe(before)
  expect(observer.getCurrentResult().isPlaceholderData).toBe(true)

  answer(after)
  await vi.waitFor(() => expect(observer.getCurrentResult().data).toBe(after))
  expect(observer.getCurrentResult().isPlaceholderData).toBe(false)

  stop()
})

it('reads the cells of live runs more often than the rest', () => {
  const live = packRowQueries({ slug: 'acme' }, ['run-1'], 'en', true, 30_000)[0]
  const finished = packRowQueries({ slug: 'acme' }, ['run-1'], 'en', false, 30_000)[0]

  expect(live.refetchInterval).toBe(10_000)
  expect(finished.refetchInterval).toBe(30_000)
})
