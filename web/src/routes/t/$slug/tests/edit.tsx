import { packQueries } from '@api/queries/packs'
import { browseVersion } from '@components/packs/list-model'
import { editorSearchSchema, PackEditorPage } from '@components/packs/PackEditorPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/tests/edit')({
  validateSearch: editorSearchSchema,
  loaderDeps: ({ search }) => ({ search }),
  // The crumbs: the tenant, Tests, the test, then this version — the current page.
  loader: async ({ context, params, deps }) => {
    const { owner, name } = deps.search
    const detail = await context.queryClient.ensureQueryData(
      packQueries.detail(params.slug, owner, name)
    )
    return {
      crumb: deps.search.version ?? browseVersion(detail),
      crumbs: [{ label: `${owner}/${name}`, href: `/t/${params.slug}/tests/${owner}/${name}` }],
    }
  },
  component: () => {
    const { slug } = Route.useParams()
    const { owner, name, version } = Route.useSearch()
    return (
      <PackEditorPage section="tests" slug={slug} owner={owner} name={name} version={version} />
    )
  },
})
