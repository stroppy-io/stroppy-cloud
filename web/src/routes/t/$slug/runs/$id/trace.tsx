import { RunTraceTab, runTraceSearchSchema } from '@components/runs/trace/RunTraceTab'
import { createFileRoute, stripSearchParams } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/runs/$id/trace')({
  staticData: { crumb: 'runs.tabs.trace' },
  validateSearch: runTraceSearchSchema,
  search: { middlewares: [stripSearchParams({ service: '', q: '' })] },
  component: () => {
    const { id } = Route.useParams()
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <RunTraceTab
        id={id}
        search={search}
        onSearchChange={(next) =>
          void navigate({ search: (prev) => ({ ...prev, ...next }), replace: true })
        }
      />
    )
  },
})
