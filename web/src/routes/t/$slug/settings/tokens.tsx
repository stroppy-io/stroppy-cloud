import { tenantQueries } from '@api/queries/tenants'
import { TokensPage } from '@components/settings/TokensPage'
import { tokenSearch } from '@components/settings/token-search'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/settings/tokens')({
  staticData: { crumb: 'settings.tabs.tokens' },
  loader: ({ context, params }) =>
    context.queryClient.ensureQueryData(tenantQueries.tokens(params.slug)),
  validateSearch: tokenSearch,
  component: () => {
    const navigate = Route.useNavigate()
    return (
      <TokensPage
        search={Route.useSearch()}
        onChange={(search) => void navigate({ search, replace: true })}
      />
    )
  },
})
