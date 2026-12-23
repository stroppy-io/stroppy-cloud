import { describe, expect, it } from 'vitest'
import { filterReleases } from './pack-search'

const one = (owner: string, name: string, title: string, about = '') => ({
  owner,
  name,
  title: { en: title },
  about: { en: about, ru: 'Описание' },
})

describe('filterReleases', () => {
  const releases = [
    one('stroppy', 'std', 'Shared code', 'The standard library'),
    one('acme', 'redis-bench', 'Redis'),
    one('stroppy', 'tpcc-postgres', 'TPC-C on one server'),
  ]

  it.each([
    ['', 3],
    ['   ', 3],
    ['ONE SERVER', 1],
    ['acme/', 1],
    ['library', 1],
    ['описание', 3],
    ['nothing', 0],
  ])('%j keeps %d', (text, count) => {
    expect(filterReleases(releases, text)).toHaveLength(count)
  })

  it('keeps all without a text', () => {
    expect(filterReleases(releases, undefined)).toBe(releases)
  })
})
