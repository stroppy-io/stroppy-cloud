// The model of the registry's lists: where a test or a package leads and
// which release it shows. Pure: the pages render it.
import type { PackPackage } from '@api/queries/packs'
import type { CellLink } from '@components/DataTable/cells'

type Named = Pick<PackPackage, 'owner' | 'name' | 'kind'>
type Released = Named & Pick<PackPackage, 'latest' | 'versions'>

// Browsing an explicitly published rc is allowed even before there is a
// stable default for runs. Never send an empty version to the editor.
export function browseVersion(release: Pick<PackPackage, 'latest' | 'versions'>) {
  return release.latest || release.versions[0]?.version
}

// Where the code of a test or a package is edited, on its latest version.
export function editLink(slug: string, release: Released): CellLink {
  return {
    to: release.kind === 'test' ? '/t/$slug/tests/edit' : '/t/$slug/packs/edit',
    params: { slug },
    search: { owner: release.owner, name: release.name, version: browseVersion(release) },
  }
}

// The newest release's creation time, as a list shows it.
export function newestVersion(release: Pick<PackPackage, 'versions'>): string | undefined {
  return release.versions[0]?.created_at
}

// The page of a test or a package; a package without a release has only its code.
export function browseLink(slug: string, release: Released): CellLink {
  const { owner, name, kind } = release
  if (kind === 'test') return { to: '/t/$slug/tests/$owner/$name', params: { slug, owner, name } }
  const version = browseVersion(release)
  return version
    ? { to: '/t/$slug/packs/$owner/$name/$version', params: { slug, owner, name, version } }
    : editLink(slug, release)
}
