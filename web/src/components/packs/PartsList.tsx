import type { Schemas } from '@api/types'
import { AppLink } from '@app/AppLink'
import { KeyValueList } from '@components/KeyValueList'
import { closureParts } from './release-parts'

// The packages a test or a package is put together from, each with the
// version its release pins. Nothing for a release that stands alone.
export function PartsList({
  slug,
  release,
  title,
}: {
  slug: string
  release: Pick<Schemas['PackRelease'], 'owner' | 'name' | 'closure'>
  title: string
}) {
  const parts = closureParts(release)
  if (!parts.length) return null
  return (
    <KeyValueList
      title={title}
      items={parts.map((part) => ({
        label: (
          <AppLink to="/t/$slug/packs/$owner/$name/$version" params={{ slug, ...part }}>
            {`${part.owner}/${part.name}`}
          </AppLink>
        ),
        value: part.version,
      }))}
    />
  )
}
