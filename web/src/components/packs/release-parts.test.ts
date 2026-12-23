import { expect, it } from 'vitest'
import { closureParts } from './release-parts'

it('lists the packages of a test by address, without the test itself', () => {
  const pinned = (version: string) => ({ version, files: {} })
  expect(
    closureParts({
      owner: 'stroppy',
      name: 'tpcc-postgres',
      closure: {
        'stroppy/tpcc-postgres@v1': pinned('1.0.0'),
        'stroppy/tpcc@v1': pinned('1.2.0'),
        'stroppy/postgres@v1': pinned('1.0.3'),
      },
    })
  ).toEqual([
    { owner: 'stroppy', name: 'postgres', version: '1.0.3' },
    { owner: 'stroppy', name: 'tpcc', version: '1.2.0' },
  ])
})
