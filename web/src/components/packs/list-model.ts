// The packages list's model: what the rows show and how the search narrows
// them. Pure: the page renders, the route keeps the search in the URL.
import type { PackPackage } from '@api/queries/packs'
import type { CellLink } from '@components/DataTable/cells'

// Browsing an explicitly published rc is allowed even before the package
// has a stable default for runs. Never send an empty version to the editor.
export function browseVersion(pkg: PackPackage) {
  return pkg.latest || pkg.versions[0]?.version
}

// editLink is where a package's row leads: the editor of its latest version.
export function editLink(slug: string, pkg: PackPackage): CellLink {
  return {
    to: '/t/$slug/packs/edit',
    params: { slug },
    search: { owner: pkg.owner, name: pkg.name, version: browseVersion(pkg) },
  }
}

// newestVersion is the newest release's creation time, as the list shows it.
export function newestVersion(pkg: PackPackage): string | undefined {
  return pkg.versions[0]?.created_at
}

// filterPackages keeps the packages whose address or description carries
// the query, in any letter case; an empty query keeps all.
export function filterPackages(packs: PackPackage[], q: string | undefined): PackPackage[] {
  const needle = q?.trim().toLowerCase()
  if (!needle) return packs
  return packs.filter((pkg) =>
    `${pkg.owner}/${pkg.name} ${pkg.description ?? ''}`.toLowerCase().includes(needle)
  )
}

export function browseLink(slug: string, pkg: PackPackage): CellLink {
  const version = browseVersion(pkg)
  return version
    ? {
        to: '/t/$slug/packs/$owner/$name/$version',
        params: { slug, owner: pkg.owner, name: pkg.name, version },
      }
    : editLink(slug, pkg)
}
