import { api, unwrap } from '@api/client'
import type { Paths, Schemas } from '@api/types'
import { releaseTexts } from '@helpers/pack-texts'
import { mutationOptions, queryOptions } from '@tanstack/react-query'
import { keys } from './keys'

export type PackPackage = Schemas['PackPackage']
export type PackFiles = Schemas['PackFiles']
export type PackPublishResult = Schemas['PackPublishResult']
export type PublishFile = Schemas['PackPublishFile']

export const packQueries = {
  list: (slug: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'packs', 'list'],
      queryFn: () => unwrap(api.GET('/api/v1/t/{slug}/packs', { params: { path: { slug } } })),
      staleTime: 30_000,
    }),
  detail: (slug: string, owner: string, name: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'packs', 'detail', owner, name],
      queryFn: () =>
        unwrap(
          api.GET('/api/v1/t/{slug}/packs/{owner}/{name}', {
            params: { path: { slug, owner, name } },
          })
        ),
      staleTime: 30_000,
    }),
  release: (slug: string, owner: string, name: string, version: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'packs', 'release', owner, name, version],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/packs/{owner}/{name}/{version}', {
            params: { path: { slug, owner, name, version } },
            signal,
          })
        ),
      staleTime: 30_000,
    }),
  files: (slug: string, owner: string, name: string, version: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'packs', 'files', owner, name, version],
      queryFn: ({ signal }) =>
        unwrap(
          api.GET('/api/v1/t/{slug}/packs/{owner}/{name}/{version}/files', {
            params: { path: { slug, owner, name, version } },
            signal,
          })
        ),
      staleTime: 60_000,
    }),
  // The texts of one language of a release (undefined when it has no
  // dictionary); a release version is immutable, so is its answer.
  texts: (slug: string, owner: string, name: string, version: string, language: string) =>
    queryOptions({
      queryKey: [...keys.t(slug), 'packs', 'texts', owner, name, version, language],
      queryFn: async ({ signal }) => {
        const path = { slug, owner, name, version }
        const release = await unwrap(
          api.GET('/api/v1/t/{slug}/packs/{owner}/{name}/{version}', { params: { path }, signal })
        )
        if (!release.manifest.locales || !release.tests.length) return
        const files = await unwrap(
          api.GET('/api/v1/t/{slug}/packs/{owner}/{name}/{version}/files', {
            params: { path },
            signal,
          })
        )
        return releaseTexts(files.files, release.manifest.locales, language)
      },
      staleTime: Infinity,
    }),
}

export const packMutations = {
  publish: (slug: string) =>
    mutationOptions({
      mutationFn: (body: PublishBody) =>
        unwrap(api.POST('/api/v1/t/{slug}/packs:publish', { params: { path: { slug } }, body })),
      meta: { invalidate: [...keys.t(slug), 'packs'] },
    }),
  check: (slug: string) =>
    mutationOptions({
      mutationFn: (body: CheckBody) =>
        unwrap(api.POST('/api/v1/t/{slug}/packs:check', { params: { path: { slug } }, body })),
    }),
}

export type PublishBody =
  Paths['/api/v1/t/{slug}/packs:publish']['post']['requestBody']['content']['application/json']
export type CheckBody =
  Paths['/api/v1/t/{slug}/packs:check']['post']['requestBody']['content']['application/json']

// The same verbs outside React hooks: the pack editor's workbench runs
// them from VS Code commands, where no hook is in reach.
export const publishPack = (slug: string, body: PublishBody): Promise<PackPublishResult> =>
  unwrap(api.POST('/api/v1/t/{slug}/packs:publish', { params: { path: { slug } }, body }))

export const checkPack = (slug: string, body: CheckBody): Promise<PackPublishResult> =>
  unwrap(api.POST('/api/v1/t/{slug}/packs:check', { params: { path: { slug } }, body }))
