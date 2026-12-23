import { api, unwrap } from '@api/client'
import type { Schemas } from '@api/types'
import { queryOptions } from '@tanstack/react-query'
import { keys } from './keys'

export type TestEntry = Schemas['TestEntry']

// The tests a tenant can run: the shared ones and its own, each with how the
// tenant used it. A release of a test, its files and words are `packQueries`:
// a test is published as a package is.
export const testQueries = {
  list: (slug: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'tests', 'list'],
      queryFn: ({ signal }) =>
        unwrap(api.GET('/api/v1/t/{slug}/tests', { params: { path: { slug } }, signal })),
      staleTime: 30_000,
    }),
  detail: (slug: string, owner: string, name: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'tests', 'detail', owner, name],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/tests/{owner}/{name}', {
            params: { path: { slug, owner, name } },
            signal,
          })
        ),
      staleTime: 30_000,
    }),
}
