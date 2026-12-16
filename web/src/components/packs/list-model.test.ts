import type { PackPackage } from '@api/queries/packs'
import { describe, expect, it } from 'vitest'
import { browseLink, browseVersion, editLink, filterPackages, newestVersion } from './list-model'

const pack = (owner: string, name: string, description = ''): PackPackage => ({
  owner,
  name,
  scope: owner === 'stroppy' ? 'shared' : 'tenant',
  latest: '1.2.0',
  description,
  versions: [
    { version: '1.2.0', prerelease: false, yanked: false, created_at: '2026-12-01T10:00:00Z' },
    { version: '1.1.0', prerelease: false, yanked: false, created_at: '2026-11-01T10:00:00Z' },
  ],
})

describe('filterPackages', () => {
  const packs = [
    pack('stroppy', 'std', 'The standard library'),
    pack('acme', 'redis-bench'),
    pack('stroppy', 'postgres-tpcc', 'TPC-C on PostgreSQL'),
  ]

  it.each([
    ['', 3],
    ['   ', 3],
    ['POSTGRES', 1],
    ['acme/', 1],
    ['library', 1],
    ['nothing', 0],
  ])('%j keeps %d', (q, count) => {
    expect(filterPackages(packs, q)).toHaveLength(count)
  })

  it('keeps every package without a query', () => {
    expect(filterPackages(packs, undefined)).toBe(packs)
  })
})

describe('the row facts', () => {
  it('links to the editor of the latest version through the router', () => {
    expect(editLink('acme', pack('stroppy', 'postgres-tpcc'))).toEqual({
      to: '/t/$slug/packs/edit',
      params: { slug: 'acme' },
      search: { owner: 'stroppy', name: 'postgres-tpcc', version: '1.2.0' },
    })
  })

  it('browses the newest candidate when no stable release exists', () => {
    const pkg = {
      ...pack('acme', 'preview'),
      latest: '',
      versions: [{ version: '0.1.0-rc.2', prerelease: true, yanked: false, created_at: '' }],
    }
    expect(browseVersion(pkg)).toBe('0.1.0-rc.2')
    expect(editLink('acme', pkg).search?.version).toBe('0.1.0-rc.2')
    expect(browseVersion({ ...pkg, versions: [] })).toBeUndefined()
  })
  it('shows the newest version as updated', () => {
    expect(newestVersion(pack('acme', 'x'))).toBe('2026-12-01T10:00:00Z')
    expect(newestVersion({ ...pack('acme', 'x'), versions: [] })).toBeUndefined()
  })
})

it('opens the published content rather than the code editor', () => {
  const pkg = pack('acme', 'demo')
  expect(browseLink('team', pkg)).toMatchObject({
    to: '/t/$slug/packs/$owner/$name/$version',
    params: { owner: 'acme', name: 'demo', version: '1.2.0', slug: 'team' },
  })
  expect(browseLink('team', { ...pkg, latest: '', versions: [] })).toEqual(
    editLink('team', { ...pkg, latest: '', versions: [] })
  )
})
