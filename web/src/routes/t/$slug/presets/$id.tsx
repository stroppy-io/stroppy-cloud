import { presetQueries } from '@api/queries/presets'
import { PresetPage } from '@components/presets/PresetPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/presets/$id')({
  // `new` is the preset not saved yet; anything else is read before the page.
  loader: ({ context, params }) =>
    params.id === 'new'
      ? undefined
      : context.queryClient.ensureQueryData(presetQueries.detail(params.slug, params.id)),
  component: () => {
    const { slug, id } = Route.useParams()
    return <PresetPage slug={slug} id={id} />
  },
})
