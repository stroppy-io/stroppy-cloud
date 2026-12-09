import { api } from '@api/client'
import type { RunStatus } from '@api/types'
import { queryOptions } from '@tanstack/react-query'
import { keys } from './keys'

export type SearchHit = {
  id: string
  title: string
  subtitle?: string
  status?: RunStatus
} & (
  | {
      group: 'runs' | 'presets' | 'matrices'
      location: {
        to: '/t/$slug/runs/$id' | '/t/$slug/presets/$id' | '/t/$slug/matrices/$id'
        params: { slug: string; id: string }
      }
    }
  | {
      group: 'packs'
      location: {
        to: '/t/$slug/packs/$owner/$name/$version'
        params: { slug: string; owner: string; name: string; version: string }
      }
    }
)

export function searchQuery(slug: string, q: string) {
  return queryOptions({
    queryKey: [...keys.t(slug), 'search', q],
    queryFn: ({ signal }) => searchAll(slug, q, signal),
    enabled: q.length >= 2,
    staleTime: 15_000,
  })
}

async function searchAll(slug: string, q: string, signal: AbortSignal): Promise<SearchHit[]> {
  const limit = 5
  const resources = { params: { path: { slug }, query: { q, limit } }, signal }
  const [runs, presets, matrices, packs] = await Promise.all([
    api.GET('/api/v1/t/{slug}/runs', {
      params: { path: { slug }, query: { search: q, limit } },
      signal,
    }),
    api.GET('/api/v1/t/{slug}/presets', resources),
    api.GET('/api/v1/t/{slug}/matrices', resources),
    api.GET('/api/v1/t/{slug}/packs', { params: { path: { slug } }, signal }),
  ])

  return [
    ...(runs.data?.data ?? []).map(
      (run): SearchHit => ({
        group: 'runs',
        id: run.id,
        title: run.name,
        subtitle: run.pack?.test,
        status: run.status,
        location: { to: '/t/$slug/runs/$id', params: { slug, id: run.id } },
      })
    ),
    ...(presets.data?.items ?? []).map(
      (preset): SearchHit => ({
        group: 'presets',
        id: preset.id,
        title: preset.name,
        subtitle: preset.test,
        location: { to: '/t/$slug/presets/$id', params: { slug, id: preset.id } },
      })
    ),
    ...(matrices.data?.items ?? []).map(
      (matrix): SearchHit => ({
        group: 'matrices',
        id: matrix.id,
        title: matrix.name,
        subtitle: matrix.description,
        location: { to: '/t/$slug/matrices/$id', params: { slug, id: matrix.id } },
      })
    ),
    ...(packs.data?.data ?? [])
      .filter(
        (pkg) => pkg.latest && `${pkg.owner}/${pkg.name}`.toLowerCase().includes(q.toLowerCase())
      )
      .slice(0, limit)
      .map(
        (pkg): SearchHit => ({
          group: 'packs',
          id: `${pkg.owner}/${pkg.name}`,
          title: `${pkg.owner}/${pkg.name}`,
          subtitle: pkg.description,
          location: {
            to: '/t/$slug/packs/$owner/$name/$version',
            params: { slug, owner: pkg.owner, name: pkg.name, version: pkg.latest },
          },
        })
      ),
  ]
}
