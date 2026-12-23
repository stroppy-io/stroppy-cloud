import type { Schemas } from '@api/types'

type Part = { owner: string; name: string; version: string }

// The packages a release is put together from, by address: its stored
// closure without the release itself.
export function closureParts(
  release: Pick<Schemas['PackRelease'], 'owner' | 'name' | 'closure'>
): Part[] {
  return Object.entries(release.closure)
    .map(([address, pinned]) => {
      const [owner = '', name = ''] = address.split(/[/@]/)
      return { owner, name, version: pinned.version }
    })
    .filter((part) => part.owner !== release.owner || part.name !== release.name)
    .sort((a, b) => `${a.owner}/${a.name}`.localeCompare(`${b.owner}/${b.name}`))
}
