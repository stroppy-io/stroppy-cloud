// The dependencies the Project window lists under the package: the
// stored closure of the release holds the package itself too (a run fetches
// every blob from it), and the package is not its own dependency.
import type { Schemas } from '@api/types'
import type { DependencyInfo } from './controller'

// dependenciesOf lists a closure's modules except the root, by address.
export function dependenciesOf(
  closure: Schemas['PackRelease']['closure'],
  root: string
): DependencyInfo[] {
  return Object.entries(closure)
    .filter(([address]) => address !== root)
    .map(([address, pinned]) => {
      const slash = address.lastIndexOf('/')
      const at = address.lastIndexOf('@')
      return {
        owner: address.slice(0, slash),
        name: address.slice(slash + 1, at),
        version: pinned.version,
        files: Object.keys(pinned.files),
      }
    })
    .sort((a, b) => `${a.owner}/${a.name}`.localeCompare(`${b.owner}/${b.name}`))
}
