import { testQueries } from '@api/queries/tests'
import { TestListPage, testListSearchSchema } from '@components/tests/TestListPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/tests/')({
  validateSearch: testListSearchSchema,
  loader: ({ context, params }) =>
    context.queryClient.ensureQueryData(testQueries.list(params.slug)),
  component: () => {
    const { slug } = Route.useParams()
    const { q } = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <TestListPage
        slug={slug}
        q={q}
        onSearchChange={(next) => void navigate({ search: { q: next }, replace: true })}
      />
    )
  },
})
