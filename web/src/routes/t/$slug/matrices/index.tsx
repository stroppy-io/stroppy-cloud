import { presetQueries } from '@api/queries/presets'
import { MatrixListPage, matrixListSearchSchema } from '@components/matrices/MatrixListPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/matrices/')({
  validateSearch: matrixListSearchSchema,
  loader: ({ context, params }) =>
    context.queryClient.ensureQueryData(presetQueries.matrices(params.slug, undefined)),
  component: () => {
    const { slug } = Route.useParams()
    const { q, view } = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <MatrixListPage
        slug={slug}
        history={view === 'history'}
        onHistory={(history) =>
          void navigate({ search: { view: history ? 'history' : undefined } })
        }
        q={q}
        onSearchChange={(next) => void navigate({ search: { view, q: next }, replace: true })}
      />
    )
  },
})
