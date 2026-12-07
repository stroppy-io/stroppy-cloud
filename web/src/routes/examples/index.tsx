import { exampleQueries } from '@api/queries/results'
import { ExamplesPage } from '@components/examples/ExamplesPage'
import { examplesSearchSchema } from '@components/examples/example-model'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/examples/')({
  staticData: { crumb: 'nav.examples' },
  validateSearch: examplesSearchSchema,
  loaderDeps: ({ search }) => ({ db: search.db }),
  loader: ({ context, deps }) =>
    context.queryClient.ensureQueryData(exampleQueries.list({ db_kind: deps.db })),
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
