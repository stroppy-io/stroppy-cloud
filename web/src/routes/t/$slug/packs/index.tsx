import { PackListPage } from '@components/packs/PackListPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/packs/')({
  component: () => {
    const { slug } = Route.useParams()
    return <PackListPage slug={slug} />
  },
})
