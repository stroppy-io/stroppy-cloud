import { runQueries } from '@api/queries/runs'
import { packResultsSearchSchema } from '@components/runs/detail/pack-run-view'
import { RunOverviewTab } from '@components/runs/overview/RunOverviewTab'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/runs/$id/')({
  validateSearch: packResultsSearchSchema,
  loader: ({ context, params }) =>
    context.queryClient.ensureQueryData(runQueries.overview(params.slug, params.id)),
  component: () => {
    const { id } = Route.useParams()
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <RunOverviewTab
        id={id}
        search={search}
        onSearchChange={(next) =>
          void navigate({ search: (prev) => ({ ...prev, ...next }), replace: true })
        }
      />
    )
  },
})
