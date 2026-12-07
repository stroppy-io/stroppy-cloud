import type { Schemas } from '@api/types'
import { describe, expect, it } from 'vitest'
import { dependenciesOf } from './dependencies'

// closure builds the stored release closure: files by name with their hash.
function closure(
  entries: Record<string, [version: string, files: string[]]>
): Schemas['PackRelease']['closure'] {
  return Object.fromEntries(
    Object.entries(entries).map(([address, [version, files]]) => [
      address,
      {
        version,
        files: Object.fromEntries(files.map((name) => [name, { sha256: 'abc', size: 3 }])),
      },
    ])
  )
}

describe('dependenciesOf', () => {
  it('leaves the package out of its own dependencies', () => {
    const listed = dependenciesOf(
      closure({
        'acme/postgres-demo@v0': ['0.6.0', ['pack.star', 'main.star']],
        'stroppy/std@v0': ['0.12.0', ['pack.star', 'std.star']],
      }),
      'acme/postgres-demo@v0'
    )
    expect(listed).toEqual([
      { owner: 'stroppy', name: 'std', version: '0.12.0', files: ['pack.star', 'std.star'] },
    ])
  })

  it('is empty for a package without dependencies', () => {
    expect(
      dependenciesOf(closure({ 'acme/solo@v0': ['0.1.0', ['pack.star']] }), 'acme/solo@v0')
    ).toEqual([])
  })

  it('orders by owner and name, whatever the order of the answer', () => {
    const listed = dependenciesOf(
      closure({
        'stroppy/std@v0': ['0.12.0', ['pack.star']],
        'acme/util@v0': ['0.2.0', ['pack.star']],
        'acme/postgres-demo@v0': ['0.6.0', ['pack.star']],
      }),
      'acme/postgres-demo@v0'
    )
    expect(listed.map((dependency) => `${dependency.owner}/${dependency.name}`)).toEqual([
      'acme/util',
      'stroppy/std',
    ])
  })
})
