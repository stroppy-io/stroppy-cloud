import { editorSearchSchema, PackEditorPage } from '@components/packs/PackEditorPage'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/t/$slug/packs/edit')({
  validateSearch: editorSearchSchema,
  component: () => {
    const { slug } = Route.useParams()
    const { owner, name, version } = Route.useSearch()
    return <PackEditorPage slug={slug} owner={owner} name={name} version={version} />
  },
})
