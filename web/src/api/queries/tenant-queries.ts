import { api, unwrap } from '@api/client'
import type { Paths, Schemas } from '@api/types'
import { queryOptions } from '@tanstack/react-query'
import { keys } from './keys'

const path = (slug: string) => ({ path: { slug } })

// noQuery is the body of a request that is never sent: no measure, no query.
const noQuery: PackQuerySpec = { measure: '', aggregate: 'best', window: 'all' }

export type PackQuerySpec = Schemas['PackQuerySpec']
export type PackQuery = Schemas['PackQuery']
export type PackQueryMeasure = Schemas['PackQueryMeasure']
export type PackQueryResult = Schemas['PackQueryResult']
export type PackQueryCatalog = Schemas['PackQueryCatalog']
export type PackQueryLook =
  Paths['/api/v1/t/{slug}/queries:catalog']['post']['requestBody']['content']['application/json']
export type PackQueryWrite = Schemas['PackQueryWrite']

export const tenantQueryQueries = {
  // The measures the tenant's runs recorded.
  measures: (slug: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'queries', 'measures'],
      queryFn: ({ signal }) =>
        unwrap(api.GET('/api/v1/t/{slug}/queries:measures', { params: path(slug), signal })),
      staleTime: 30_000,
    }),
  // What a measure's rows offer: read anew, the runs change.
  catalog: (slug: string, look: PackQueryLook) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'queries', 'catalog', look],
      queryFn: ({ signal }) =>
        unwrap(
          api.POST('/api/v1/t/{slug}/queries:catalog', {
            params: path(slug),
            body: look,
            signal,
          })
        ),
      staleTime: 0,
    }),
  // The answer to a spec; asked only while a measure is chosen.
  execute: (slug: string, spec: PackQuerySpec | undefined) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'queries', 'execute', spec],
      queryFn: ({ signal }) =>
        unwrap(
          api.POST('/api/v1/t/{slug}/queries:execute', {
            params: path(slug),
            body: spec ?? noQuery,
            signal,
          })
        ),
      enabled: spec !== undefined,
      staleTime: 0,
    }),
  // The tenant's saved queries, newest first.
  list: (slug: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'queries', 'list'],
      queryFn: ({ signal }) =>
        unwrap(api.GET('/api/v1/t/{slug}/queries', { params: path(slug), signal })),
      staleTime: 15_000,
    }),
  saved: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'queries', 'saved', id],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/queries/{id}', { params: { path: { slug, id } }, signal })
        ),
      staleTime: Infinity,
    }),
}

// Mutations are plain requests; the caller invalidates the tenant's slice.
export const tenantQueryMutations = {
  save: (slug: string, body: PackQueryWrite, id?: string) =>
    id
      ? unwrap(api.PUT('/api/v1/t/{slug}/queries/{id}', { params: { path: { slug, id } }, body }))
      : unwrap(api.POST('/api/v1/t/{slug}/queries', { params: path(slug), body })),
  remove: (slug: string, id: string) =>
    unwrap(api.DELETE('/api/v1/t/{slug}/queries/{id}', { params: { path: { slug, id } } })),
}
