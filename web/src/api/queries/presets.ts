import { api, unwrap } from '@api/client'
import type { Schemas } from '@api/types'
import { queryOptions } from '@tanstack/react-query'
import { keys } from './keys'

export type Preset = Schemas['Preset']
export type PresetWrite = Schemas['PresetWrite']
export type Matrix = Schemas['PackMatrix']
export type MatrixWrite = Schemas['MatrixWrite']
export type MatrixLaunch = Schemas['PackMatrixLaunch']
export type MatrixCell = Schemas['PackMatrixCell']
export type MatrixRun = Schemas['PackMatrixRun']
export type MatrixCellComparison = Schemas['PackMatrixRunSummary']['cells'][number]
export type ResolvedTest = Schemas['PackResolvedTest']

const path = (slug: string) => ({ path: { slug } })

export const presetQueries = {
  list: (slug: string, q: string | undefined) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'presets', q ?? ''],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/presets', {
            params: { ...path(slug), query: { q, limit: 200 } },
            signal,
          })
        ),
      staleTime: 15_000,
    }),
  // The presets of one test, whatever release of it they name.
  ofTest: (slug: string, test: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'presets', 'test', test],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/presets', {
            params: { ...path(slug), query: { test, limit: 200 } },
            signal,
          })
        ),
      staleTime: 15_000,
    }),
  detail: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'presets', id],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/presets/{id}', { params: { path: { slug, id } }, signal })
        ),
      staleTime: Infinity,
    }),
  // What the launch of a saved preset would take: read on demand, never
  // from cache — admission changes with the cloud's quotas.
  validation: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'presets', id, 'validation'],
      queryFn: ({ signal }) =>
        unwrap(
          api.POST('/api/v1/t/{slug}/presets/{id}:validate', {
            params: { path: { slug, id } },
            signal,
          })
        ),
      staleTime: 0,
      gcTime: 0,
    }),
  // The test a preset names now, with its form: what the next launch pins.
  describe: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'presets', id, 'describe'],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/presets/{id}:describe', {
            params: { path: { slug, id } },
            signal,
          })
        ),
      staleTime: 60_000,
    }),
  // The preset as a portable document; an input the test's form marks
  // secret is not in it.
  export: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'presets', id, 'export'],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/presets/{id}:export', {
            params: { path: { slug, id } },
            signal,
          })
        ),
      staleTime: 0,
    }),
  // What differs between two presets, field by field.
  diff: (slug: string, id: string, against: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'presets', id, 'diff', against],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/presets/{id}:diff', {
            params: { path: { slug, id }, query: { against } },
            signal,
          })
        ),
      staleTime: 0,
    }),
  matrices: (slug: string, q: string | undefined) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'matrices', q ?? ''],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/matrices', {
            params: { ...path(slug), query: { q, limit: 200 } },
            signal,
          })
        ),
      staleTime: 15_000,
    }),
  matrix: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'matrices', id],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/matrices/{id}', { params: { path: { slug, id } }, signal })
        ),
      staleTime: Infinity,
    }),
  // The cells a matrix would launch, each checked against admission now.
  preview: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'matrices', id, 'preview'],
      queryFn: ({ signal }) =>
        unwrap(
          api.POST('/api/v1/t/{slug}/matrices/{id}:preview', {
            params: { path: { slug, id } },
            signal,
          })
        ),
      staleTime: 0,
      gcTime: 0,
    }),
  matrixRuns: (slug: string, q: string | undefined, limit = 100) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'matrix-runs', 'list', q ?? '', limit],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/matrix-runs', {
            params: { ...path(slug), query: { q, limit } },
            signal,
          })
        ),
      staleTime: 10_000,
    }),
  matrixRunSummary: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'matrix-runs', id, 'summary'],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/matrix-runs/{id}/summary', {
            params: { path: { slug, id } },
            signal,
          })
        ),
    }),
  matrixRun: (slug: string, id: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'matrix-runs', id],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/matrix-runs/{id}', {
            params: { path: { slug, id } },
            signal,
          })
        ),
      staleTime: Infinity,
    }),
}

// Mutations are plain requests; the caller owns the cache (the tenant's
// slice is invalidated after a change, as everywhere in the console).
export const presetMutations = {
  create: (slug: string, body: PresetWrite) =>
    unwrap(api.POST('/api/v1/t/{slug}/presets', { params: path(slug), body })),
  replace: (slug: string, id: string, body: PresetWrite) =>
    unwrap(api.PUT('/api/v1/t/{slug}/presets/{id}', { params: { path: { slug, id } }, body })),
  remove: (slug: string, id: string) =>
    unwrap(
      api.DELETE('/api/v1/t/{slug}/presets/{id}', {
        params: { path: { slug, id } },
      })
    ),
  importDocument: (slug: string, doc: Schemas['ExportDocument']) =>
    unwrap(api.POST('/api/v1/t/{slug}/presets:import', { params: path(slug), body: doc })),
  clone: (slug: string, id: string, name: string) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/presets/{id}:clone', {
        params: { path: { slug, id } },
        body: { name },
      })
    ),
  // A retry of the same launch returns the same run: the key is the launch.
  run: (slug: string, id: string, key: string) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/presets/{id}:run', {
        params: { path: { slug, id }, header: { 'Idempotency-Key': key } },
      })
    ),
  createMatrix: (slug: string, body: MatrixWrite) =>
    unwrap(api.POST('/api/v1/t/{slug}/matrices', { params: path(slug), body })),
  replaceMatrix: (slug: string, id: string, body: MatrixWrite) =>
    unwrap(api.PUT('/api/v1/t/{slug}/matrices/{id}', { params: { path: { slug, id } }, body })),
  removeMatrix: (slug: string, id: string) =>
    unwrap(
      api.DELETE('/api/v1/t/{slug}/matrices/{id}', {
        params: { path: { slug, id } },
      })
    ),
  shareMatrixRun: (slug: string, id: string, body: Schemas['ShareCreate']) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/matrix-runs/{id}:share', { params: { path: { slug, id } }, body })
    ),
  stopMatrixRun: (slug: string, id: string) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/matrix-runs/{id}:cancel', {
        params: { path: { slug, id } },
      })
    ),
  // A retry of the same request launches nothing new: the key is the retry.
  retryMatrixRun: (slug: string, id: string, key: string) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/matrix-runs/{id}:retry-failed', {
        params: { path: { slug, id }, header: { 'Idempotency-Key': key } },
      })
    ),
  runMatrix: (slug: string, id: string, key: string, body: MatrixLaunch) =>
    unwrap(
      api.POST('/api/v1/t/{slug}/matrices/{id}:run', {
        body,
        params: { path: { slug, id } },
        header: { 'Idempotency-Key': key },
      })
    ),
}
