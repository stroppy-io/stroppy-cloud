import { LaunchPage, launchSearch } from '@app/LaunchPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/launch')({
  staticData: { crumb: 'nav.launch' },
  validateSearch: launchSearch,
  component: () => {
    const navigate = Route.useNavigate()
    return (
      <LaunchPage
        slug={Route.useParams().slug}
        search={Route.useSearch()}
        onChange={(search) => void navigate({ search, replace: true })}
      />
    )
  },
})
