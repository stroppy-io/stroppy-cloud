type Release = { owner: string; name: string; version: string }

export function moduleAddress({ owner, name, version }: Release): string {
  return `${owner}/${name}@v${version.split('.')[0]}`
}

export function packageRoot(pkg: Release): string {
  return `/packs/${moduleAddress(pkg)}/${pkg.version}`
}

// Only the canonical URI for this exact release names its files. Diff views
// (.base) and URIs whose major disagrees with the version are not packages.
export function dependencyOf(path: string, root: string): (Release & { file: string }) | null {
  if (path === root || path.startsWith(`${root}/`)) return null
  const m = /^\/packs\/([^/@]+)\/([^/@]+)@v(\d+)\/((\d+)\.\d+\.\d+(?:-rc\.\d+)?)(?:\/(.*))?$/.exec(
    path
  )
  if (!m || m[3] !== m[5]) return null
  return { owner: m[1], name: m[2], version: m[4], file: m[6] ?? '' }
}
