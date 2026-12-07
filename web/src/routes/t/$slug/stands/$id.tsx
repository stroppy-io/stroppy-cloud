import { standQueries } from '@api/queries/stands'
import { StandPage } from '@components/stands/StandPages'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/stands/$id')({
  loader: ({ context, params }) =>
    context.queryClient.ensureQueryData(standQueries.detail(params.slug, params.id)),
  component: () => {
    const { slug, id } = Route.useParams()
    return <StandPage slug={slug} id={id} />
  },
})
