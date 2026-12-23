import { packQueries } from '@api/queries/packs'
import { PackReleasePage } from '@components/packs/PackReleasePage'
import { createFileRoute, redirect } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/packs/$owner/$name/$version')({
  loader: async ({ context, params: { slug, owner, name, version } }) => {
    const release = await context.queryClient.ensureQueryData(
      packQueries.release(slug, owner, name, version)
    )
    // A test has a page of its own.
    if (release.test)
      throw redirect({
        to: '/t/$slug/tests/$owner/$name',
        params: { slug, owner, name },
        search: { version },
      })
    return { crumb: `${owner}/${name}` }
  },
  component: () => <PackReleasePage {...Route.useParams()} />,
})
