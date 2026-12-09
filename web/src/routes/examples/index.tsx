import { exampleQueries } from '@api/queries/results'
import { ExamplesPage } from '@components/examples/ExamplesPage'
import { examplesSearchSchema } from '@components/examples/example-model'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/examples/')({
  staticData: { crumb: 'nav.examples' },
  validateSearch: examplesSearchSchema,
  loader: ({ context }) => context.queryClient.ensureQueryData(exampleQueries.list()),
  component: () => {
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <ExamplesPage
        search={search}
        onSearchChange={(next) => void navigate({ search: (prev) => ({ ...prev, ...next }) })}
      />
    )
  },
})
