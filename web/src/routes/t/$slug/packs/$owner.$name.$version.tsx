import { packQueries } from '@api/queries/packs'
import { pageTabsSearch } from '@components/pack-pages/layout'
import { PackReleasePage } from '@components/packs/PackReleasePage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/packs/$owner/$name/$version')({
  validateSearch: pageTabsSearch,
  loader: async ({ context, params: { slug, owner, name, version } }) => {
    await context.queryClient.ensureQueryData(packQueries.release(slug, owner, name, version))
    return {
      crumb: version,
      crumbs: [
        {
          label: `${owner}/${name}`,
          href: `/t/${slug}/packs?q=${encodeURIComponent(`${owner}/${name}`)}`,
        },
      ],
    }
  },
  component: () => {
    const address = Route.useParams(),
      { pageTabs } = Route.useSearch(),
      navigate = Route.useNavigate()
    return (
      <PackReleasePage
        address={address}
        selection={pageTabs}
        onSelect={(next) =>
          void navigate({ search: (prev) => ({ ...prev, pageTabs: next }), resetScroll: false })
        }
      />
    )
  },
})
