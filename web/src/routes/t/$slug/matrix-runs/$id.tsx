import { presetQueries } from '@api/queries/presets'
import { MatrixRunPage } from '@components/matrices/MatrixRunPage'
import { outcomes } from '@components/matrices/matrix-model'
import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'

export const Route = createFileRoute('/t/$slug/matrix-runs/$id')({
  validateSearch: z.object({ state: z.enum(outcomes).optional().catch(undefined) }),
  loader: ({ context, params }) =>
    context.queryClient.ensureQueryData(presetQueries.matrixRun(params.slug, params.id)),
  component: () => {
    const { slug, id } = Route.useParams()
    const navigate = Route.useNavigate()
    return (
      <MatrixRunPage
        slug={slug}
        id={id}
        state={Route.useSearch().state}
        onState={(state) => void navigate({ search: { state }, replace: true })}
      />
    )
  },
})
