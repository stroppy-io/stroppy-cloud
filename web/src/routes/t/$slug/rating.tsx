import { RatingPage, ratingSearchSchema } from '@components/results/RatingPage'
import { createFileRoute, stripSearchParams } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/rating')({
  staticData: { crumb: 'nav.rating' },
  validateSearch: ratingSearchSchema,
  search: { middlewares: [stripSearchParams({ period: '30d' })] },
  component: () => {
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <RatingPage
        search={search}
        onSearchChange={(next) =>
          void navigate({ search: (prev) => ({ ...prev, ...next }), replace: true })
        }
      />
    )
  },
})
