import { standQueries } from '@api/queries/stands'
import { StandListPage, standListSearchSchema } from '@components/stands/StandPages'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/stands/')({
  validateSearch: standListSearchSchema,
  loader: ({ context, params }) =>
    context.queryClient.ensureQueryData(standQueries.list(params.slug)),
  component: () => {
    const { slug } = Route.useParams()
    const { q } = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <StandListPage
        slug={slug}
        q={q}
        onSearchChange={(next) => void navigate({ search: { q: next }, replace: true })}
      />
    )
  },
})
