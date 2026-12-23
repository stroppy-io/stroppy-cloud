import { testQueries } from '@api/queries/tests'
import { TestPage, testPageSearch } from '@components/tests/TestPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/tests/$owner/$name')({
  validateSearch: testPageSearch,
  loader: async ({ context, params: { slug, owner, name } }) => {
    await context.queryClient.ensureQueryData(testQueries.detail(slug, owner, name))
    return { crumb: `${owner}/${name}` }
  },
  component: () => {
    const { slug, owner, name } = Route.useParams()
    const navigate = Route.useNavigate()
    return (
      <TestPage
        slug={slug}
        owner={owner}
        name={name}
        search={Route.useSearch()}
        onSearchChange={(next) =>
          void navigate({ search: (prev) => ({ ...prev, ...next }), resetScroll: false })
        }
      />
    )
  },
})
