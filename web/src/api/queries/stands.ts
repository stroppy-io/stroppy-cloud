import { api, unwrap } from '@api/client'
import type { Schemas } from '@api/types'
import { queryOptions } from '@tanstack/react-query'
import { keys } from './keys'

export type Stand = Schemas['Stand']
export type StandMachine = Schemas['StandMachine']

const path = (slug: string) => ({ path: { slug } })

export const standQueries = {
  list: (slug: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'stands'],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/stands', {
            params: { ...path(slug), query: { limit: 200 } },
            signal,
          })
        ),
      staleTime: 15_000,
    }),
  detail: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'stands', id],
      queryFn: ({ signal }) =>
        unwrap(api.GET('/api/v1/t/{slug}/stands/{id}', { params: { path: { slug, id } }, signal })),
      staleTime: 15_000,
    }),
}

// Mutations are plain requests; the caller invalidates the tenant's slice.
export const standMutations = {
  create: (slug: string, body: Schemas['StandWrite']) =>
    unwrap(api.POST('/api/v1/t/{slug}/stands', { params: path(slug), body })),
  patch: (slug: string, id: string, body: Schemas['StandPatch']) =>
    unwrap(api.PATCH('/api/v1/t/{slug}/stands/{id}', { params: { path: { slug, id } }, body })),
  remove: (slug: string, id: string) =>
    unwrap(api.DELETE('/api/v1/t/{slug}/stands/{id}', { params: { path: { slug, id } } })),
  // Machines taken over ssh: the agent is installed on each in the
  // background; the answer is the run that does it.
  addMachines: (slug: string, id: string, body: Schemas['StandMachines']) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/stands/{id}/machines', {
        params: { path: { slug, id } },
        body,
      })
    ),
  // A test's stand deployed without running the test.
  deploy: (slug: string, id: string, body: Schemas['StandDeploy']) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/stands/{id}:deploy', {
        params: { path: { slug, id } },
        body,
      })
    ),
  // `forget` drops the record of what the stand is dirty with.
  release: (slug: string, id: string, forget: boolean) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/stands/{id}:release', {
        params: { path: { slug, id } },
        body: { forget },
      })
    ),
}
