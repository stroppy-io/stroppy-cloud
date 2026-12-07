import { packQueries } from '@api/queries/packs'
import { browseVersion } from '@components/packs/list-model'
import { editorSearchSchema, PackEditorPage } from '@components/packs/PackEditorPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/packs/edit')({
  validateSearch: editorSearchSchema,
  loaderDeps: ({ search }) => ({ search }),
  // The crumbs: the tenant, Packages, the package (back to the list, filtered
  // to it), then this version — the current page.
  loader: async ({ context, params, deps }) => {
    const { owner, name } = deps.search
    const detail = await context.queryClient.ensureQueryData(
      packQueries.detail(params.slug, owner, name)
    )
    const version = deps.search.version ?? browseVersion(detail)
    return {
      crumb: version,
      crumbs: [
        {
          label: `${owner}/${name}`,
          href: `/t/${params.slug}/packs?q=${encodeURIComponent(`${owner}/${name}`)}`,
        },
      ],
    }
  },
  component: () => {
    const { slug } = Route.useParams()
    const { owner, name, version } = Route.useSearch()
    return <PackEditorPage slug={slug} owner={owner} name={name} version={version} />
  },
})
