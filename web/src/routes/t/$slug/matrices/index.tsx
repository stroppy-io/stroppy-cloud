import { presetQueries } from '@api/queries/presets'
import { MatrixListPage, matrixListSearchSchema } from '@components/matrices/MatrixListPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/matrices/')({
  validateSearch: matrixListSearchSchema,
  loader: ({ context, params }) =>
    context.queryClient.ensureQueryData(presetQueries.matrices(params.slug, undefined)),
  component: () => {
    const { slug } = Route.useParams()
    const { q } = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <MatrixListPage
        slug={slug}
        q={q}
        onSearchChange={(next) => void navigate({ search: { q: next }, replace: true })}
      />
    )
  },
})
