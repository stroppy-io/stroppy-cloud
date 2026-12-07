import { presetQueries } from '@api/queries/presets'
import { MatrixPage } from '@components/matrices/MatrixPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/matrices/$id')({
  // `new` is the matrix not saved yet; anything else is read before the page.
  loader: ({ context, params }) =>
    params.id === 'new'
      ? undefined
      : context.queryClient.ensureQueryData(presetQueries.matrix(params.slug, params.id)),
  component: () => {
    const { slug, id } = Route.useParams()
    return <MatrixPage slug={slug} id={id} />
  },
})
