import type { PackPackage } from '@api/queries/packs'

type Named = Pick<PackPackage, 'owner' | 'name' | 'title' | 'about'>

// The tests or packages whose address or words, in any language, carry the
// text, in any letter case; no text keeps all.
export function filterReleases<Release extends Named>(
  releases: Release[],
  text: string | undefined
): Release[] {
  const needle = text?.trim().toLowerCase()
  if (!needle) return releases
  return releases.filter(({ owner, name, title, about }) =>
    [`${owner}/${name}`, ...Object.values(title), ...Object.values(about)].some((said) =>
      said.toLowerCase().includes(needle)
    )
  )
}
