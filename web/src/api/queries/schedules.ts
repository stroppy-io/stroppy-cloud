import { api, unwrap } from '@api/client'
import type { Paths, Schemas } from '@api/types'
import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { keys } from './keys'

export type ScheduleListQuery = NonNullable<
  Paths['/api/v1/t/{slug}/schedules']['get']['parameters']['query']
>

export const scheduleQueries = {
  list: (slug: string, q: ScheduleListQuery = {}) =>
    infiniteQueryOptions({
      queryKey: [...keys.t(slug), 'schedules', 'list', q],
      queryFn: ({ pageParam }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/schedules', {
            params: { path: { slug }, query: { ...q, cursor: pageParam ?? undefined } },
          })
        ),
      initialPageParam: null as string | null,
      getNextPageParam: (last) => last.meta?.next_cursor ?? null,
    }),
  detail: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'schedules', 'detail', id],
      queryFn: () =>
        unwrap(api.GET('/api/v1/t/{slug}/schedules/{id}', { params: { path: { slug, id } } })),
    }),
  history: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'schedules', 'history', id],
      queryFn: () =>
        unwrap(
          api.GET('/api/v1/t/{slug}/schedules/{id}/history', {
            params: { path: { slug, id }, query: { limit: 100 } },
          })
        ),
    }),
}

export const scheduleMutations = {
  create: (slug: string, body: Schemas['ScheduleWrite']) =>
    unwrap(api.POST('/api/v1/t/{slug}/schedules', { params: { path: { slug } }, body })),
  patch: (slug: string, id: string, body: Schemas['SchedulePatch']) =>
    unwrap(api.PATCH('/api/v1/t/{slug}/schedules/{id}', { params: { path: { slug, id } }, body })),
  remove: (slug: string, id: string) =>
    unwrap(api.DELETE('/api/v1/t/{slug}/schedules/{id}', { params: { path: { slug, id } } })),
  pause: (slug: string, id: string) =>
    unwrap(api.POST('/api/v1/t/{slug}/schedules/{id}:pause', { params: { path: { slug, id } } })),
  resume: (slug: string, id: string) =>
    unwrap(api.POST('/api/v1/t/{slug}/schedules/{id}:resume', { params: { path: { slug, id } } })),
  runNow: (slug: string, id: string) =>
    unwrap(api.POST('/api/v1/t/{slug}/schedules/{id}:run-now', { params: { path: { slug, id } } })),
}
