import { describe, expect, it } from 'vitest'
import { dependencyOf, packageRoot } from './package-path'

describe('versioned documents', () => {
  it('reads a dependency out of a document path', () => {
    expect(
      dependencyOf('/packs/stroppy/std@v0/0.12.0/stroppy.star', '/packs/a/b@v0/0.1.0')
    ).toEqual({
      owner: 'stroppy',
      name: 'std',
      version: '0.12.0',
      file: 'stroppy.star',
    })
    expect(dependencyOf('/packs/a/b@v0/0.1.0/x.star', '/packs/a/b@v0/0.1.0')).toBeNull()
  })
  it('uses the exact version for a release candidate on major 12', () =>
    expect(packageRoot({ owner: 'acme', name: 'suite', version: '12.0.0-rc.3' })).toBe(
      '/packs/acme/suite@v12/12.0.0-rc.3'
    ))
})
