import { PackRunResultsTab } from '@components/runs/detail/PackRunResultsTab'
import { packResultsSearchSchema } from '@components/runs/detail/pack-run-view'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/runs/$id/results')({
  staticData: { crumb: 'runs.tabs.results' },
  validateSearch: packResultsSearchSchema,
  component: () => {
    const { id } = Route.useParams()
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <PackRunResultsTab
        id={id}
        search={search}
        onSearchChange={(next) =>
          void navigate({ search: (prev) => ({ ...prev, ...next }), replace: true })
        }
      />
    )
  },
})
