import { packQueries } from '@api/queries/packs'
import { PackListPage, packListSearchSchema } from '@components/packs/PackListPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/packs/')({
  validateSearch: packListSearchSchema,
  loader: ({ context, params }) =>
    context.queryClient.ensureQueryData(packQueries.list(params.slug)),
  component: () => {
    const { slug } = Route.useParams()
    const { q } = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <PackListPage
        slug={slug}
        q={q}
        onSearchChange={(next) => void navigate({ search: { q: next }, replace: true })}
      />
    )
  },
})
