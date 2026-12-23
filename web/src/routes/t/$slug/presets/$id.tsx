import { exampleIdValues } from '@api/enums'
import { presetQueries } from '@api/queries/presets'
import { PresetPage } from '@components/presets/PresetPage'
import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'

export const Route = createFileRoute('/t/$slug/presets/$id')({
  // `new` is the preset not saved yet; anything else is read before the page.
  // A new one starts empty, from an example or from a test.
  validateSearch: z.object({
    example: z.enum(exampleIdValues).optional().catch(undefined),
    test: z.string().optional().catch(undefined),
  }),
  loader: ({ context, params }) =>
    params.id === 'new'
      ? undefined
      : context.queryClient.ensureQueryData(presetQueries.detail(params.slug, params.id)),
  component: () => {
    const { slug, id } = Route.useParams()
    const { example, test } = Route.useSearch()
    return <PresetPage slug={slug} id={id} example={example} test={test} />
  },
})
