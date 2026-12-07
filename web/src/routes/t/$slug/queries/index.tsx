import { tenantQueryQueries } from '@api/queries/tenant-queries'
import { QueriesPage } from '@components/queries/QueriesPage'
import {
  addressOf,
  QUERY_DEFAULTS,
  querySearchSchema,
  searchOfSpec,
} from '@components/queries/query-model'
import { createFileRoute, redirect, stripSearchParams } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/queries/')({
  // The address is the query: a measure, the window, the columns and the
  // filters. The defaults stay out of it.
  validateSearch: querySearchSchema,
  search: { middlewares: [stripSearchParams(QUERY_DEFAULTS)] },
  // `id` alone is a link to a saved query: it opens with that query in the
  // address.
  loaderDeps: ({ search }) => ({ id: search.id, bare: !search.measure }),
  loader: async ({ context, params, deps }) => {
    if (!deps.id || !deps.bare) return
    const saved = await context.queryClient.ensureQueryData(
      tenantQueryQueries.saved(params.slug, deps.id)
    )
    throw redirect({ search: searchOfSpec(saved.id, saved.spec), replace: true })
  },
  component: () => {
    const { slug } = Route.useParams()
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <QueriesPage
        slug={slug}
        search={search}
        onSearchChange={(next) =>
          void navigate({ search: (prev) => ({ ...prev, ...addressOf(next) }), replace: true })
        }
      />
    )
  },
})
