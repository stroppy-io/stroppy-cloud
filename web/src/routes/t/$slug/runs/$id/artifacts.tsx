import { RunArtifactsTab } from '@components/runs/artifacts/RunArtifactsTab'
import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'

export const Route = createFileRoute('/t/$slug/runs/$id/artifacts')({
  validateSearch: z.object({ artifact: z.string().min(1).optional().catch(undefined) }),
  staticData: { crumb: 'runs.tabs.artifacts' },
  component: () => {
    const { id } = Route.useParams()
    const { artifact } = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <RunArtifactsTab
        id={id}
        artifact={artifact}
        clearArtifact={() =>
          void navigate({ search: (prev) => ({ ...prev, artifact: undefined }) })
        }
      />
    )
  },
})
