import { api, unwrap } from '@api/client'
import { toApiError } from '@api/errors'
import { readPromRange } from '@api/prom-range'
import type { LogPage, Paths, RunMetrics, Schemas } from '@api/types'
import { sortChronological } from '@helpers/log-lines'
import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { keys } from './keys'

export type RerunBody = NonNullable<
  Paths['/api/v1/t/{slug}/runs/{id}:rerun']['post']['requestBody']
>['content']['application/json']
export type RunListQuery = NonNullable<Paths['/api/v1/t/{slug}/runs']['get']['parameters']['query']>
export type LogQuery = NonNullable<
  Paths['/api/v1/t/{slug}/runs/{id}/logs']['get']['parameters']['query']
>
export type MetricNamesQuery = NonNullable<
  Paths['/api/v1/t/{slug}/runs/{id}/metrics:names']['get']['parameters']['query']
>
export type MetricSeriesQuery =
  Paths['/api/v1/t/{slug}/runs/{id}/metrics:series']['get']['parameters']['query']
export type TraceQuery = NonNullable<
  Paths['/api/v1/t/{slug}/runs/{id}/trace']['get']['parameters']['query']
>

export type ShareComparisonRequest =
  Paths['/api/v1/t/{slug}/compare:share']['post']['requestBody']['content']['application/json']

export const metricExplorerKey = (slug: string, id: string) =>
  [...keys.t(slug), 'runs', 'metricExplorer', id] as const

export const runQueries = {
  list: (slug: string, q: RunListQuery = {}) =>
    infiniteQueryOptions({
      queryKey: [...keys.t(slug), 'runs', 'list', q],
      queryFn: ({ pageParam }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/runs', {
            params: { path: { slug }, query: { ...q, cursor: pageParam ?? undefined } },
          })
        ),
      initialPageParam: null as string | null,
      getNextPageParam: (last) => last.meta?.next_cursor ?? null,
    }),
  facets: (slug: string, q: RunListQuery = {}) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'facets', q],
      queryFn: () =>
        unwrap(
          api.GET('/api/v1/t/{slug}/runs:facets', { params: { path: { slug }, query: q as never } })
        ),
    }),
  detail: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'detail', id],
      queryFn: () =>
        unwrap(api.GET('/api/v1/t/{slug}/runs/{id}', { params: { path: { slug, id } } })),
    }),
  overview: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'overview', id],
      queryFn: () =>
        unwrap(api.GET('/api/v1/t/{slug}/runs/{id}/overview', { params: { path: { slug, id } } })),
    }),
  tree: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'tree', id],
      queryFn: () =>
        unwrap(api.GET('/api/v1/t/{slug}/runs/{id}/tree', { params: { path: { slug, id } } })),
    }),
  events: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'events', id],
      queryFn: () =>
        unwrap(
          api.GET('/api/v1/t/{slug}/runs/{id}/events', {
            params: { path: { slug, id }, query: { limit: 200 } },
          })
        ),
    }),
  logs: (slug: string, id: string, q: LogQuery = {}) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'logs', id, q],
      queryFn: () =>
        unwrap(
          api.GET('/api/v1/t/{slug}/runs/{id}/logs', { params: { path: { slug, id }, query: q } })
        ),
    }),
  // The Logs tab buffer under a filter set: the newest page (tail), or — with `anchor` (a line
  // `seq` from a deep link) — the page ending at that line plus a page of context after it.
  // Paging and the live tail write into this same key.
  logBuffer: (slug: string, id: string, q: LogQuery, anchor?: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'logBuffer', id, q, anchor ?? null],
      queryFn: async (): Promise<LogPage> => {
        const fetchPage = (extra: LogQuery) =>
          unwrap(
            api.GET('/api/v1/t/{slug}/runs/{id}/logs', {
              params: { path: { slug, id }, query: { ...q, ...extra } },
            })
          )
        const limit = q.limit ?? 200
        if (!anchor) {
          const tail = await fetchPage({ direction: 'older', limit })
          return { ...tail, data: sortChronological(tail.data) }
        }
        const before = await fetchPage({ cursor: anchor, direction: 'older', limit })
        // The cursor may be exclusive on either side: continue from what we actually got so
        // the anchored line itself lands in the buffer.
        const from = before.newer ?? anchor
        const after = await fetchPage({
          cursor: from,
          direction: 'newer',
          limit: Math.max(50, Math.floor(limit / 2)),
        })
        const seen = new Set(before.data.map((l) => l.seq))
        return {
          data: sortChronological([...before.data, ...after.data.filter((l) => !seen.has(l.seq))]),
          older: before.older,
          newer: after.newer ?? before.newer,
          truncated: before.truncated,
        }
      },
      staleTime: Number.POSITIVE_INFINITY,
      refetchOnWindowFocus: false,
    }),
  logFacets: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'logFacets', id],
      queryFn: () =>
        unwrap(
          api.GET('/api/v1/t/{slug}/runs/{id}/logs:facets', { params: { path: { slug, id } } })
        ),
    }),
  metricNames: (slug: string, id: string, q: MetricNamesQuery = {}) =>
    queryOptions({
      queryKey: [...metricExplorerKey(slug, id), 'names', q],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/runs/{id}/metrics:names', {
            params: { path: { slug, id }, query: q },
            signal,
          })
        ),
    }),
  metricSeries: (slug: string, id: string, q: MetricSeriesQuery) =>
    queryOptions({
      queryKey: [...metricExplorerKey(slug, id), 'series', q],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/runs/{id}/metrics:series', {
            params: { path: { slug, id }, query: q },
            signal,
          })
        ),
    }),
  artifacts: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'artifacts', id],
      queryFn: () =>
        unwrap(api.GET('/api/v1/t/{slug}/runs/{id}/artifacts', { params: { path: { slug, id } } })),
    }),
  // A text artifact's body (network snapshots): read once, it never changes.
  artifactText: (slug: string, id: string, artifactId: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'artifactText', id, artifactId],
      queryFn: async () => {
        const { data, error, response } = await api.GET(
          '/api/v1/t/{slug}/runs/{id}/artifacts/{artifactId}',
          { params: { path: { slug, id, artifactId } }, parseAs: 'text' }
        )
        if (error !== undefined || !response.ok) {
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
        return typeof data === 'string' ? data : ''
      },
      staleTime: Number.POSITIVE_INFINITY,
    }),
  grafanaSession: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'grafana', id],
      queryFn: () =>
        unwrap(
          api.POST('/api/v1/t/{slug}/runs/{id}/grafana-session', { params: { path: { slug, id } } })
        ),
      staleTime: 30 * 60_000,
    }),
  trace: (slug: string, id: string, q: TraceQuery) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'runs', 'trace', id, q],
      queryFn: () =>
        unwrap(
          api.GET('/api/v1/t/{slug}/runs/{id}/trace', { params: { path: { slug, id }, query: q } })
        ),
    }),
  compare: (slug: string, body: Schemas['CompareRequest']) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'compare', body],
      queryFn: ({ signal }) =>
        unwrap(api.POST('/api/v1/t/{slug}/compare', { params: { path: { slug } }, body, signal })),
      enabled: body.run_ids.length >= 2,
    }),
}

export const runMutations = {
  patch: (slug: string, id: string, body: Schemas['RunPatch']) =>
    unwrap(api.PATCH('/api/v1/t/{slug}/runs/{id}', { params: { path: { slug, id } }, body })),
  remove: (slug: string, id: string) =>
    unwrap(api.DELETE('/api/v1/t/{slug}/runs/{id}', { params: { path: { slug, id } } })),
  cancel: (slug: string, id: string) =>
    unwrap(api.POST('/api/v1/t/{slug}/runs/{id}:cancel', { params: { path: { slug, id } } })),
  keepExtend: (slug: string, id: string, duration: string) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/runs/{id}:keep-extend', {
        params: { path: { slug, id } },
        body: { duration },
      })
    ),
  keepRelease: (slug: string, id: string) =>
    unwrap(api.POST('/api/v1/t/{slug}/runs/{id}:keep-release', { params: { path: { slug, id } } })),
  rerun: (slug: string, id: string, body: RerunBody = {}) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/runs/{id}:rerun', {
        params: { path: { slug, id } },
        body,
      })
    ),
  share: (slug: string, id: string, body: Schemas['ShareCreate']) =>
    unwrap(api.POST('/api/v1/t/{slug}/runs/{id}:share', { params: { path: { slug, id } }, body })),
  shareComparison: (slug: string, body: ShareComparisonRequest) =>
    unwrap(api.POST('/api/v1/t/{slug}/compare:share', { params: { path: { slug } }, body })),
  logsRaw: (
    slug: string,
    id: string,
    body: { query: string; start?: string; end?: string; limit?: number }
  ) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/runs/{id}/logs:raw', { params: { path: { slug, id } }, body })
    ),
  metricsRaw: async (
    slug: string,
    id: string,
    body: Paths['/api/v1/t/{slug}/runs/{id}/metrics:raw']['post']['requestBody']['content']['application/json'],
    displayWindow: RunMetrics['window']
  ) => {
    const raw = await unwrap(
      api.POST('/api/v1/t/{slug}/runs/{id}/metrics:raw', { params: { path: { slug, id } }, body })
    )
    return readPromRange(raw, displayWindow, { start: body.start, end: body.end })
  },
  // The artifact's bytes, for a browser download.
  artifactBlob: (slug: string, id: string, artifactId: string) =>
    unwrap(
      api.GET('/api/v1/t/{slug}/runs/{id}/artifacts/{artifactId}', {
        params: { path: { slug, id, artifactId } },
        parseAs: 'blob',
      })
    ),
  export: (slug: string, id: string, format: 'json' | 'md' | 'pdf' | 'csv') =>
    unwrap(
      api.GET('/api/v1/t/{slug}/runs/{id}/export', {
        params: { path: { slug, id }, query: { format } as never },
      })
    ),
  favorite: (
    slug: string,
    kind: 'run' | 'database' | 'workload' | 'test' | 'suite' | 'schedule',
    id: string,
    on: boolean
  ) =>
    on
      ? unwrap(
          api.PUT('/api/v1/t/{slug}/favorites/{kind}/{id}', {
            params: { path: { slug, kind, id } },
          })
        )
      : unwrap(
          api.DELETE('/api/v1/t/{slug}/favorites/{kind}/{id}', {
            params: { path: { slug, kind, id } },
          })
        ),
}
