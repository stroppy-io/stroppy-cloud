import { api, unwrap } from '@api/client'
import type { Example, Paths, Schemas, Share } from '@api/types'
import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { keys } from './keys'

export type ShareSnapshot = Schemas['ShareSnapshot']
export type GrafanaSession = Schemas['GrafanaSession']
export type ExportFormat = 'md' | 'json' | 'csv' | 'pdf'

export type TenantPackRatingQuery =
  Paths['/api/v1/t/{slug}/packs/rating']['get']['parameters']['query']
export type PublicPackRatingQuery =
  Paths['/api/v1/public/packs/rating']['get']['parameters']['query']
export type ShareListQuery = NonNullable<
  Paths['/api/v1/t/{slug}/shares']['get']['parameters']['query']
>

// ---------------------------------------------------------------------------------------------

export const dashboardQueries = {
  get: (slug: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'dashboard'],
      queryFn: () => unwrap(api.GET('/api/v1/t/{slug}/dashboard', { params: { path: { slug } } })),
      refetchInterval: 15_000,
    }),
  // The server lists the account's machines every 15 minutes with the quotas.
  leaks: (slug: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'leaks'],
      queryFn: () => unwrap(api.GET('/api/v1/t/{slug}/leaks', { params: { path: { slug } } })),
      refetchInterval: 60_000,
    }),
}

// ---------------------------------------------------------------------------------------------

export function readTenantPackRating(
  slug: string,
  query: TenantPackRatingQuery,
  signal: AbortSignal
) {
  return unwrap(
    api.GET('/api/v1/t/{slug}/packs/rating', { params: { path: { slug }, query }, signal })
  )
}

export const ratingQueries = {
  packagePreview: (slug: string, query: Omit<TenantPackRatingQuery, 'limit' | 'cursor'>) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'packs', 'rating', 'preview', query],
      queryFn: ({ signal }) => readTenantPackRating(slug, { ...query, limit: 20 }, signal),
    }),
  // A system package line ranked over the runs every tenant published to the
  // global rating. 404 public_rating_not_found while the rating is switched off.
  public: (q: PublicPackRatingQuery) =>
    infiniteQueryOptions({
      queryKey: [...keys.public(), 'packs', 'rating', q],
      queryFn: ({ pageParam, signal }) =>
        unwrap(
          api.GET('/api/v1/public/packs/rating', {
            params: { query: { ...q, cursor: pageParam ?? undefined }, signal },
          })
        ),
      initialPageParam: '' as string,
      getNextPageParam: (last) => last.meta.next_cursor ?? undefined,
      retry: false,
    }),
  // The system lines that have published runs in the period — what the
  // public rating can show.
  publicRated: (period?: '7d' | '30d' | '90d' | '1y' | 'all') =>
    queryOptions({
      queryKey: [...keys.public(), 'packs', 'rated', period],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/public/packs/rated', {
            params: { query: period ? { period } : {} },
            signal,
          })
        ),
      retry: false,
    }),
  // The words of one system release (`stroppy/<name>@<version>`), by language.
  publicTexts: (name: string, version: string) =>
    queryOptions({
      queryKey: [...keys.public(), 'packs', 'texts', name, version],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/public/packs/texts', {
            params: { query: { name, version } },
            signal,
          })
        ),
      staleTime: Number.POSITIVE_INFINITY,
      retry: false,
    }),
}

// ---------------------------------------------------------------------------------------------

export const shareQueries = {
  list: (slug: string, q: ShareListQuery = {}) =>
    infiniteQueryOptions({
      queryKey: [...keys.t(slug), 'shares', 'list', q],
      queryFn: ({ pageParam }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/shares', {
            params: { path: { slug }, query: { ...q, cursor: pageParam ?? undefined, limit: 50 } },
          })
        ),
      initialPageParam: null as string | null,
      getNextPageParam: (last) => last.meta?.next_cursor ?? null,
    }),
  detail: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'shares', 'detail', id],
      queryFn: () =>
        unwrap(api.GET('/api/v1/t/{slug}/shares/{id}', { params: { path: { slug, id } } })),
    }),
}

export const shareMutations = {
  patch: (
    slug: string,
    id: string,
    body: { ttl?: string | null; scope?: Share['scope']; title?: string | null }
  ) =>
    unwrap(
      api.PATCH('/api/v1/t/{slug}/shares/{id}', {
        params: { path: { slug, id } },
        body: body as never,
      })
    ),
  revoke: (slug: string, id: string) =>
    unwrap(api.DELETE('/api/v1/t/{slug}/shares/{id}', { params: { path: { slug, id } } })),
  rebuild: (slug: string, id: string) =>
    unwrap(api.POST('/api/v1/t/{slug}/shares/{id}:rebuild', { params: { path: { slug, id } } })),
}

// ---------------------------------------------------------------------------------------------

export const publicQueries = {
  share: (token: string) =>
    queryOptions({
      queryKey: [...keys.public(), 'share', token],
      queryFn: () =>
        unwrap(api.GET('/api/v1/public/share/{token}', { params: { path: { token } } })),
      staleTime: 5 * 60_000,
      retry: false,
    }),
  shareMetricNames: (token: string, q: { start?: string; end?: string } = {}) =>
    queryOptions({
      queryKey: [...keys.public(), 'share', token, 'metricNames', q],
      queryFn: () =>
        unwrap(
          api.GET('/api/v1/public/share/{token}/metrics:names', {
            params: { path: { token }, query: q },
          })
        ),
      staleTime: 5 * 60_000,
    }),
  shareMetricSeries: (
    token: string,
    q: Paths['/api/v1/public/share/{token}/metrics:series']['get']['parameters']['query']
  ) =>
    queryOptions({
      queryKey: [...keys.public(), 'share', token, 'metricSeries', q],
      queryFn: () =>
        unwrap(
          api.GET('/api/v1/public/share/{token}/metrics:series', {
            params: { path: { token }, query: q },
          })
        ),
      staleTime: 5 * 60_000,
    }),
  grafanaSession: (token: string, enabled = true) =>
    queryOptions({
      queryKey: [...keys.public(), 'share', token, 'grafana'],
      queryFn: () =>
        unwrap(
          api.POST('/api/v1/public/share/{token}/grafana-session', { params: { path: { token } } })
        ),
      staleTime: 30 * 60_000,
      enabled,
    }),
}

export const publicMutations = {
  // Returns the raw body as text for every format; the caller turns it into a Blob download.
  export: async (token: string, format: ExportFormat): Promise<{ text: string; mime: string }> => {
    const { data, error, response } = await api.GET('/api/v1/public/share/{token}/export', {
      params: { path: { token }, query: { format } },
      parseAs: 'text',
    })
    if (error !== undefined || !response.ok) {
      const { toApiError } = await import('@api/errors')
      // parseAs 'text' hands the problem+json over as a string.
      let parsed: unknown = error
      if (typeof error === 'string') {
        try {
          parsed = JSON.parse(error)
        } catch {
          parsed = undefined
        }
      }
      throw await toApiError(response, parsed)
    }
    return {
      text: typeof data === 'string' ? data : JSON.stringify(data, null, 2),
      mime: response.headers.get('content-type') ?? 'text/plain',
    }
  },
}

// ---------------------------------------------------------------------------------------------

export const exampleQueries = {
  list: (q: { pack?: string } = {}) =>
    queryOptions({
      queryKey: [...keys.catalog(), 'examples', q],
      queryFn: () => unwrap(api.GET('/api/v1/catalog/examples', { params: { query: q } })),
      staleTime: Number.POSITIVE_INFINITY,
    }),
}

// An example of the gallery is a test of a shipped package: saved as a
// preset of the tenant or launched as it is.
export const exampleMutations = {
  clone: (slug: string, exampleId: Example['id'], name: string) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/examples/{exampleId}:clone', {
        params: { path: { slug, exampleId } },
        body: { name },
      })
    ),
  quickRun: (slug: string, exampleId: Example['id'], body: Schemas['ExampleRun'] = {}) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/examples/{exampleId}:quick-run', {
        params: { path: { slug, exampleId } },
        body,
      })
    ),
}

// ---------------------------------------------------------------------------------------------
// Provider profiles (read-only subset used by the dashboard and the examples quick-run modal).

export const providerQueries = {
  list: (slug: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'providers', 'list'],
      queryFn: () => unwrap(api.GET('/api/v1/t/{slug}/providers', { params: { path: { slug } } })),
    }),
  quotas: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'providers', 'quotas', id],
      queryFn: () =>
        unwrap(
          api.GET('/api/v1/t/{slug}/providers/{id}/quotas', { params: { path: { slug, id } } })
        ),
      staleTime: 60_000,
    }),
}
