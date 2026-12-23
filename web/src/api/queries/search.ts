import { api } from '@api/client'
import type { RunStatus } from '@api/types'
import { filterReleases } from '@helpers/pack-search'
import { wordIn } from '@helpers/pack-texts'
import { runTitle } from '@helpers/run-title'
import { i18n } from '@lib/i18n'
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
      group: 'tests'
      location: {
        to: '/t/$slug/tests/$owner/$name'
        params: { slug: string; owner: string; name: string }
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
  const [runs, presets, matrices, modules] = await Promise.all([
    api.GET('/api/v1/t/{slug}/runs', {
      params: { path: { slug }, query: { search: q, limit } },
      signal,
    }),
    api.GET('/api/v1/t/{slug}/presets', resources),
    api.GET('/api/v1/t/{slug}/matrices', resources),
    api.GET('/api/v1/t/{slug}/packs', { params: { path: { slug } }, signal }),
  ])

  const found = filterReleases(modules.data?.data ?? [], q).filter((module) => module.latest)

  return [
    ...(runs.data?.data ?? []).map(
      (run): SearchHit => ({
        group: 'runs',
        id: run.id,
        title: runTitle(run, i18n.language, i18n.t),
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
    ...found
      .filter((module) => module.kind === 'test')
      .slice(0, limit)
      .map(
        ({ owner, name, title }): SearchHit => ({
          group: 'tests',
          id: `${owner}/${name}`,
          title: wordIn(title, i18n.language) || `${owner}/${name}`,
          subtitle: `${owner}/${name}`,
          location: { to: '/t/$slug/tests/$owner/$name', params: { slug, owner, name } },
        })
      ),
    ...found
      .filter((module) => module.kind === 'package')
      .slice(0, limit)
      .map(
        ({ owner, name, title, latest }): SearchHit => ({
          group: 'packs',
          id: `${owner}/${name}`,
          title: wordIn(title, i18n.language) || `${owner}/${name}`,
          subtitle: `${owner}/${name}`,
          location: {
            to: '/t/$slug/packs/$owner/$name/$version',
            params: { slug, owner, name, version: latest },
          },
        })
      ),
  ]
}
