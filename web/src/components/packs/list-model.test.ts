import type { PackPackage } from '@api/queries/packs'
import { describe, expect, it } from 'vitest'
import { browseLink, browseVersion, editLink, newestVersion } from './list-model'

const release = (owner: string, name: string, kind: PackPackage['kind'] = 'package') => ({
  owner,
  name,
  kind,
  latest: '1.2.0',
  versions: [
    { version: '1.2.0', prerelease: false, yanked: false, created_at: '2026-12-01T10:00:00Z' },
    { version: '1.1.0', prerelease: false, yanked: false, created_at: '2026-11-01T10:00:00Z' },
  ],
})

describe('the row facts', () => {
  it.each([
    ['package', '/t/$slug/packs/edit'],
    ['test', '/t/$slug/tests/edit'],
  ] as const)('opens the code of a %s in its own section', (kind, to) => {
    expect(editLink('acme', release('stroppy', 'tpcc', kind))).toEqual({
      to,
      params: { slug: 'acme' },
      search: { owner: 'stroppy', name: 'tpcc', version: '1.2.0' },
    })
  })

  it('browses the newest candidate when no stable release exists', () => {
    const pkg = {
      ...release('acme', 'preview'),
      latest: '',
      versions: [{ version: '0.1.0-rc.2', prerelease: true, yanked: false, created_at: '' }],
    }
    expect(browseVersion(pkg)).toBe('0.1.0-rc.2')
    expect(editLink('acme', pkg).search?.version).toBe('0.1.0-rc.2')
    expect(browseVersion({ ...pkg, versions: [] })).toBeUndefined()
  })

  it('shows the newest version as updated', () => {
    expect(newestVersion(release('acme', 'x'))).toBe('2026-12-01T10:00:00Z')
    expect(newestVersion({ versions: [] })).toBeUndefined()
  })
})

describe('the page behind a row', () => {
  it('is the release of a package', () => {
    expect(browseLink('team', release('acme', 'demo'))).toEqual({
      to: '/t/$slug/packs/$owner/$name/$version',
      params: { owner: 'acme', name: 'demo', version: '1.2.0', slug: 'team' },
    })
  })

  it('is the test itself, whatever its version', () => {
    expect(browseLink('team', release('acme', 'demo', 'test'))).toEqual({
      to: '/t/$slug/tests/$owner/$name',
      params: { owner: 'acme', name: 'demo', slug: 'team' },
    })
  })

  it('is the code of a package without a release', () => {
    const bare = { ...release('acme', 'demo'), latest: '', versions: [] }
    expect(browseLink('team', bare)).toEqual(editLink('team', bare))
  })
})
