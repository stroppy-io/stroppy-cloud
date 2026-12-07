import { presetQueries } from '@api/queries/presets'
import { PresetListPage, presetListSearchSchema } from '@components/presets/PresetListPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/presets/')({
  validateSearch: presetListSearchSchema,
  loader: ({ context, params }) =>
    context.queryClient.ensureQueryData(presetQueries.list(params.slug, undefined)),
  component: () => {
    const { slug } = Route.useParams()
    const { q } = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <PresetListPage
        slug={slug}
        q={q}
        onSearchChange={(next) => void navigate({ search: { q: next }, replace: true })}
      />
    )
  },
})
