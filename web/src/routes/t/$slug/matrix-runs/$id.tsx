import { presetQueries } from '@api/queries/presets'
import { MatrixRunPage } from '@components/matrices/MatrixRunPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/matrix-runs/$id')({
  loader: ({ context, params }) =>
    context.queryClient.ensureQueryData(presetQueries.matrixRun(params.slug, params.id)),
  component: () => {
    const { slug, id } = Route.useParams()
    return <MatrixRunPage slug={slug} id={id} />
  },
})
