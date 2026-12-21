import { api, unwrap } from '@api/client'
import type { Paths, Schemas } from '@api/types'
import { queryOptions } from '@tanstack/react-query'
import { keys } from './keys'

type PagePath = '/api/v1/t/{slug}/runs/{id}/pages/{surface}:render'
export type PackRunSurface = Paths[PagePath]['post']['parameters']['path']['surface']
export type PackListSurface = Schemas['PackRenderSetRequest']['surface']

export const packRunQueries = {
  // What the stand of a launch's test asks it to give, on these inputs and
  // with the machines it gives so far. Side-effect free, so a query.
  // Keyed by the request's JSON text: forms rebuild the object every render.
  roles: (slug: string, body: Schemas['PackRunInput']) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'packRoles', JSON.stringify(body)],
      queryFn: ({ signal }) =>
        unwrap(
          api.POST('/api/v1/t/{slug}/runs:roles', { params: { path: { slug } }, body, signal })
        ),
      enabled: body.test !== '',
      retry: false,
    }),
  page: (
    slug: string,
    id: string,
    surface: PackRunSurface,
    body: Schemas['PackRenderRequest'],
    terminal: boolean
  ) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'packPage', id, surface, terminal, body],
      queryFn: ({ signal }) =>
        unwrap(
          api.POST('/api/v1/t/{slug}/runs/{id}/pages/{surface}:render', {
            params: { path: { slug, id, surface } },
            body,
            signal,
          })
        ),
    }),
  // The run list's cards of many runs: the card once per pinned test, the
  // score's series, the previous comparable run and the failure per run.
  cards: (
    slug: string,
    runs: readonly string[],
    locale: Schemas['PackCardsRequest']['locale'],
    live: boolean
  ) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'packCards', live, locale, ...runs],
      queryFn: ({ signal }) =>
        unwrap(
          api.POST('/api/v1/t/{slug}/runs:cards', {
            params: { path: { slug } },
            body: { runs: [...runs], locale },
            signal,
          })
        ),
    }),
  // One list surface of many runs: the page once per pinned test, the frames
  // per run. The key names every run, so a list of other runs is another query.
  set: (
    slug: string,
    runs: readonly string[],
    locale: Schemas['PackRenderRequest']['locale'],
    live: boolean,
    surface: PackListSurface = 'row'
  ) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'packRows', surface, live, locale, ...runs],
      queryFn: ({ signal }) =>
        unwrap(
          api.POST('/api/v1/t/{slug}/runs:render', {
            params: { path: { slug } },
            body: { runs: [...runs], surface, locale },
            signal,
          })
        ),
    }),
  // The platform's run list: the cells of the package runs among the given
  // ids, of any tenant.
  adminSet: (
    runs: readonly string[],
    locale: Schemas['PackRenderRequest']['locale'],
    live: boolean
  ) =>
    queryOptions({
      queryKey: [...keys.admin(), 'runs', 'packRows', live, locale, ...runs],
      queryFn: ({ signal }) =>
        unwrap(
          api.POST('/api/v1/admin/runs:render', {
            body: { runs: [...runs], surface: 'row', locale },
            signal,
          })
        ),
    }),
  // The compare pages of a set of runs: the page once per pinned test, what
  // each run brings to it.
  compare: (
    slug: string,
    runs: readonly string[],
    locale: Schemas['PackRenderRequest']['locale']
  ) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'packCompare', locale, ...runs],
      queryFn: ({ signal }) =>
        unwrap(
          api.POST('/api/v1/t/{slug}/compare:render', {
            params: { path: { slug } },
            body: { runs: [...runs], locale },
            signal,
          })
        ),
    }),
  timeline: (slug: string, id: string, terminal: boolean) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'packTimeline', id, terminal],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/runs/{id}/timeline', {
            params: { path: { slug, id } },
            signal,
          })
        ),
    }),
}

export const packRunMutations = {
  validate: (slug: string, body: Schemas['PackRunInput'], signal?: AbortSignal) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/runs:validate', { params: { path: { slug } }, body, signal })
    ),
  launch: (slug: string, body: Schemas['PackRunInput'], key: string) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/runs', {
        params: { path: { slug }, header: { 'Idempotency-Key': key } },
        body,
      })
    ),
}
